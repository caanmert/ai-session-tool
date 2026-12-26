package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/caanmert/ai-session-tool/internal/application"
)

// Autonomy is what a project's agents, and ais itself, may do without asking
// first. It is off until the user turns it on for a project, and it is kept in
// the app's data folder, never read from the project, so a repository can't
// grant itself anything.
//
//   - Commands approved in advance: when an agent asks to run exactly one of
//     them, ais allows it once and says so in the conversation.
//   - Keep going until the check passes: after a turn that changed files, ais
//     runs the project's check and gives a failure back to the agent, a set
//     number of times at most; see keep_going.go.
//
// Anything ais does not recognize in a request is asked about as usual.

// ProjectAutonomy is one project's setting. Its zero value allows nothing.
type ProjectAutonomy struct {
	// Project is the repository root, or the folder outside Git.
	Project string `json:"project"`
	// Commands may run without asking. They match a request exactly.
	Commands []string `json:"commands"`
	// Check is the command that says whether the work is done.
	Check string `json:"check,omitempty"`
	// Tries is how many times in a row a failed check goes back to the agent
	// after one message of the user's; 0 is off.
	Tries int `json:"tries,omitempty"`
}

const (
	maxPreapproved   = 20
	preapprovedLimit = 500
	maxCheckTries    = 5
)

// keptForUser matches commands that commit, publish or merge. Those stay the
// user's, whatever is approved in advance.
var keptForUser = regexp.MustCompile(`(^|[\s;&|(/])git\s.*\b(commit|push|merge|rebase|tag)\b|(^|[\s;&|(/])gh\s`)

// projectKey is the folder a project's setting is kept under: the repository
// root, so its subfolders share it.
func projectKey(ctx context.Context, project string) (string, error) {
	dir, err := application.Directory(project)
	if err != nil {
		return "", err
	}
	if root, err := repoRoot(ctx, dir); err == nil {
		return root, nil
	}
	return dir, nil
}

// checkAutonomy validates a setting and tidies its commands.
func checkAutonomy(ctx context.Context, a *ProjectAutonomy) error {
	key, err := projectKey(ctx, a.Project)
	if err != nil {
		return err
	}
	a.Project = key
	commands, seen := []string{}, map[string]bool{}
	for _, command := range a.Commands {
		command = strings.TrimSpace(command)
		if command == "" || seen[command] {
			continue
		}
		if err := checkOwnCommand(command); err != nil {
			return err
		}
		seen[command] = true
		commands = append(commands, command)
	}
	if len(commands) > maxPreapproved {
		return fmt.Errorf("approve at most %d commands in advance", maxPreapproved)
	}
	a.Commands = commands
	a.Check = strings.TrimSpace(a.Check)
	switch {
	case a.Tries < 0 || a.Tries > maxCheckTries:
		return fmt.Errorf("a failed check goes back at most %d times", maxCheckTries)
	case a.Tries > 0 && a.Check == "":
		return errors.New("enter the command that checks the work")
	}
	if a.Check != "" {
		return checkOwnCommand(a.Check)
	}
	return nil
}

func checkOwnCommand(command string) error {
	switch {
	case strings.ContainsAny(command, "\r\n\x00"):
		return errors.New("a command is one line")
	case len(command) > preapprovedLimit:
		return fmt.Errorf("a command is limited to %d characters", preapprovedLimit)
	case keptForUser.MatchString(command):
		return fmt.Errorf("%q can't run on its own: commits, pushes and merges stay yours", command)
	}
	return nil
}

// autonomyStore keeps the settings.
type autonomyStore struct {
	mu   sync.Mutex
	path string
	list []ProjectAutonomy
	// err is why the settings could not be read. Nothing is allowed then.
	err error
}

func openAutonomy(path string) *autonomyStore {
	s := &autonomyStore{path: path, list: []ProjectAutonomy{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s
	}
	if err == nil {
		err = json.Unmarshal(data, &s.list)
	}
	if err != nil {
		s.list = []ProjectAutonomy{}
		s.err = fmt.Errorf("the autonomy settings could not be read, so nothing runs on its own: %w", err)
	}
	return s
}

func (s *autonomyStore) all() ([]ProjectAutonomy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ProjectAutonomy{}, s.list...), s.err
}

// set saves a project's setting; one that allows nothing is removed.
func (s *autonomyStore) set(setting ProjectAutonomy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	list := []ProjectAutonomy{}
	for _, other := range s.list {
		if other.Project != setting.Project {
			list = append(list, other)
		}
	}
	if len(setting.Commands) > 0 || setting.Check != "" {
		list = append(list, setting)
	}
	if err := writeJSON(s.path, list); err != nil {
		return err
	}
	s.list = list
	return nil
}

func (s *autonomyStore) find(project string) ProjectAutonomy {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, setting := range s.list {
		if setting.Project == project {
			return setting
		}
	}
	return ProjectAutonomy{}
}

