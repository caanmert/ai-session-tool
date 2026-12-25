package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/caanmert/ai-session-tool/internal/rpc"
)

// ServeOptions configure Serve.
type ServeOptions struct {
	// Dir is the daemon's folder; see DefaultDir.
	Dir string
	// Executable is the ais to start a daemon with.
	Executable string
	// Version is that ais's version.
	Version string
	// Stdin and Stdout are the client's connection, such as an SSH channel.
	Stdin  io.Reader
	Stdout io.Writer
	// Ready is how long to wait for a starting daemon; zero means 15 seconds.
	Ready time.Duration
}

// Serve connects the client on Stdin and Stdout to this user's daemon,
// starting it when none is running, and relays until either side closes.
//
// A daemon that speaks another protocol is replaced when it is idle. When it
// is still running agents it is left alone, and the client's first request
// is answered with an error that says so, as is any other failure to
// connect, so the client can show why.
//
// When the daemon starts at boot, it starts with this ais from now on, and an
// idle daemon of another version is replaced too: it would otherwise run
// until the machine restarts.
func Serve(ctx context.Context, opts ServeOptions) error {
	if opts.Ready <= 0 {
		opts.Ready = 15 * time.Second
	}
	conn, err := connectDaemon(ctx, opts)
	if err != nil {
		code := rpc.CodeFailed
		var rpcErr *rpc.Error
		if errors.As(err, &rpcErr) {
			code = rpcErr.Code
		}
		refuse(opts.Stdin, opts.Stdout, code, err.Error())
		return err
	}
	defer conn.Close()
	return relay(conn, opts.Stdin, opts.Stdout)
}

// connectDaemon returns a connection to a daemon that speaks this
// protocol, starting or replacing one as needed.
func connectDaemon(ctx context.Context, opts ServeOptions) (net.Conn, error) {
	socket := SocketPath(opts.Dir)
	atBoot := bootOn(opts.Dir)
	if atBoot {
		// The boot service keeps its previous ais if this fails.
		_ = linkBoot(opts.Dir, stableExecutable(opts.Executable))
	}
	status, err := probe(ctx, socket)
	if err != nil {
		if err := prepareDir(opts.Dir); err != nil {
			return nil, err
		}
		if status, err = startAndWait(ctx, opts); err != nil {
			return nil, err
		}
	}
	if status.ProtocolVersion != ProtocolVersion {
		if status.Running > 0 {
			return nil, &rpc.Error{Code: rpc.CodeIncompatible, Message: fmt.Sprintf(
				"%s still running on the previous version of ais on this machine (%s, protocol %d). "+
					"Connect again when they finish, or stop them with `ais daemon stop --force` there.",
				agents(status.Running), status.Version, status.ProtocolVersion)}
		}
		if err := stopDaemon(ctx, socket, false); err != nil {
			return nil, fmt.Errorf("stop the previous daemon: %w", err)
		}
		if status, err = replace(ctx, opts); err != nil {
			return nil, err
		}
		if status.ProtocolVersion != ProtocolVersion {
			return nil, fmt.Errorf("the daemon that started speaks protocol %d, not %d", status.ProtocolVersion, ProtocolVersion)
		}
	} else if atBoot && status.Version != opts.Version && status.Running == 0 && status.Clients <= 1 {
		// The probe is that one client. A daemon that refuses to stop, as when
		// an agent just started, is used as it is.
		if stopDaemon(ctx, socket, false) == nil {
			if _, err := replace(ctx, opts); err != nil {
				return nil, err
			}
		}
	}
	return (&net.Dialer{}).DialContext(ctx, "unix", socket)
}

// replace starts a daemon once the one that was asked to stop is gone.
func replace(ctx context.Context, opts ServeOptions) (Status, error) {
	if err := waitGone(ctx, SocketPath(opts.Dir), opts.Ready); err != nil {
		return Status{}, err
	}
	return startAndWait(ctx, opts)
}

func startAndWait(ctx context.Context, opts ServeOptions) (Status, error) {
	if err := start(ctx, opts.Dir, opts.Executable); err != nil {
		return Status{}, err
	}
	return waitReady(ctx, SocketPath(opts.Dir), opts.Ready)
}

// probe asks the daemon on socket for its status on a connection of its own.
func probe(ctx context.Context, socket string) (Status, error) {
	var status Status
	err := withDaemon(ctx, socket, func(c *rpc.Conn) error {
		return c.Call(ctx, MethodStatus, nil, &status)
	})
	return status, err
}

// stopDaemon asks the daemon on socket to stop.
func stopDaemon(ctx context.Context, socket string, force bool) error {
	return withDaemon(ctx, socket, func(c *rpc.Conn) error {
		err := c.Call(ctx, MethodShutdown, ShutdownParams{Force: force}, nil)
		if errors.Is(err, rpc.ErrClosed) {
			// The daemon stopped before its reply arrived.
			return nil
		}
		return err
	})
}

func withDaemon(ctx context.Context, socket string, use func(*rpc.Conn) error) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		return err
	}
	c := rpc.NewConn(conn, nil)
	defer c.Close()
	return use(c)
}

func waitReady(ctx context.Context, socket string, limit time.Duration) (Status, error) {
	deadline := time.Now().Add(limit)
	for {
		status, err := probe(ctx, socket)
		if err == nil {
			return status, nil
		}
		if time.Now().After(deadline) {
			return Status{}, fmt.Errorf("the daemon did not start within %s; see %s: %w", limit, LogPath(dirOf(socket)), err)
		}
		select {
		case <-ctx.Done():
			return Status{}, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func waitGone(ctx context.Context, socket string, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for {
		if _, err := os.Stat(socket); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("the previous daemon did not stop")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func dirOf(socket string) string {
	return socket[:len(socket)-len(socketName)-1]
}

// relay copies between the client and the daemon until the daemon's side
// ends. The client closing its input closes the daemon's side for writing,
// which ends the connection.
func relay(conn net.Conn, in io.Reader, out io.Writer) error {
	go func() {
		_, _ = io.Copy(conn, in)
		if unixConn, ok := conn.(*net.UnixConn); ok {
			_ = unixConn.CloseWrite()
		} else {
			_ = conn.Close()
		}
	}()
	_, err := io.Copy(out, conn)
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// refuse answers the client's first request with an error, so a client
// that cannot read standard error still learns why it cannot connect.
func refuse(in io.Reader, out io.Writer, code int, text string) {
	lines := make(chan []byte, 1)
	go func() {
		line, _ := bufio.NewReader(in).ReadBytes('\n')
		lines <- line
	}()
	id := json.RawMessage("null")
	select {
	case line := <-lines:
		var request struct {
			ID json.RawMessage `json:"id"`
		}
		if json.Unmarshal(line, &request) == nil && len(request.ID) > 0 {
			id = request.ID
		}
	case <-time.After(10 * time.Second):
	}
	reply, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": rpc.Error{Code: code, Message: text}})
	_, _ = out.Write(append(reply, '\n'))
}
