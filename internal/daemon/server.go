package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/caanmert/ai-session-tool/internal/rpc"
	"github.com/caanmert/ai-session-tool/internal/workspace"
)

// DefaultIdleTimeout is how long a daemon waits with no client, running
// agent, enabled schedule or usage window setting before it stops. It does
// not stop while it is set to start at boot.
const DefaultIdleTimeout = 10 * time.Minute

// logLimit is the log size at which a starting daemon keeps the old log as
// daemon.log.1 and begins a new one.
const logLimit = 5 << 20

// Options configure a daemon.
type Options struct {
	// Dir holds the socket, lock and log; see DefaultDir.
	Dir string
	// Version is this ais's version.
	Version string
	// IdleTimeout stops the daemon after this long with nothing to do; zero
	// keeps it running.
	IdleTimeout time.Duration
	// Logger replaces the log file; used in tests.
	Logger *slog.Logger

	// checkEvery is how often idleness is checked; lowered in tests.
	checkEvery time.Duration
	// workspace opens the workspace; replaced in tests.
	workspace func(emit func(name string, data any)) *workspace.Workspace
}

type server struct {
	opts     Options
	log      *slog.Logger
	ws       *workspace.Workspace
	dispatch *workspace.Dispatcher
	methods  []string

	mu      sync.Mutex
	clients map[*rpc.Conn]*client
	// pending counts clients being set up, not yet in clients.
	pending int

	stop     chan struct{}
	stopOnce sync.Once
}

type client struct {
	initialized atomic.Bool
	mu          sync.Mutex
	info        ClientInfo
}

// Run serves the workspace on the socket in opts.Dir until ctx ends, a
// client asks it to stop, or it has been idle for opts.IdleTimeout. Only one
// daemon runs per folder; a second returns an error.
func Run(ctx context.Context, opts Options) error {
	if err := prepareDir(opts.Dir); err != nil {
		return err
	}
	logger := opts.Logger
	if logger == nil {
		file, err := openLog(LogPath(opts.Dir))
		if err != nil {
			return err
		}
		defer file.Close()
		logger = slog.New(slog.NewTextHandler(file, nil))
	}
	lock, err := takeLock(opts.Dir)
	if err != nil {
		return err
	}
	defer lock.Close()

	socket := SocketPath(opts.Dir)
	// Holding the lock means any socket left behind is stale.
	_ = os.Remove(socket)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", socket, err)
	}
	defer listener.Close()
	if err := os.Chmod(socket, 0o600); err != nil {
		return err
	}

	s := &server{opts: opts, log: logger, clients: map[*rpc.Conn]*client{}, stop: make(chan struct{})}
	open := opts.workspace
	if open == nil {
		workspace.ExtendPath()
		open = func(emit func(string, any)) *workspace.Workspace {
			return workspace.New(workspace.Options{Emit: emit})
		}
	}
	s.ws = open(s.broadcast)
	defer s.ws.Close()
	s.dispatch = workspace.NewDispatcher(s.ws)
	s.methods = s.dispatch.Methods()

	logger.Info("daemon started", "version", opts.Version, "protocol", ProtocolVersion, "pid", os.Getpid(), "socket", socket)
	go s.accept(listener)
	reason := s.wait(ctx)
	logger.Info("daemon stopping", "reason", reason)
	_ = listener.Close()
	s.closeClients()
	return nil
}

// wait returns once the daemon should stop, and why.
func (s *server) wait(ctx context.Context) string {
	every := s.opts.checkEvery
	if every <= 0 {
		every = 30 * time.Second
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	var idleSince time.Time
	for {
		select {
		case <-ctx.Done():
			return "signal"
		case <-s.stop:
			return "asked to stop"
		case now := <-ticker.C:
			if !s.idle() {
				idleSince = time.Time{}
				continue
			}
			if idleSince.IsZero() {
				idleSince = now
			}
			if s.opts.IdleTimeout > 0 && now.Sub(idleSince) >= s.opts.IdleTimeout {
				return "idle"
			}
		}
	}
}

func (s *server) idle() bool {
	status := s.status()
	return status.Clients == 0 && status.Running == 0 && status.Schedules == 0 && status.Warmups == 0 && status.Backlog == 0 && !bootOn(s.opts.Dir)
}

func (s *server) status() Status {
	s.mu.Lock()
	clients := len(s.clients) + s.pending
	s.mu.Unlock()
	return Status{
		ProtocolVersion: ProtocolVersion,
		Version:         s.opts.Version,
		PID:             os.Getpid(),
		Clients:         clients,
		Running:         workspace.RunningAgents(s.ws),
		Schedules:       workspace.EnabledSchedules(s.ws),
		Warmups:         workspace.EnabledWarmups(s.ws),
		Backlog:         workspace.WaitingBacklogJobs(s.ws),
	}
}

func (s *server) requestStop() { s.stopOnce.Do(func() { close(s.stop) }) }

func (s *server) accept(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				s.log.Error("accept failed", "error", err)
				s.requestStop()
			}
			return
		}
		if err := checkPeer(conn, os.Getuid()); err != nil {
			s.log.Warn("refused a connection", "error", err)
			_ = conn.Close()
			continue
		}
		s.serve(conn)
	}
}

// checkPeer accepts only a process of user uid, the user the daemon runs as.
func checkPeer(conn net.Conn, want int) error {
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return errors.New("not a Unix socket connection")
	}
	raw, err := unixConn.SyscallConn()
	if err != nil {
		return err
	}
	uid, peerErr := -1, error(nil)
	if err := raw.Control(func(fd uintptr) { uid, peerErr = peerUID(int(fd)) }); err != nil {
		return err
	}
	if peerErr != nil {
		return peerErr
	}
	if uid != want {
		return fmt.Errorf("user %d is not the daemon's user", uid)
	}
	return nil
}

