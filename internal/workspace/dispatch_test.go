package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

type dispatchTarget struct{ calls []string }

type dispatchPair struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (d *dispatchTarget) Nothing()               { d.calls = append(d.calls, "nothing") }
func (d *dispatchTarget) Value() []string        { return nil }
func (d *dispatchTarget) Fail(text string) error { return errors.New(text) }
func (d *dispatchTarget) Echo(p dispatchPair, n int) (dispatchPair, error) {
	p.Count += n
	return p, nil
}
func (d *dispatchTarget) Context(ctx context.Context, key string) (string, error) {
	value, _ := ctx.Value(dispatchKey{}).(string)
	return value + "/" + key, nil
}
func (d *dispatchTarget) Panics() error { panic("boom") }
func (d *dispatchTarget) Close()        { d.calls = append(d.calls, "close") }

type dispatchKey struct{}

func dispatchCall(t *testing.T, d *Dispatcher, method, params string) (string, error) {
	t.Helper()
	out, err := d.Call(context.WithValue(context.Background(), dispatchKey{}, "ctx"), method, json.RawMessage(params))
	return string(out), err
}

func TestDispatcherCalls(t *testing.T) {
	target := &dispatchTarget{}
	d := newDispatcher(target)
	for _, tc := range []struct{ method, params, want string }{
		{"Nothing", "", "null"},
		{"Nothing", "null", "null"},
		{"Nothing", "[]", "null"},
		// A nil slice is null, as the window's bindings have always sent it.
		{"Value", "[]", "null"},
		{"Echo", `[{"name":"a","count":1}, 2]`, `{"name":"a","count":3}`},
		{"Context", `["key"]`, `"ctx/key"`},
	} {
		got, err := dispatchCall(t, d, tc.method, tc.params)
		if err != nil || got != tc.want {
			t.Errorf("%s(%s) = %s, %v; want %s", tc.method, tc.params, got, err, tc.want)
		}
	}
	if !slices.Equal(target.calls, []string{"nothing", "nothing", "nothing"}) {
		t.Errorf("calls: %v", target.calls)
	}
}

func TestDispatcherErrors(t *testing.T) {
	target := &dispatchTarget{}
	d := newDispatcher(target)
	for _, tc := range []struct{ method, params, want string }{
		// The method's own error passes through unchanged.
		{"Fail", `["no project"]`, "no project"},
		{"Missing", `[]`, `unknown method "Missing"`},
		{"Close", `[]`, `unknown method "Close"`},
		{"Echo", `[{"name":"a"}]`, "Echo takes 2 arguments, received 1"},
		{"Echo", `[{"name":"a"}, 1, 2]`, "Echo takes 2 arguments, received 3"},
		{"Echo", `[{"name":"a"}, "two"]`, "Echo: argument 2:"},
		{"Echo", `{"name":"a"}`, "Echo: arguments must be a JSON array"},
		{"Panics", `[]`, "Panics failed unexpectedly: boom"},
	} {
		got, err := dispatchCall(t, d, tc.method, tc.params)
		if err == nil || got != "" || !strings.HasPrefix(err.Error(), tc.want) {
			t.Errorf("%s(%s) = %q, %v; want error %q", tc.method, tc.params, got, err, tc.want)
		}
	}
	if _, err := dispatchCall(t, d, "Missing", "[]"); !errors.Is(err, ErrUnknownMethod) {
		t.Errorf("unknown method error: %v", err)
	}
	if _, err := dispatchCall(t, d, "Echo", "[1]"); !errors.Is(err, ErrBadArguments) {
		t.Errorf("argument error: %v", err)
	}
	if _, err := dispatchCall(t, d, "Fail", `["x"]`); errors.Is(err, ErrBadArguments) {
		t.Errorf("a method's own error matched ErrBadArguments: %v", err)
	}
	if len(target.calls) != 0 {
		t.Errorf("a refused call ran: %v", target.calls)
	}
}

type badTarget struct{}

func (badTarget) Three() (int, int, error) { return 0, 0, nil }

func TestDispatcherRefusesUnsupportedSignatures(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected a panic for a method returning three results")
		}
	}()
	newDispatcher(badTarget{})
}

func TestWorkspaceDispatcher(t *testing.T) {
	methods := NewDispatcher(&Workspace{}).Methods()
	for _, name := range []string{"ReadChat", "SendChat", "Refresh", "ListRuns", "ReadTerminal"} {
		if !slices.Contains(methods, name) {
			t.Errorf("%s is not offered", name)
		}
	}
	if slices.Contains(methods, "Close") {
		t.Error("Close is offered")
	}
}
