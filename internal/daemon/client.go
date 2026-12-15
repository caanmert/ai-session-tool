package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"

	"github.com/caanmert/ai-session-tool/internal/rpc"
)

// Client is an initialized connection to a daemon.
type Client struct {
	conn *rpc.Conn
	// Info describes the daemon.
	Info InitializeResult
}

// Connect says hello on rwc, such as the standard input and output of
// `ais serve --stdio` run over SSH, and returns the connection. onEvent, if
// set, receives workspace events and must return quickly. An incompatible
// daemon gives an *rpc.Error with rpc.CodeIncompatible.
func Connect(ctx context.Context, rwc io.ReadWriteCloser, client ClientInfo, onEvent func(Event)) (*Client, error) {
	conn := rpc.NewConn(rwc, func(_ context.Context, _ *rpc.Conn, method string, params json.RawMessage) (any, error) {
		if method == NotifyEvent && onEvent != nil {
			var event Event
			if json.Unmarshal(params, &event) == nil {
				onEvent(event)
			}
		}
		return nil, nil
	})
	var info InitializeResult
	err := conn.Call(ctx, MethodInitialize, InitializeParams{ProtocolVersion: ProtocolVersion, Client: client}, &info)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &Client{conn: conn, Info: info}, nil
}

// Call runs a workspace method with its arguments in parameter order and
// returns its result as JSON.
func (c *Client) Call(ctx context.Context, method string, args ...any) (json.RawMessage, error) {
	params, err := json.Marshal(append([]any{}, args...))
	if err != nil {
		return nil, err
	}
	return c.CallRaw(ctx, method, params)
}

// CallRaw runs a workspace method with its arguments already encoded as a
// JSON array.
func (c *Client) CallRaw(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	var result json.RawMessage
	if err := c.conn.Call(ctx, WorkspacePrefix+method, params, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// Status asks the daemon what it is doing.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var status Status
	err := c.conn.Call(ctx, MethodStatus, nil, &status)
	return status, err
}

// Done is closed when the connection ends.
func (c *Client) Done() <-chan struct{} { return c.conn.Done() }

// Close ends the connection. The daemon and its agents keep running.
func (c *Client) Close() error { return c.conn.Close() }

// ReadStatus asks the daemon in dir what it is doing, without starting one.
func ReadStatus(ctx context.Context, dir string) (Status, error) {
	status, err := probe(ctx, SocketPath(dir))
	if err != nil {
		return Status{}, notRunning(err)
	}
	return status, nil
}

// Stop asks the daemon in dir to stop. Without force it refuses while agents
// are running.
func Stop(ctx context.Context, dir string, force bool) error {
	socket := SocketPath(dir)
	if _, err := probe(ctx, socket); err != nil {
		return notRunning(err)
	}
	if err := stopDaemon(ctx, socket, force); err != nil {
		return err
	}
	return waitGone(ctx, socket, 15*time.Second)
}

// ErrNotRunning means no daemon answers in the folder.
var ErrNotRunning = errors.New("no daemon is running")

func notRunning(err error) error {
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) {
		return ErrNotRunning
	}
	return fmt.Errorf("%w: %w", ErrNotRunning, err)
}
