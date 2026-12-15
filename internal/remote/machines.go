// Package remote connects the desktop app to ais on another machine: it
// keeps the list of machines and reaches each one with the system ssh,
// running `ais serve --stdio` there.
package remote

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode"
)

// Machine is another computer the app works with. Only these settings are
// kept on this Mac; everything else stays on the machine.
type Machine struct {
	ID string `json:"id"`
	// Alias is what `ssh <alias>` connects to: a Host in ~/.ssh/config, a
	// host name, or user@host.
	Alias string `json:"alias"`
	// Name is an optional nickname shown instead of the alias.
	Name string `json:"name,omitempty"`
	// AIS is the path of ais on the machine, when it is not in a usual place.
	AIS string `json:"ais,omitempty"`
}

// Label is how the machine is named to the user.
func (m Machine) Label() string {
	if m.Name != "" {
		return m.Name
	}
	return m.Alias
}

// ValidateAlias accepts what can only be read as a destination by ssh: no
// leading "-", which ssh would take as an option, and no whitespace or
// control characters.
func ValidateAlias(alias string) error {
	switch {
	case alias == "":
		return errors.New("enter the SSH host, as you would after ssh in Terminal")
	case strings.HasPrefix(alias, "-"):
		return errors.New("the SSH host cannot start with -")
	case strings.IndexFunc(alias, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0:
		return errors.New("the SSH host cannot contain spaces or control characters")
	case len(alias) > 255:
		return errors.New("the SSH host is too long")
	}
	return nil
}

// aisPath allows paths that need no quoting in any shell: an absolute path,
// or one in the home folder written with ~/.
var aisPath = regexp.MustCompile(`^(/|~/)[A-Za-z0-9._+/-]*$`)

// ValidateAIS accepts an empty path, meaning "look in the usual places", or
// a plain absolute path or one starting with ~/.
func ValidateAIS(path string) error {
	if path == "" {
		return nil
	}
	if !aisPath.MatchString(path) || strings.HasSuffix(path, "/") || len(path) > 1024 {
		return errors.New("the ais path must start with / or ~/ and use only letters, digits and . _ + - /")
	}
	return nil
}

// Validate checks a machine's settings.
func (m Machine) Validate() error {
	if err := ValidateAlias(m.Alias); err != nil {
		return err
	}
	if err := ValidateAIS(m.AIS); err != nil {
		return err
	}
	if len(m.Name) > 100 || strings.IndexFunc(m.Name, unicode.IsControl) >= 0 {
		return errors.New("the name must be at most 100 characters, without control characters")
	}
	return nil
}

// Store keeps the machines in a JSON file.
type Store struct {
	path string
	mu   sync.Mutex
}

// NewStore keeps machines in path.
func NewStore(path string) *Store { return &Store{path: path} }

// List returns the machines in the order they were added.
func (s *Store) List() ([]Machine, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

// Get returns one machine.
func (s *Store) Get(id string) (Machine, error) {
	machines, err := s.List()
	if err != nil {
		return Machine{}, err
	}
	for _, m := range machines {
		if m.ID == id {
			return m, nil
		}
	}
	return Machine{}, fmt.Errorf("machine %q not found; it may have been removed", id)
}

// Save adds a machine, or replaces the one with its ID. A machine without an
// ID gets one.
func (s *Store) Save(m Machine) (Machine, error) {
	m.Alias = strings.TrimSpace(m.Alias)
	m.Name = strings.TrimSpace(m.Name)
	m.AIS = strings.TrimSpace(m.AIS)
	if err := m.Validate(); err != nil {
		return Machine{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	machines, err := s.read()
	if err != nil {
		return Machine{}, err
	}
	if m.ID == "" {
		m.ID = newID()
		machines = append(machines, m)
	} else {
		found := false
		for i := range machines {
			if machines[i].ID == m.ID {
				machines[i], found = m, true
			}
		}
		if !found {
			return Machine{}, fmt.Errorf("machine %q not found; it may have been removed", m.ID)
		}
	}
	return m, s.write(machines)
}

// Remove forgets a machine. Nothing on the machine changes.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	machines, err := s.read()
	if err != nil {
		return err
	}
	kept := machines[:0]
	for _, m := range machines {
		if m.ID != id {
			kept = append(kept, m)
		}
	}
	return s.write(kept)
}

type file struct {
	Version  int       `json:"version"`
	Machines []Machine `json:"machines"`
}

func (s *Store) read() ([]Machine, error) {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return []Machine{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("read %s: %w", s.path, err)
	}
	if f.Machines == nil {
		f.Machines = []Machine{}
	}
	return f.Machines, nil
}

func (s *Store) write(machines []Machine) error {
	raw, err := json.MarshalIndent(file{Version: 1, Machines: machines}, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".machines-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(append(raw, '\n')); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), s.path)
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "m-" + hex.EncodeToString(b)
}
