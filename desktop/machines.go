package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"

	"github.com/caanmert/ai-session-tool/internal/daemon"
	"github.com/caanmert/ai-session-tool/internal/meta"
	"github.com/caanmert/ai-session-tool/internal/remote"
	"github.com/caanmert/ai-session-tool/internal/rpc"
)

// remoteMethods are what another machine offers so far: its history, and
// conversations with its agents, with what they need there: project folders,
// models and modes, skills, saved prompts, project instructions, usage,
// spending limits and scheduled tasks. Git, review, work copies, runs, GitHub,
// project commands and terminals come later. The window hides everything else
// for such a machine.
var remoteMethods = []string{
	// History.
	"AgentHealth", "AnnotateSession", "Refresh", "Search", "SearchMessages", "Transcript",
	// Projects.
	"AddProjectFolder", "ListFolders", "ProjectFiles",
	// Conversations.
	"AgentSkills", "AgentTools", "AnswerChat", "AnswerChatOption", "ChatEarlier", "ChatModels",
	"ChatModes", "CloseChat", "CodexHolder", "CompactChat", "ContinueChat", "HandOffChat",
	"ListChats", "ListSavedChats", "NewChat", "ReadChat", "ReopenChat", "ResumeChat",
	"SendChat", "SendChatWithImages", "SetChatMode", "SetChatSettings", "SetChatWebSearch", "StopChat",
	// Saved prompts and project instructions.
	"ProjectInstructions", "ReadInstruction", "SavedPrompts", "SetSavedPrompts", "WriteInstruction",
	// Usage, spending limits and scheduled tasks, which run there.
	"DeleteSchedule", "RunSchedule", "SaveSchedule", "Schedules", "SetScheduleEnabled",
	"SetSpendingLimits", "SpendingLimits", "UsageHistory", "UsageLimits",
}

// MachineInfo describes a connected machine.
type MachineInfo struct {
	Machine         remote.Machine `json:"machine"`
	Version         string         `json:"version"`
	ProtocolVersion int            `json:"protocolVersion"`
	OS              string         `json:"os"`
	Arch            string         `json:"arch"`
	// Methods are the workspace methods the window may call there.
	Methods []string `json:"methods"`
}

// machines are the other computers the window can show, and the open
// connection to each.
type machines struct {
	store  *remote.Store
	dialer *remote.Dialer
	// lost tells the window that a connection ended.
	lost func(id string, err error)
	// event passes on a workspace event from a machine's daemon.
	event func(id string, event daemon.Event)

	mu      sync.Mutex
	conns   map[string]*remote.Conn
	dialing map[string]chan struct{}
}

func newMachines(lost func(string, error)) (*machines, error) {
	dir, err := meta.DefaultDir()
	if err != nil {
		return nil, err
	}
	return &machines{
		store: remote.NewStore(filepath.Join(dir, "machines.json")),
		dialer: &remote.Dialer{
			ControlDir: filepath.Join(dir, "ssh"),
			Client:     daemon.ClientInfo{Name: "ais-desktop", Version: appVersion},
		},
		lost:    lost,
		conns:   map[string]*remote.Conn{},
		dialing: map[string]chan struct{}{},
	}, nil
}

// connect returns the open connection to a machine, connecting when there
// is none. Concurrent callers share one attempt.
func (m *machines) connect(ctx context.Context, id string) (*remote.Conn, error) {
	for {
		m.mu.Lock()
		if conn := m.conns[id]; conn != nil {
			m.mu.Unlock()
			return conn, nil
		}
		if wait := m.dialing[id]; wait != nil {
			m.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		done := make(chan struct{})
		m.dialing[id] = done
		m.mu.Unlock()

		conn, err := m.dial(ctx, id)
		m.mu.Lock()
		delete(m.dialing, id)
		if err == nil {
			m.conns[id] = conn
		}
		close(done)
		m.mu.Unlock()
		if err != nil {
			return nil, err
		}
		go m.watch(id, conn)
		return conn, nil
	}
}

func (m *machines) dial(ctx context.Context, id string) (*remote.Conn, error) {
	machine, err := m.store.Get(id)
	if err != nil {
		return nil, err
	}
	var onEvent func(daemon.Event)
	if m.event != nil {
		onEvent = func(e daemon.Event) { m.event(id, e) }
	}
	return m.dialer.Dial(ctx, machine, onEvent)
}

// watch forgets a connection once it ends, so the next call connects again.
func (m *machines) watch(id string, conn *remote.Conn) {
	<-conn.Done()
	m.mu.Lock()
	current := m.conns[id] == conn
	if current {
		delete(m.conns, id)
	}
	m.mu.Unlock()
	_ = conn.Close()
	if current && m.lost != nil {
		m.lost(id, conn.Lost())
	}
}

// drop closes a machine's connection, as when its settings change.
func (m *machines) drop(id string) {
	m.mu.Lock()
	conn := m.conns[id]
	delete(m.conns, id)
	m.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

func (m *machines) closeAll() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.conns))
	for id := range m.conns {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.drop(id)
	}
}

