// Package rpc is JSON-RPC 2.0 over a byte stream with one message per line,
// the framing codex app-server and MCP's stdio transport use. Both ends may
// send requests and notifications. Requests run concurrently, so a long poll
// does not hold up other calls, and either end can cancel its own request.
package rpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
)

// MaxMessage is the largest message, in bytes, either end accepts.
const MaxMessage = 64 << 20

// maxRunning bounds the requests one connection runs at once.
const maxRunning = 256

// Error codes: JSON-RPC's own, then ais's.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
	// CodeFailed is an error the method itself returned; Message is its text.
	CodeFailed = -32000
	// CodeOverloaded asks the caller to retry later.
	CodeOverloaded = -32001
	// CodeNotInitialized refuses a call made before the handshake.
	CodeNotInitialized = -32002
	// CodeIncompatible refuses a peer that speaks another protocol version.
	CodeIncompatible = -32003
	// CodeCancelled answers a request its caller cancelled.
	CodeCancelled = -32800
)

// CancelMethod is the notification that cancels a request by its id.
const CancelMethod = "$/cancelRequest"

// ErrClosed is returned for calls on a closed connection.
var ErrClosed = errors.New("the connection is closed")

// Error is a JSON-RPC error.
type Error struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// Errorf makes an Error with a code.
func Errorf(code int, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// Handler answers a request or receives a notification. For a request, its
// result is sent back as JSON (a json.RawMessage as it is); an *Error keeps
// its code, and any other error is sent as CodeFailed with its text. For a
// notification the result is dropped. ctx ends when the caller cancels the
// request or the connection closes. Notifications are delivered in order, one
// at a time, so their handler must return quickly.
type Handler func(ctx context.Context, c *Conn, method string, params json.RawMessage) (any, error)

// Conn is one JSON-RPC connection.
type Conn struct {
	reader  *bufio.Reader
	writer  io.Writer
	closer  io.Closer
	handler Handler
	// limit and maxRunning are MaxMessage and maxRunning, lowered in tests.
	limit      int
	maxRunning int

	writeMu sync.Mutex
	nextID  atomic.Int64

	mu      sync.Mutex
	pending map[int64]chan *message
	running map[string]context.CancelFunc
	closing bool
	err     error

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

// NewConn starts serving rwc with handler, which may be nil when the peer
// sends no requests or notifications.
func NewConn(rwc io.ReadWriteCloser, handler Handler) *Conn {
	return newConn(rwc, handler, MaxMessage, maxRunning)
}

func newConn(rwc io.ReadWriteCloser, handler Handler, limit, running int) *Conn {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Conn{
		reader:     bufio.NewReaderSize(rwc, 64<<10),
		writer:     rwc,
		closer:     rwc,
		handler:    handler,
		limit:      limit,
		maxRunning: running,
		pending:    map[int64]chan *message{},
		running:    map[string]context.CancelFunc{},
		ctx:        ctx,
		cancel:     cancel,
		done:       make(chan struct{}),
	}
	go c.read()
	return c
}

// Done is closed when the connection ends.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err says why the connection ended: nil while it is open, ErrClosed after
// Close, or the read error, io.EOF when the peer went away.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close ends the connection. Pending calls return ErrClosed.
func (c *Conn) Close() error {
	c.shutdown(ErrClosed)
	<-c.done
	return nil
}

func (c *Conn) shutdown(reason error) {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return
	}
	c.closing = true
	c.err = reason
	c.mu.Unlock()
	c.cancel()
	_ = c.closer.Close()
}

// Call sends a request and waits for its answer, which is decoded into result
// unless result is nil. Cancelling ctx tells the peer to stop and returns
// ctx's error. An error from the peer is an *Error.
func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	raw, err := encodeParams(params)
	if err != nil {
		return err
	}
	id := c.nextID.Add(1)
	reply := make(chan *message, 1)
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return ErrClosed
	}
	c.pending[id] = reply
	c.mu.Unlock()
	forget := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}
	idText := json.RawMessage(strconv.FormatInt(id, 10))
	if err := c.send(message{ID: idText, Method: method, Params: raw}); err != nil {
		forget()
		return err
	}
	select {
	case answer := <-reply:
		if answer == nil {
			return c.closedError()
		}
		if answer.Error != nil {
			return answer.Error
		}
		if result == nil {
			return nil
		}
		if err := json.Unmarshal(answer.Result, result); err != nil {
			return fmt.Errorf("%s: unexpected result: %w", method, err)
		}
		return nil
	case <-ctx.Done():
		forget()
		_ = c.Notify(CancelMethod, map[string]json.RawMessage{"id": idText})
		return ctx.Err()
	case <-c.done:
		forget()
		return c.closedError()
	}
}

// Notify sends a notification.
func (c *Conn) Notify(method string, params any) error {
	raw, err := encodeParams(params)
	if err != nil {
		return err
	}
	return c.send(message{Method: method, Params: raw})
}

func (c *Conn) closedError() error {
	if err := c.Err(); err != nil && !errors.Is(err, ErrClosed) {
		return fmt.Errorf("%w: %w", ErrClosed, err)
	}
	return ErrClosed
}

func encodeParams(params any) (json.RawMessage, error) {
	switch p := params.(type) {
	case nil:
		return nil, nil
	case json.RawMessage:
		return p, nil
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("encode parameters: %w", err)
	}
	return raw, nil
}