func (s *server) serve(conn net.Conn) {
	cl := &client{}
	// Count the client before its first request can arrive.
	s.mu.Lock()
	s.pending++
	s.mu.Unlock()
	rpcConn := rpc.NewConn(conn, s.handler(cl))
	s.mu.Lock()
	s.pending--
	s.clients[rpcConn] = cl
	count := len(s.clients)
	s.mu.Unlock()
	s.log.Info("client connected", "clients", count)
	go func() {
		<-rpcConn.Done()
		s.mu.Lock()
		delete(s.clients, rpcConn)
		count := len(s.clients)
		s.mu.Unlock()
		cl.mu.Lock()
		info := cl.info
		cl.mu.Unlock()
		s.log.Info("client disconnected", "client", info.Name, "clients", count)
	}()
}

func (s *server) closeClients() {
	s.mu.Lock()
	conns := make([]*rpc.Conn, 0, len(s.clients))
	for conn := range s.clients {
		conns = append(conns, conn)
	}
	s.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}

// broadcast sends a workspace event to every client that has said hello.
func (s *server) broadcast(name string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		s.log.Error("event not sent", "event", name, "error", err)
		return
	}
	event := Event{Name: name, Data: raw}
	s.mu.Lock()
	defer s.mu.Unlock()
	for conn, cl := range s.clients {
		if cl.initialized.Load() {
			// A slow client must not hold up the workspace.
			go func() { _ = conn.Notify(NotifyEvent, event) }()
		}
	}
}

func (s *server) handler(cl *client) rpc.Handler {
	return func(ctx context.Context, _ *rpc.Conn, method string, params json.RawMessage) (any, error) {
		switch method {
		case MethodStatus:
			return s.status(), nil
		case MethodShutdown:
			var p ShutdownParams
			if len(params) > 0 {
				if err := json.Unmarshal(params, &p); err != nil {
					return nil, rpc.Errorf(rpc.CodeInvalidParams, "daemon/shutdown: %v", err)
				}
			}
			if running := workspace.RunningAgents(s.ws); running > 0 && !p.Force {
				return nil, rpc.Errorf(rpc.CodeFailed, "%s still running", agents(running))
			}
			s.requestStop()
			return nil, nil
		case MethodPing:
			return struct{}{}, nil
		case MethodInitialize:
			return s.initialize(cl, params)
		}
		if !cl.initialized.Load() {
			return nil, rpc.Errorf(rpc.CodeNotInitialized, "call initialize first")
		}
		name, ok := strings.CutPrefix(method, WorkspacePrefix)
		if !ok {
			return nil, rpc.Errorf(rpc.CodeMethodNotFound, "unknown method %q", method)
		}
		result, err := s.dispatch.Call(ctx, name, params)
		switch {
		case errors.Is(err, workspace.ErrUnknownMethod):
			return nil, rpc.Errorf(rpc.CodeMethodNotFound, "%v", err)
		case errors.Is(err, workspace.ErrBadArguments):
			return nil, rpc.Errorf(rpc.CodeInvalidParams, "%v", err)
		case err != nil:
			return nil, err
		}
		return result, nil
	}
}

func (s *server) initialize(cl *client, params json.RawMessage) (any, error) {
	var p InitializeParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, rpc.Errorf(rpc.CodeInvalidParams, "initialize: %v", err)
	}
	if p.ProtocolVersion != ProtocolVersion {
		data, _ := json.Marshal(IncompatibleData{ProtocolVersion: ProtocolVersion, Version: s.opts.Version})
		return nil, &rpc.Error{
			Code:    rpc.CodeIncompatible,
			Message: incompatible(p.ProtocolVersion, ProtocolVersion, s.opts.Version),
			Data:    data,
		}
	}
	if !cl.initialized.CompareAndSwap(false, true) {
		return nil, rpc.Errorf(rpc.CodeInvalidRequest, "already initialized")
	}
	cl.mu.Lock()
	cl.info = p.Client
	cl.mu.Unlock()
	s.log.Info("client initialized", "client", p.Client.Name, "version", p.Client.Version)
	return InitializeResult{
		ProtocolVersion: ProtocolVersion,
		Version:         s.opts.Version,
		OS:              runtime.GOOS,
		Arch:            runtime.GOARCH,
		Methods:         s.methods,
		Capabilities:    []string{CapabilityEvents, CapabilityCancel},
	}, nil
}

// incompatible says which side to update.
func incompatible(client, daemon int, version string) string {
	if client < daemon {
		return fmt.Sprintf("this machine runs a newer ais (%s, protocol %d) than the app (protocol %d); update the app", version, daemon, client)
	}
	return fmt.Sprintf("this machine runs an older ais (%s, protocol %d) than the app (protocol %d); update ais on this machine", version, daemon, client)
}

func agents(n int) string {
	if n == 1 {
		return "1 agent is"
	}
	return strconv.Itoa(n) + " agents are"
}

// takeLock makes this the only daemon for dir.
func takeLock(dir string) (*os.File, error) {
	file, err := os.OpenFile(filepath.Join(dir, lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errRunning
		}
		return nil, fmt.Errorf("lock %s: %w", dir, err)
	}
	_ = file.Truncate(0)
	_, _ = file.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	return file, nil
}

// openLog appends to the log, first moving a large one aside.
func openLog(path string) (io.WriteCloser, error) {
	if info, err := os.Stat(path); err == nil && info.Size() > logLimit {
		_ = os.Rename(path, path+".1")
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}
