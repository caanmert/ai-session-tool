package main

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"testing"

	"github.com/caanmert/ai-session-tool/internal/workspace"
)

// The frontend reaches the workspace through Call and the window through the
// App's own methods. Each method must be on exactly one side, and every
// method the frontend calls must exist there.
func TestFrontendMethodsMatchBindings(t *testing.T) {
	source, err := os.ReadFile("frontend/src/api.ts")
	if err != nil {
		t.Fatal(err)
	}
	found := func(pattern string, group int) []string {
		var names []string
		for _, match := range regexp.MustCompile(pattern).FindAllStringSubmatch(string(source), -1) {
			names = append(names, match[group])
		}
		sort.Strings(names)
		return slices.Compact(names)
	}
	workspaceCalls := found(`call\("(\w+)"`, 1)
	windowCalls := found(`backend\(\)\.(\w+)\(`, 1)
	block := regexp.MustCompile(`(?s)export const windowMethods = \[(.*?)\] as const`).FindSubmatch(source)
	if block == nil {
		t.Fatal("windowMethods not found in api.ts")
	}
	var windowMethods []string
	for _, match := range regexp.MustCompile(`"(\w+)"`).FindAllSubmatch(block[1], -1) {
		windowMethods = append(windowMethods, string(match[1]))
	}
	sort.Strings(windowMethods)

	offered := workspace.NewDispatcher(&workspace.Workspace{}).Methods()
	if !slices.Equal(workspaceCalls, offered) {
		t.Errorf("api.ts calls through Call:\n%v\nthe workspace offers:\n%v", workspaceCalls, offered)
	}
	var bound []string
	kind := reflect.TypeFor[*App]()
	for i := range kind.NumMethod() {
		if name := kind.Method(i).Name; name != "Call" {
			bound = append(bound, name)
		}
	}
	sort.Strings(bound)
	if !slices.Equal(windowMethods, bound) {
		t.Errorf("windowMethods in api.ts:\n%v\nthe App binds:\n%v", windowMethods, bound)
	}
	direct := append([]string{"Call"}, windowMethods...)
	sort.Strings(direct)
	if !slices.Equal(windowCalls, direct) {
		t.Errorf("api.ts calls on the window directly: %v", windowCalls)
	}
	for _, name := range windowMethods {
		if slices.Contains(offered, name) {
			t.Errorf("%s is both a window method and a workspace method", name)
		}
	}
}
