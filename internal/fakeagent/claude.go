// Package fakeagent stands in for the agents' command-line tools in tests
// that run ais as a separate program, so no model is contacted. Only tests
// import it.
package fakeagent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"slices"
)

// Claude speaks Claude Code's stream-JSON control protocol as the chat
// tests' fake does: it answers the initialize request, then for each message
// asks to write a file, waits for the answer and replies.
func Claude(args []string) int {
	if slices.Contains(args, "--version") {
		fmt.Println("2.1.999 (Claude Code)")
		return 0
	}
	if !slices.Contains(args, "stream-json") {
		return interactive("claude")
	}
	decoder := json.NewDecoder(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	read := func() map[string]any {
		var v map[string]any
		if decoder.Decode(&v) != nil {
			os.Exit(0)
		}
		return v
	}
	emit := func(v any) {
		if encoder.Encode(v) != nil {
			os.Exit(3)
		}
	}
	first := read()
	if first["type"] != "control_request" || first["request_id"] != "ais-initialize" {
		// Another kind of query, such as the model list: answer nothing.
		for {
			read()
		}
	}
	emit(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": "ais-initialize"}})
	message := fmt.Sprintf("message-%d", os.Getpid())
	for {
		if read()["type"] != "user" {
			continue
		}
		emit(map[string]any{"type": "control_request", "request_id": "approval", "request": map[string]any{
			"subtype": "can_use_tool", "tool_name": "Write", "input": map[string]any{"file_path": "app.txt", "content": "example"},
		}})
		for read()["type"] != "control_response" {
		}
		emit(map[string]any{"type": "assistant", "message": map[string]any{"id": message, "model": "model-a", "content": []any{map[string]any{"type": "text", "text": "Hello from claude"}}}})
		emit(map[string]any{"type": "result", "is_error": false, "result": "Hello from claude"})
	}
}

// interactive stands in for an agent run in a terminal: it says it is ready
// and echoes each line typed, until "exit" or the end of input.
func interactive(tool string) int {
	fmt.Printf("fake %s ready\n", tool)
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		if lines.Text() == "exit" {
			return 0
		}
		fmt.Printf("echo: %s\n", lines.Text())
	}
	return 0
}