func info(conn *remote.Conn) MachineInfo {
	allowed := []string{}
	for _, method := range remoteMethods {
		if slices.Contains(conn.Info.Methods, method) {
			allowed = append(allowed, method)
		}
	}
	return MachineInfo{
		Machine:         conn.Machine(),
		Version:         conn.Info.Version,
		ProtocolVersion: conn.Info.ProtocolVersion,
		OS:              conn.Info.OS,
		Arch:            conn.Info.Arch,
		Methods:         allowed,
	}
}

// others returns the machines, once the window has started.
func (a *App) others() (*machines, error) {
	if a.machinesError != nil {
		return nil, fmt.Errorf("other machines are unavailable: %w", a.machinesError)
	}
	if a.machines == nil {
		return nil, errors.New("the app is still starting")
	}
	return a.machines, nil
}

// callRemote runs a workspace method on another machine.
func (a *App) callRemote(id, method string, params json.RawMessage) (json.RawMessage, error) {
	machines, err := a.others()
	if err != nil {
		return nil, err
	}
	if !slices.Contains(remoteMethods, method) {
		label := id
		if machine, err := machines.store.Get(id); err == nil {
			label = machine.Label()
		}
		return nil, fmt.Errorf("%s is not available on %s yet", method, label)
	}
	conn, err := machines.connect(a.ctx, id)
	if err != nil {
		return nil, err
	}
	result, err := conn.CallRaw(a.ctx, method, params)
	if errors.Is(err, rpc.ErrClosed) {
		return nil, conn.Lost()
	}
	return result, err
}

// Machines lists the other machines, in the order they were added.
func (a *App) Machines() ([]remote.Machine, error) {
	machines, err := a.others()
	if err != nil {
		return nil, err
	}
	return machines.store.List()
}

// SaveMachine adds a machine, or changes one; a machine without an ID is new.
// Only these settings are kept on this Mac.
func (a *App) SaveMachine(machine remote.Machine) (remote.Machine, error) {
	machines, err := a.others()
	if err != nil {
		return remote.Machine{}, err
	}
	saved, err := machines.store.Save(machine)
	if err != nil {
		return remote.Machine{}, err
	}
	// The next call connects with the new settings.
	machines.drop(saved.ID)
	return saved, nil
}

// RemoveMachine forgets a machine. Nothing on it changes, and its agents keep
// running there.
func (a *App) RemoveMachine(id string) error {
	machines, err := a.others()
	if err != nil {
		return err
	}
	machines.drop(id)
	return machines.store.Remove(id)
}

// TestMachine connects to a machine with the settings given, saved or not,
// and says what it found.
func (a *App) TestMachine(machine remote.Machine) (MachineInfo, error) {
	machines, err := a.others()
	if err != nil {
		return MachineInfo{}, err
	}
	conn, err := machines.dialer.Dial(a.ctx, machine, nil)
	if err != nil {
		return MachineInfo{}, err
	}
	defer conn.Close()
	return info(conn), nil
}

// ConnectMachine connects to a saved machine, if not connected yet, and says
// what the window may do there.
func (a *App) ConnectMachine(id string) (MachineInfo, error) {
	machines, err := a.others()
	if err != nil {
		return MachineInfo{}, err
	}
	conn, err := machines.connect(a.ctx, id)
	if err != nil {
		return MachineInfo{}, err
	}
	return info(conn), nil
}
