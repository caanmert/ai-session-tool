package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// pair connects two Conns over an in-memory pipe.
func pair(t *testing.T, server Handler) (client, peer *Conn) {
	t.Helper()
	a, b := net.Pipe()
	peer = NewConn(b, server)
	client = NewConn(a, nil)
	t.Cleanup(func() {
		_ = client.Close()
		_ = peer.Close()
	})
	return client, peer
}

func echo(ctx context.Context, _ *Conn, method string, params json.RawMessage) (any, error) {
	switch method {
	case "echo":
		return params, nil
	case "nothing":
		return nil, nil
	case "fail":
		return nil, errors.New("the project is gone")
	case "coded":
		return nil, Errorf(CodeNotInitialized, "say hello first")
	case "panic":
		panic("boom")
	case "wait":
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return nil, Errorf(CodeMethodNotFound, "unknown method %q", method)
}

func TestCallResultsAndErrors(t *testing.T) {
	client, _ := pair(t, echo)
	ctx := context.Background()
	var got map[string]int
	if err := client.Call(ctx, "echo", map[string]int{"a": 1}, &got); err != nil || got["a"] != 1 {
		t.Fatalf("echo: %v %v", got, err)
	}
	if err := client.Call(ctx, "nothing", nil, nil); err != nil {
		t.Fatalf("nothing: %v", err)
	}
	for method, want := range map[string]struct {
		code int
		text string
	}{
		"fail":    {CodeFailed, "the project is gone"},
		"coded":   {CodeNotInitialized, "say hello first"},
		"missing": {CodeMethodNotFound, `unknown method "missing"`},
		"panic":   {CodeInternalError, "panic failed unexpectedly: boom"},
	} {
		err := client.Call(ctx, method, nil, nil)
		var rpcErr *Error
		if !errors.As(err, &rpcErr) || rpcErr.Code != want.code || rpcErr.Message != want.text {
			t.Errorf("%s: %v", method, err)
		}
	}
}

func TestRequestsRunConcurrently(t *testing.T) {
	release := make(chan struct{})
	client, _ := pair(t, func(ctx context.Context, c *Conn, method string, params json.RawMessage) (any, error) {
		if method == "block" {
			<-release
			return "released", nil
		}
		return echo(ctx, c, method, params)
	})
	blocked := make(chan error, 1)
	go func() {
		var out string
		err := client.Call(context.Background(), "block", nil, &out)
		if err == nil && out != "released" {
			err = errors.New("wrong result " + out)
		}
		blocked <- err
	}()
	// A long call does not hold up a short one.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var n int
	if err := client.Call(ctx, "echo", 7, &n); err != nil || n != 7 {
		t.Fatalf("echo behind a blocked call: %v %v", n, err)
	}
	close(release)
	if err := <-blocked; err != nil {
		t.Fatal(err)
	}
}

func TestCancelStopsThePeersRequest(t *testing.T) {
	stopped := make(chan error, 1)
	client, _ := pair(t, func(ctx context.Context, _ *Conn, _ string, _ json.RawMessage) (any, error) {
		<-ctx.Done()
		stopped <- ctx.Err()
		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	if err := client.Call(ctx, "wait", nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("call: %v", err)
	}
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("handler: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the peer's handler was not cancelled")
	}
}

func TestNotificationsArriveInOrder(t *testing.T) {
	var mu sync.Mutex
	var seen []int
	all := make(chan struct{})
	a, b := net.Pipe()
	receiver := NewConn(a, func(_ context.Context, _ *Conn, method string, params json.RawMessage) (any, error) {
		var n int
		_ = json.Unmarshal(params, &n)
		mu.Lock()
		seen = append(seen, n)
		if len(seen) == 50 {
			close(all)
		}
		mu.Unlock()
		return nil, nil
	})
	sender := NewConn(b, nil)
	t.Cleanup(func() { _ = receiver.Close(); _ = sender.Close() })
	for i := range 50 {
		if err := sender.Notify("event", i); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-all:
	case <-time.After(2 * time.Second):
		t.Fatal("notifications did not arrive")
	}
	for i, n := range seen {
		if n != i {
			t.Fatalf("out of order: %v", seen)
		}
	}
}

// raw talks to a Conn line by line, as a peer with its own framing would.
func raw(t *testing.T, handler Handler, limit int) (*bufio.Reader, io.Writer) {
	t.Helper()
	a, b := net.Pipe()
	conn := newConn(b, handler, limit, maxRunning)
	t.Cleanup(func() { _ = a.Close(); _ = conn.Close() })
	return bufio.NewReader(a), a
}

func readMessage(t *testing.T, r *bufio.Reader) message {
	t.Helper()
	line, err := r.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	return m
}

func TestFramingAndBadInput(t *testing.T) {
	r, w := raw(t, echo, 200)
	write := func(text string) {
		t.Helper()
		if _, err := io.WriteString(w, text); err != nil {
			t.Fatal(err)
		}
	}
	// Two messages in one write, one ending in CRLF.
	write(`{"jsonrpc":"2.0","id":1,"method":"echo","params":"a"}` + "\r\n" + `{"jsonrpc":"2.0","id":"two","method":"echo","params":"b"}` + "\n")
	results := map[string]string{}
	for range 2 {
		m := readMessage(t, r)
		results[string(m.ID)] = string(m.Result)
	}
	if results["1"] != `"a"` || results[`"two"`] != `"b"` {
		t.Fatalf("results: %v", results)
	}
	write("not json\n")
	if m := readMessage(t, r); m.Error == nil || m.Error.Code != CodeParseError || string(m.ID) != "null" {
		t.Fatalf("parse error: %+v", m)
	}
	write(`{"jsonrpc":"2.0","id":3,"method":"echo","params":"` + strings.Repeat("x", 300) + `"}` + "\n")
	if m := readMessage(t, r); m.Error == nil || m.Error.Code != CodeInvalidRequest || !strings.Contains(m.Error.Message, "larger than 200 bytes") {
		t.Fatalf("oversized: %+v", m)
	}
	// An error response nobody asked for is not answered, so two peers
	// cannot bounce errors back and forth.
	write(`{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"bad"}}` + "\n")
	// The stream is still usable after all of the above.
	write(`{"jsonrpc":"2.0","id":4,"method":"echo","params":"ok"}` + "\n")
	if m := readMessage(t, r); string(m.ID) != "4" || string(m.Result) != `"ok"` {
		t.Fatalf("after bad input: %+v", m)
	}
}

func TestOverloadedConnectionRefusesMore(t *testing.T) {
	release := make(chan struct{})
	a, b := net.Pipe()
	conn := newConn(b, func(context.Context, *Conn, string, json.RawMessage) (any, error) {
		<-release
		return nil, nil
	}, MaxMessage, 1)
	t.Cleanup(func() { close(release); _ = a.Close(); _ = conn.Close() })
	r := bufio.NewReader(a)
	if _, err := io.WriteString(a, `{"jsonrpc":"2.0","id":1,"method":"block"}`+"\n"+`{"jsonrpc":"2.0","id":2,"method":"block"}`+"\n"); err != nil {
		t.Fatal(err)
	}
	if m := readMessage(t, r); string(m.ID) != "2" || m.Error == nil || m.Error.Code != CodeOverloaded {
		t.Fatalf("second request: %+v", m)
	}
}

func TestClosingFailsPendingCalls(t *testing.T) {
	client, peer := pair(t, echo)
	done := make(chan error, 1)
	go func() { done <- client.Call(context.Background(), "wait", nil, nil) }()
	time.Sleep(50 * time.Millisecond)
	_ = peer.Close()
	select {
	case err := <-done:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("pending call: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pending call did not end")
	}
	<-client.Done()
	if err := client.Call(context.Background(), "echo", 1, nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("call after close: %v", err)
	}
	if !errors.Is(client.Err(), io.EOF) && !errors.Is(client.Err(), io.ErrClosedPipe) {
		t.Fatalf("reason: %v", client.Err())
	}
}
