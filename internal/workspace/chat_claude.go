package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (m *chatManager) runClaude(ctx context.Context, c *chatSession, state ChatState, text string, images []savedImage) (string, error) {
	args := append([]string{}, claudeBaseArgs...)
	mode := state.Mode
	if state.Review != nil {
		mode = modeDefault
	}
	args = append(args, "--permission-mode", claudeMode(mode))
	c.mu.Lock()
	unattended := c.unattended
	c.mu.Unlock()
	if unattended {
		// The user's own allow rules must not let a job publish its work.
		args = append(args, "--disallowedTools", claudeKeptForUser)
	}
	if state.Settings.Configured {
		project := state.Project
		if state.Review != nil {
			project = ""
		}
		if state.Settings.Model != "" || state.Settings.Effort != "" {
			catalog, err := m.models(ctx, "claude", project, false)
			if err != nil {
				return "", err
			}
			if err = catalog.validate(state.Settings); err != nil {
				return "", err
			}
		}
		model := state.Settings.Model
		if model == "" {
			model = "default"
		}
		args = append(args, "--model", model)
		if state.Settings.Effort != "" {
			args = append(args, "--effort", state.Settings.Effort)
		}
	}
	sessionID := state.SessionID
	// Initialization allocates an ID before Claude has created a resumable
	// transcript. Do not keep that provisional ID if the first run is stopped
	// (or fails) before any model activity is observed.
	sessionStarted := false
	markSessionStarted := func() {
		if !sessionStarted {
			sessionStarted = true
			m.saveOrWarn(c)
		}
	}
	defer func() {
		if state.SessionID == "" && !sessionStarted {
			c.mu.Lock()
			if c.state.SessionID == sessionID {
				c.state.SessionID = ""
				c.change()
			}
			c.mu.Unlock()
		}
	}()
	if sessionID != "" {
		args = append(args, "--resume", sessionID)
	} else {
		sessionID = uuid.NewString()
		args = append(args, "--session-id", sessionID)
	}
	if state.Review != nil {
		schema, _ := json.Marshal(reviewSchema())
		args = append(args, "--tools", "", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--disable-slash-commands", "--json-schema", string(schema))
	}
	cmd := m.command("claude", args...)
	cmd.Dir = state.Project
	cmd.Env = append(os.Environ(), "CLAUDE_CODE_SDK_READS_SESSION_STATE=1")
	p, err := startJSONProcess(ctx, cmd)
	if err != nil {
		return "", err
	}
	defer p.close()
	if err = p.send(map[string]any{"type": "control_request", "request_id": "ais-initialize", "request": map[string]any{"subtype": "initialize"}}); err != nil {
		return "", err
	}
	timer := time.NewTimer(60 * time.Second)
	defer timer.Stop()
	messageID := ""
	final := ""
	// The model of the latest main response, for its context window.
	contextModel := ""
	visibleText := false
	resultReceived := false
	sessionState := ""
	started := false
	begin := func() error {
		started = true
		// Plain text stays a string; images are sent inline as content blocks.
		var content any = text
		if len(images) > 0 {
			blocks := []any{map[string]any{"type": "text", "text": text}}
			for _, image := range images {
				blocks = append(blocks, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": image.MediaType, "data": image.Data}})
			}
			content = blocks
		}
		if err := p.send(map[string]any{"type": "user", "session_id": sessionID, "parent_tool_use_id": nil, "message": map[string]any{"role": "user", "content": content}}); err != nil {
			return err
		}
		timer.Stop()
		return nil
	}
	tools := map[string]string{}
	// Claude Code sends each finished block of a message as its own assistant
	// event, so a block's index in the stream is the number of blocks of its
	// message sent before it, not its place in that event's content.
	blocks := map[string]int{}
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-timer.C:
			return "", errors.New("Claude initialization timed out; check its installation and sign-in")
		case packet, ok := <-p.packets:
			if !ok {
				if mode == modeAuto && !started && autoRejected(p.stderr.String()) {
					return "", errNoAuto
				}
				return "", p.failure()
			}
			if packet.Err != nil {
				return "", packet.Err
			}
			v := packet.Value
			switch str(v["type"]) {
			case "control_response":
				response := object(v["response"])
				failed := str(response["subtype"]) == "error"
				switch str(response["request_id"]) {
				case "ais-initialize":
					if failed {
						return "", fmt.Errorf("Claude initialization: %s", str(response["error"]))
					}
					if started {
						continue
					}
					c.sessionID(sessionID)
					// Where Auto is unavailable, Claude Code starts in its
					// asking mode without saying so. Ask for Auto again: the
					// answer has the reason, before anything is sent.
					if mode == modeAuto {
						err = askMode(p, mode)
					} else {
						err = begin()
					}
				case modeRequest:
					if failed {
						c.autoUnavailable(str(response["error"]))
					}
					if !started {
						err = begin()
					}
				}
				if err != nil {
					return "", err
				}
			case "control_request":
				go m.claudeRequest(ctx, c, p, v, state.Review != nil)
			case "control_cancel_request":
				c.dismissApproval(str(v["request_id"]))
			case "system":
				if str(v["subtype"]) == "init" {
					c.reportModel(str(v["model"]))
				}
				if str(v["subtype"]) == "compact_boundary" {
					markSessionStarted()
					c.compacted(str(v["uuid"]), int64Of(object(v["compact_metadata"])["pre_tokens"]))
				}
				if id := str(v["session_id"]); id != "" {
					c.sessionID(id)
				}
				if str(v["subtype"]) == "session_state_changed" {
					sessionState = str(v["state"])
					if sessionState == "idle" && resultReceived {
						return final, nil
					}
				}
			case "stream_event":
				event := object(v["event"])
				switch str(event["type"]) {
				case "message_start":
					markSessionStarted()
					if str(v["parent_tool_use_id"]) == "" {
						c.reportModel(str(object(event["message"])["model"]))
					}
					messageID = str(object(event["message"])["id"])
					resultReceived = false
				case "content_block_start":
					block := object(event["content_block"])
					id := messageID + "/" + strconv.Itoa(number(event["index"]))
					if str(block["type"]) == "tool_use" {
						tools[str(block["id"])] = id
						c.message(ChatMessage{ID: id, Role: "assistant", Kind: "tool", Name: str(block["name"]), Status: "running"}, false)
					}
				case "content_block_delta":
					id := messageID + "/" + strconv.Itoa(number(event["index"]))
					delta := object(event["delta"])
					switch str(delta["type"]) {
					case "text_delta":
						visibleText = true
						c.message(ChatMessage{ID: id, Role: "assistant", Kind: "text", Text: str(delta["text"])}, true)
					case "input_json_delta":
						c.message(ChatMessage{ID: id, Role: "assistant", Kind: "tool", Text: str(delta["partial_json"]), Status: "running"}, true)
					}
				}
			case "assistant":
				markSessionStarted()
				message := object(v["message"])
				if str(v["parent_tool_use_id"]) == "" {
					c.reportModel(str(message["model"]))
					contextModel = str(message["model"])
					c.reportContext(claudeContextUsed(object(message["usage"])), 0)
				}
				id := str(message["id"])
				if id == "" {
					id = uuid.NewString()
				}
				// Nested-agent output has its own message IDs; it cannot replace main text.
				content := array(message["content"])
				first := blocks[id]
				blocks[id] += len(content)
				for i, raw := range content {
					block := object(raw)
					key := id + "/" + strconv.Itoa(first+i)
					switch str(block["type"]) {
					case "text":
						visibleText = true
						body := str(block["text"])
						c.message(ChatMessage{ID: key, Role: "assistant", Kind: "text", Text: body, Model: str(message["model"])}, false)
						if str(v["parent_tool_use_id"]) == "" {
							final = body
						}
					case "tool_use":
						if streamed, ok := tools[str(block["id"])]; ok {
							key = streamed
						}
						tools[str(block["id"])] = key
						c.message(ChatMessage{ID: key, Role: "assistant", Kind: "tool", Name: str(block["name"]), Text: pretty(block["input"]), Status: "running"}, false)
					}
				}
			case "user":
				for _, raw := range array(object(v["message"])["content"]) {
					block := object(raw)
					if str(block["type"]) == "tool_result" {
						id := tools[str(block["tool_use_id"])]
						if id == "" {
							id = "tool/" + str(block["tool_use_id"])
						}
						status := "completed"
						if boolean(block["is_error"]) {
							status = "failed"
						}
						c.message(ChatMessage{ID: id, Role: "assistant", Kind: "tool", Text: "\n\n" + textOnly(block["content"]), Status: status}, true)
					}
				}
			case "result":
				c.reportClaudeResult(v)
				if boolean(v["is_error"]) {
					return "", fmt.Errorf("Claude: %s %s", str(v["result"]), pretty(v["errors"]))
				}
				markSessionStarted()
				c.reportContext(0, claudeContextWindow(object(v["modelUsage"]), contextModel))
				if raw := v["structured_output"]; len(raw) > 0 && string(raw) != "null" {
					final = string(raw)
				} else if body := str(v["result"]); body != "" {
					final = body
				}
				if !visibleText && final != "" {
					c.message(ChatMessage{ID: uuid.NewString(), Role: "assistant", Kind: "text", Text: final}, false)
					visibleText = true
				}
				resultReceived = true
				if sessionState == "" || sessionState == "idle" {
					return final, nil
				}
			}
		}
	}
}
func (m *chatManager) claudeRequest(ctx context.Context, c *chatSession, p *jsonProcess, v jsonObject, review bool) {
	id := str(v["request_id"])
	request := object(v["request"])
	respond := func(data any) {
		if err := p.send(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": id, "response": data}}); err != nil {
			p.close()
		}
	}
	if str(request["subtype"]) != "can_use_tool" {
		_ = p.send(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": id, "error": "Unsupported control request"}})
		return
	}
	if review {
		respond(map[string]any{"behavior": "deny", "message": "This action is not available in this ais session."})
		return
	}
	if observeApproval != nil {
		observeApproval("claude", request)
	}
	name := str(request["tool_name"])
	input := object(request["input"])
	view := ChatApproval{ID: id, Title: "Allow " + name + "?", Detail: pretty(request["input"]), Questions: []ChatQuestion{}}
	suggestions := request["permission_suggestions"]
	if option, ok := claudeSuggestionOption(suggestions); ok {
		view.Options = []ApprovalOption{option}
	}
	// In a guided task's plan, the plan is kept for the other agent to build
	// and the planner stays in plan mode: leaving it is refused.
	if name == "ExitPlanMode" && !review && c.keepPlan(str(input["plan"])) {
		respond(map[string]any{"behavior": "deny", "message": "The plan is saved. I will review it, and another agent will build it, so stop here without changing anything."})
		return
	}
	if name == "ExitPlanMode" {
		view.Title = "Approve this plan?"
		view.Plan = str(input["plan"])
		view.AfterPlan = c.afterPlan()
		view.Options = nil
	}
	if len(view.Detail) > 50000 {
		respond(map[string]any{"behavior": "deny", "message": "Approval details exceed the display limit; no permission granted."})
		return
	}
	if name == "AskUserQuestion" {
		view.Title = "Claude needs your input"
		for i, raw := range array(input["questions"]) {
			q := object(raw)
			opts := []string{}
			for _, option := range array(q["options"]) {
				o := object(option)
				opts = append(opts, str(o["label"]))
			}
			view.Questions = append(view.Questions, ChatQuestion{ID: strconv.Itoa(i), Text: str(q["question"]), Options: opts})
		}
	}
	if m.approvedInAdvance(ctx, c, id, claudeCommand(name, input)) {
		respond(map[string]any{"behavior": "allow", "updatedInput": input})
		return
	}
	reply, err := c.ask(ctx, view)
	if err != nil {
		return
	}
	if reply.Unattended {
		respond(map[string]any{"behavior": "deny", "message": "Nobody is there to approve or answer this. Work without it, or say at the end what you could not do."})
		return
	}
	if !reply.Allow {
		respond(map[string]any{"behavior": "deny", "message": "The user declined this action."})
		return
	}
	if len(view.Questions) > 0 {
		answers := map[string]string{}
		for _, q := range view.Questions {
			answers[q.Text] = reply.Answers[q.ID]
		}
		input["answers"] = mustJSON(answers)
	}
	result := map[string]any{"behavior": "allow", "updatedInput": input}
	if reply.Option == claudeRuleOption {
		// Hand the agent back its own suggestion; it writes its own settings.
		result["updatedPermissions"] = suggestions
	}
	respond(result)
	if name == "ExitPlanMode" {
		// The agent leaves plan mode for its asking mode once its plan is
		// approved. Return the conversation, and the rest of this response,
		// to the mode it had before Plan.
		if next := c.leavePlan(); next != modeDefault {
			if err := askMode(p, next); err != nil {
				p.close()
			}
		}
	}
}

// claudeKeptForUser are the commands no unattended job may run.
const claudeKeptForUser = "Bash(git commit:*),Bash(git push:*),Bash(git merge:*),Bash(git rebase:*),Bash(git tag:*),Bash(gh:*)"

// observeApproval lets tests see raw approval requests. Nil outside tests.
var observeApproval func(provider string, request jsonObject)

const claudeRuleOption = "claude-rules"

// claudeSuggestionOption turns the permission updates Claude Code suggests
// for a request into one option. It is offered only when every suggestion
// adds allow rules, so accepting it can never switch modes, add folders or
// deny anything. The label says where Claude Code will keep the rule.
func claudeSuggestionOption(raw json.RawMessage) (ApprovalOption, bool) {
	suggestions := array(raw)
	if len(suggestions) == 0 {
		return ApprovalOption{}, false
	}
	rules := []string{}
	destination := ""
	for _, item := range suggestions {
		suggestion := object(item)
		if str(suggestion["type"]) != "addRules" || str(suggestion["behavior"]) != "allow" {
			return ApprovalOption{}, false
		}
		where := str(suggestion["destination"])
		if destination != "" && where != destination {
			return ApprovalOption{}, false
		}
		destination = where
		for _, entry := range array(suggestion["rules"]) {
			rule := object(entry)
			text := str(rule["toolName"])
			if content := str(rule["ruleContent"]); content != "" {
				text += "(" + content + ")"
			}
			if text == "" {
				return ApprovalOption{}, false
			}
			rules = append(rules, text)
		}
	}
	if len(rules) == 0 {
		return ApprovalOption{}, false
	}
	label, ok := map[string]string{
		"session":         "Allow for this conversation",
		"localSettings":   "Always allow in this project",
		"projectSettings": "Always allow in this project (shared settings)",
		"userSettings":    "Always allow in every project",
	}[destination]
	if !ok {
		return ApprovalOption{}, false
	}
	return ApprovalOption{ID: claudeRuleOption, Label: label, Detail: "Claude Code will allow: " + strings.Join(rules, ", ")}, true
}
