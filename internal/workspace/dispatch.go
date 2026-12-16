package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
)

// ErrUnknownMethod is returned for a method the Dispatcher does not offer.
var ErrUnknownMethod = errors.New("unknown method")

// ErrBadArguments matches an error about a call's arguments, before the
// method ran.
var ErrBadArguments = errors.New("bad arguments")

type argumentError struct {
	text  string
	cause error
}

func (e *argumentError) Error() string        { return e.text }
func (e *argumentError) Unwrap() error        { return e.cause }
func (e *argumentError) Is(target error) bool { return target == ErrBadArguments }

func badArguments(cause error, format string, args ...any) error {
	return &argumentError{text: fmt.Sprintf(format, args...), cause: cause}
}

// notOffered are exported methods that only the owner of a Workspace may call.
var notOffered = map[string]bool{"Close": true}

var (
	contextType = reflect.TypeFor[context.Context]()
	errorType   = reflect.TypeFor[error]()
)

// Dispatcher calls a Workspace's exported methods by name, with the arguments
// as a JSON array in parameter order: the same convention as the desktop
// window's bindings. The window on this machine and, later, other machines'
// connections use it, so a call behaves the same wherever it comes from.
type Dispatcher struct {
	target  reflect.Value
	methods map[string]reflect.Method
}

// NewDispatcher offers the exported methods of w. A method may take a
// context.Context first, which Call fills in, and may return nothing, a
// value, an error, or a value and an error.
func NewDispatcher(w *Workspace) *Dispatcher {
	return newDispatcher(w)
}

func newDispatcher(target any) *Dispatcher {
	value := reflect.ValueOf(target)
	kind := value.Type()
	d := &Dispatcher{target: value, methods: map[string]reflect.Method{}}
	for i := range kind.NumMethod() {
		method := kind.Method(i)
		if notOffered[method.Name] {
			continue
		}
		if err := checkSignature(method.Type); err != nil {
			panic(fmt.Sprintf("workspace: %s cannot be dispatched: %v", method.Name, err))
		}
		d.methods[method.Name] = method
	}
	return d
}

func checkSignature(kind reflect.Type) error {
	switch kind.NumOut() {
	case 0, 1:
	case 2:
		if kind.Out(1) != errorType {
			return errors.New("a second result must be an error")
		}
	default:
		return errors.New("it returns more than two results")
	}
	// The receiver is parameter 0.
	for i := 2; i < kind.NumIn(); i++ {
		if kind.In(i) == contextType {
			return errors.New("only the first parameter may be a context")
		}
	}
	return nil
}

// Methods lists the offered method names in order.
func (d *Dispatcher) Methods() []string {
	names := make([]string, 0, len(d.methods))
	for name := range d.methods {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Call runs method with params, a JSON array of its arguments (empty or null
// when it takes none), and returns its result as JSON: null when it returns
// no value. The method's own error is returned unchanged.
func (d *Dispatcher) Call(ctx context.Context, method string, params json.RawMessage) (result json.RawMessage, err error) {
	m, ok := d.methods[method]
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrUnknownMethod, method)
	}
	var raw []json.RawMessage
	if len(params) > 0 && string(params) != "null" {
		if err := json.Unmarshal(params, &raw); err != nil {
			return nil, badArguments(err, "%s: arguments must be a JSON array: %v", method, err)
		}
	}
	kind := m.Type
	in := []reflect.Value{d.target}
	first := 1
	if kind.NumIn() > 1 && kind.In(1) == contextType {
		in = append(in, reflect.ValueOf(ctx))
		first = 2
	}
	if want := kind.NumIn() - first; len(raw) != want {
		return nil, badArguments(nil, "%s takes %d arguments, received %d", method, want, len(raw))
	}
	for i, arg := range raw {
		value := reflect.New(kind.In(first + i))
		if err := json.Unmarshal(arg, value.Interface()); err != nil {
			return nil, badArguments(err, "%s: argument %d: %v", method, i+1, err)
		}
		in = append(in, value.Elem())
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			result, err = nil, fmt.Errorf("%s failed unexpectedly: %v", method, recovered)
		}
	}()
	out := m.Func.Call(in)
	if n := len(out); n > 0 && kind.Out(n-1) == errorType {
		if failure := out[n-1].Interface(); failure != nil {
			return nil, failure.(error)
		}
		out = out[:n-1]
	}
	if len(out) == 0 {
		return json.RawMessage("null"), nil
	}
	data, err := json.Marshal(out[0].Interface())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	return data, nil
}