// writeJSON replaces a file with a value, for the user's eyes only.
func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".ais-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

// autonomyFor is the setting of the project a conversation works for: its
// original project when it works in a copy. Reviews have none.
func (m *chatManager) autonomyFor(ctx context.Context, c *chatSession) ProjectAutonomy {
	if m.autonomy == nil {
		return ProjectAutonomy{}
	}
	c.mu.Lock()
	project, review := c.state.Project, c.state.Review != nil
	if c.state.Copy != nil {
		project = c.state.Copy.Project
	}
	c.mu.Unlock()
	if review {
		return ProjectAutonomy{}
	}
	key, err := projectKey(ctx, project)
	if err != nil {
		return ProjectAutonomy{}
	}
	return m.autonomy.find(key)
}

// onlyKeys says whether a request carries nothing beyond the named fields;
// null and false count as absent.
func onlyKeys(request jsonObject, names ...string) bool {
	known := map[string]bool{}
	for _, name := range names {
		known[name] = true
	}
	for name, value := range request {
		if !known[name] && string(value) != "null" && string(value) != "false" {
			return false
		}
	}
	return true
}

// claudeCommand is the command Claude Code asks to run, or "" when the request
// is for anything else, such as running outside its sandbox or in the
// background.
func claudeCommand(tool string, input jsonObject) string {
	if tool != "Bash" || !onlyKeys(input, "command", "description", "timeout") {
		return ""
	}
	return strings.TrimSpace(str(input["command"]))
}

// codexShell matches the login shell Codex wraps a command in.
var codexShell = regexp.MustCompile(`^(?:/[\w./-]+/)?(?:zsh|bash|sh) -l?c (.+)$`)

// codexCommand is the command Codex asks to run in the project, or "" when the
// request is for anything else, such as network access or another folder.
func codexCommand(method string, params jsonObject, project string) string {
	if method != "item/commandExecution/requestApproval" ||
		!onlyKeys(params, "itemId", "threadId", "turnId", "startedAtMs", "approvalId", "environmentId", "kind", "command", "commandActions", "cwd", "reason", "proposedExecpolicyAmendment", "availableDecisions") {
		return ""
	}
	if kind := str(params["kind"]); kind != "" && kind != "command" {
		return ""
	}
	if cwd := str(params["cwd"]); cwd != "" {
		if inside, err := filepath.Rel(project, cwd); err != nil || inside == ".." || strings.HasPrefix(inside, "../") {
			return ""
		}
	}
	command := strings.TrimSpace(str(params["command"]))
	if wrapped := codexShell.FindStringSubmatch(command); wrapped != nil {
		command = wrapped[1]
		if inner := strings.TrimSuffix(strings.TrimPrefix(command, "'"), "'"); len(command) >= 2 && len(inner) == len(command)-2 && !strings.Contains(inner, "'") {
			command = inner
		}
	}
	return command
}

// approvedInAdvance says whether a command an agent asks to run was approved
// for the project, and notes it in the conversation. In Plan mode nothing is.
func (m *chatManager) approvedInAdvance(ctx context.Context, c *chatSession, request, command string) bool {
	if command == "" {
		return false
	}
	c.mu.Lock()
	planning := c.state.Mode == modePlan
	stopping := !busyChat(c.state.Status) || c.state.Status == "stopping" || c.dismissed[request]
	c.mu.Unlock()
	if planning || stopping || ctx.Err() != nil {
		return false
	}
	for _, approved := range m.autonomyFor(ctx, c).Commands {
		if approved == command {
			c.message(ChatMessage{ID: "allowed/" + request + "/" + fmt.Sprint(time.Now().UnixNano()), Role: "system", Kind: "text", Text: "Allowed " + codeSpan(command) + ", which you approved in advance for this project."}, false)
			return true
		}
	}
	return false
}

// codeSpan writes text as inline code in Markdown.
func codeSpan(text string) string {
	if strings.Contains(text, "`") {
		return "`` " + text + " ``"
	}
	return "`" + text + "`"
}

// Autonomy lists the projects where agents or ais may act without asking.
func (a *Workspace) Autonomy() ([]ProjectAutonomy, error) {
	if err := a.chatReady(); err != nil {
		return nil, err
	}
	if a.chats.autonomy == nil {
		return []ProjectAutonomy{}, nil
	}
	return a.chats.autonomy.all()
}

// SetAutonomy saves what a project allows, from the next request or turn. A
// setting that allows nothing removes the project.
func (a *Workspace) SetAutonomy(setting ProjectAutonomy) error {
	if err := a.chatReady(); err != nil {
		return err
	}
	if a.chats.autonomy == nil {
		return errors.New("the app is still starting")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()
	if err := checkAutonomy(ctx, &setting); err != nil {
		return err
	}
	return a.chats.autonomy.set(setting)
}
