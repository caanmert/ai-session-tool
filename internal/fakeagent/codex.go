package fakeagent

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
)

// Codex speaks Codex's app-server protocol as the chat tests' fake does: it
// answers initialize and the thread request, then for each turn asks to run a
// command, waits for the answer and replies. Other requests get an empty
// answer.
func Codex(args []string) int {
	if slices.Contains(args, "--version") {
		fmt.Println("codex-cli 0.999.0")
		return 0
	}
	if slices.Contains(args, "--help") || slices.Contains(args, "login") {
		return 0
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
	const thread = "fake-codex-thread"
	turn := 0
	for {
		request := read()
		method, _ := request["method"].(string)
		id, isRequest := request["id"]
		if !isRequest {
			continue // notifications such as initialized
		}
		switch method {
		case "thread/start", "thread/resume":
			emit(map[string]any{"id": id, "result": map[string]any{"model": "fake-model", "thread": map[string]any{"id": thread}}})
		case "turn/start":
			turn++
			turnID := fmt.Sprintf("turn-%d", turn)
			emit(map[string]any{"id": id, "result": map[string]any{"turn": map[string]any{"id": turnID}}})
			emit(map[string]any{"method": "turn/started", "params": map[string]any{"threadId": thread, "turn": map[string]any{"id": turnID}}})
			emit(map[string]any{"id": 900 + turn, "method": "item/commandExecution/requestApproval", "params": map[string]any{"threadId": thread, "turnId": turnID, "command": "echo example", "availableDecisions": []string{"accept", "decline"}}})
			// Wait for the answer; an interrupt ends the turn instead.
			for {
				answer := read()
				if answer["method"] == "turn/interrupt" {
					emit(map[string]any{"id": answer["id"], "result": map[string]any{}})
					emit(map[string]any{"method": "turn/completed", "params": map[string]any{"turn": map[string]any{"id": turnID, "status": "interrupted"}}})
					break
				}
				if _, ok := answer["result"]; !ok {
					if answerID, ok := answer["id"]; ok {
						emit(map[string]any{"id": answerID, "result": map[string]any{}})
					}
					continue
				}
				message := fmt.Sprintf("message-%d", turn)
				emit(map[string]any{"method": "item/completed", "params": map[string]any{"item": map[string]any{"id": message, "type": "agentMessage", "text": "Hello from codex"}}})
				emit(map[string]any{"method": "turn/completed", "params": map[string]any{"turn": map[string]any{"id": turnID, "status": "completed"}}})
				break
			}
		default:
			emit(map[string]any{"id": id, "result": map[string]any{}})
		}
	}
}