func (c *Conn) send(m message) error {
	m.JSONRPC = "2.0"
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(data) > c.limit {
		return fmt.Errorf("the message is larger than %s", size(c.limit))
	}
	data = append(data, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	select {
	case <-c.done:
		return c.closedError()
	default:
	}
	if _, err := c.writer.Write(data); err != nil {
		go c.shutdown(err)
		return fmt.Errorf("%w: %w", ErrClosed, err)
	}
	return nil
}

var errTooLarge = errors.New("message too large")

func size(n int) string {
	if n >= 1<<20 {
		return strconv.Itoa(n>>20) + " MiB"
	}
	return strconv.Itoa(n) + " bytes"
}

// readLine reads one line without its newline. A line over MaxMessage is
// skipped and reported as errTooLarge, so the stream stays usable.
func (c *Conn) readLine() ([]byte, error) {
	var line []byte
	tooLarge := false
	for {
		chunk, err := c.reader.ReadSlice('\n')
		if !tooLarge {
			if len(line)+len(chunk) > c.limit+1 {
				tooLarge, line = true, nil
			} else {
				line = append(line, chunk...)
			}
		}
		switch {
		case err == nil:
			if tooLarge {
				return nil, errTooLarge
			}
			return bytes.TrimRight(line, "\r\n"), nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && len(line) > 0 && !tooLarge:
			// A last message without a newline still counts.
			return line, nil
		default:
			return nil, err
		}
	}
}

func (c *Conn) read() {
	var wg sync.WaitGroup
	defer func() {
		c.mu.Lock()
		for id, reply := range c.pending {
			close(reply)
			delete(c.pending, id)
		}
		c.mu.Unlock()
		wg.Wait()
		close(c.done)
	}()
	for {
		line, err := c.readLine()
		if errors.Is(err, errTooLarge) {
			_ = c.send(message{ID: json.RawMessage("null"), Error: Errorf(CodeInvalidRequest, "the message is larger than %s", size(c.limit))})
			continue
		}
		if err != nil {
			c.shutdown(err)
			return
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var m message
		if err := json.Unmarshal(line, &m); err != nil {
			_ = c.send(message{ID: json.RawMessage("null"), Error: Errorf(CodeParseError, "the message is not valid JSON")})
			continue
		}
		hasID := len(m.ID) > 0 && string(m.ID) != "null"
		switch {
		case m.Method != "" && hasID:
			if !c.start(m, &wg) {
				_ = c.send(message{ID: m.ID, Error: Errorf(CodeOverloaded, "too many requests at once; retry later")})
			}
		case m.Method == CancelMethod:
			var cancel struct {
				ID json.RawMessage `json:"id"`
			}
			if json.Unmarshal(m.Params, &cancel) == nil {
				c.mu.Lock()
				if stop := c.running[string(cancel.ID)]; stop != nil {
					stop()
				}
				c.mu.Unlock()
			}
		case m.Method != "":
			if c.handler != nil {
				_, _ = c.handler(c.ctx, c, m.Method, m.Params)
			}
		case hasID:
			c.answer(m)
		case m.Error != nil || m.Result != nil:
			// A response nobody can match, such as an error about an
			// unreadable message. Answering it could start a loop.
		default:
			_ = c.send(message{ID: json.RawMessage("null"), Error: Errorf(CodeInvalidRequest, "a message needs a method or an id")})
		}
	}
}

// answer delivers a response to the call waiting for it.
func (c *Conn) answer(m message) {
	id, err := strconv.ParseInt(string(m.ID), 10, 64)
	if err != nil {
		return
	}
	c.mu.Lock()
	reply := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if reply != nil {
		copied := m
		reply <- &copied
	}
}

// start runs a request in its own goroutine, unless too many are running.
func (c *Conn) start(m message, wg *sync.WaitGroup) bool {
	key := string(m.ID)
	ctx, cancel := context.WithCancel(c.ctx)
	c.mu.Lock()
	if len(c.running) >= c.maxRunning {
		c.mu.Unlock()
		cancel()
		return false
	}
	if previous := c.running[key]; previous != nil {
		// A reused id replaces the earlier request's cancel function; the
		// earlier one still answers.
		previous()
	}
	c.running[key] = cancel
	c.mu.Unlock()
	wg.Add(1)
	go func() {
		defer wg.Done()
		result, err := c.run(ctx, m)
		cancelled := ctx.Err() != nil && c.ctx.Err() == nil
		c.mu.Lock()
		delete(c.running, key)
		c.mu.Unlock()
		cancel()
		reply := message{ID: m.ID}
		switch {
		case err == nil:
			reply.Result = result
		case cancelled && errors.Is(err, context.Canceled):
			reply.Error = Errorf(CodeCancelled, "the request was cancelled")
		default:
			var rpcErr *Error
			if errors.As(err, &rpcErr) {
				reply.Error = rpcErr
			} else {
				reply.Error = &Error{Code: CodeFailed, Message: err.Error()}
			}
		}
		if err := c.send(reply); err != nil && !errors.Is(err, ErrClosed) {
			_ = c.send(message{ID: m.ID, Error: Errorf(CodeInternalError, "%s: %v", m.Method, err)})
		}
	}()
	return true
}

func (c *Conn) run(ctx context.Context, m message) (result json.RawMessage, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result, err = nil, Errorf(CodeInternalError, "%s failed unexpectedly: %v", m.Method, recovered)
		}
	}()
	if c.handler == nil {
		return nil, Errorf(CodeMethodNotFound, "unknown method %q", m.Method)
	}
	value, err := c.handler(ctx, c, m.Method, m.Params)
	if err != nil {
		return nil, err
	}
	switch v := value.(type) {
	case json.RawMessage:
		if len(v) == 0 {
			return json.RawMessage("null"), nil
		}
		return v, nil
	case nil:
		return json.RawMessage("null"), nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil, Errorf(CodeInternalError, "%s: %v", m.Method, err)
	}
	return data, nil
}
