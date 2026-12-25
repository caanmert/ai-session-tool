package workspace

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// A conversation's permission mode decides how much the agent may do without
// asking. ais only selects among modes the agent itself provides; it never
// grants more than the agent's own mode does.
const (
	modeDefault  = ""            // the agent asks, as it does in its own CLI
	modePlan     = "plan"        // look and plan only; nothing is changed
	modeAutoEdit = "acceptEdits" // file edits in the project are not asked about
	modeAuto     = "auto"        // the agent's own automatic check reviews actions instead of the user
)

// ModeOption describes one permission mode for the mode picker.
type ModeOption struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// chatModes lists the modes a tool supports, in the order they are offered.
// Codex already edits inside the project without asking in its default
// sandbox, so it has no separate auto-edit mode.
func chatModes(tool string) []ModeOption {
	plan := ModeOption{ID: modePlan, Label: "Plan", Detail: "Reads and proposes a plan. Changes nothing."}
	if tool == "claude" {
		return []ModeOption{
			plan,
			{ID: modeDefault, Label: "Ask", Detail: "Asks before editing files or running commands."},
			{ID: modeAutoEdit, Label: "Auto-edit", Detail: "Edits files in the project without asking. Still asks before commands."},
			{ID: modeAuto, Label: "Auto", Detail: "Edits files and runs commands without asking you about most of them. Claude Code's automatic check reviews them instead and blocks what it finds risky."},
		}
	}
	return []ModeOption{
		plan,
		{ID: modeDefault, Label: "Default", Detail: "Edits files in the project. Asks before commands that need more access."},
	}
}

func validMode(tool, mode string) bool {
	for _, option := range chatModes(tool) {
		if option.ID == mode {
			return true
		}
	}
	return false
}

// modeText names a mode and says what it does.
func modeText(tool, mode string) string {
	for _, option := range chatModes(tool) {
		if option.ID == mode {
			return option.Label + ": " + option.Detail
		}
	}
	return ""
}

// claudeMode is the --permission-mode value for a conversation mode.
func claudeMode(mode string) string {
	if mode == modePlan || mode == modeAutoEdit || mode == modeAuto {
		return mode
	}
	return "default"
}

// modeRequest is the ID of the request that asks a running Claude Code to
// change its mode. Its answer says whether, and why, the mode is unavailable.
const modeRequest = "ais-mode"

// askMode asks a running Claude Code to switch to a mode.
func askMode(p *jsonProcess, mode string) error {
	return p.send(map[string]any{"type": "control_request", "request_id": modeRequest, "request": map[string]any{"subtype": "set_permission_mode", "mode": claudeMode(mode)}})
}

var errNoAuto = errors.New("the Claude Code installed here has no Auto mode; update it on this machine, or use Ask or Auto-edit")

// autoRejected reports whether Claude Code refused to start in Auto, as
// versions from before that mode do. Those versions claim success when a
// running session is asked to switch to it, so only starting with it tells.
func autoRejected(output string) bool {
	return strings.Contains(output, "--permission-mode") && strings.Contains(output, "invalid")
}

// checkAuto finds out, without contacting a model, whether the installed
// Claude Code knows Auto.
func (m *chatManager) checkAuto() error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := m.run(ctx, "claude", "--permission-mode", claudeMode(modeAuto), "--version")
	switch {
	case err == nil:
		return nil
	case autoRejected(out):
		return errNoAuto
	}
	return fmt.Errorf("could not check that Claude Code has Auto mode: %s", shorten(strings.TrimSpace(out+" "+err.Error()), 300))
}

// autoUnavailable records that Claude Code turned Auto down, for example for
// the chosen model. It asks about everything instead, so the conversation
// says Ask, and why.
func (c *chatSession) autoUnavailable(reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Mode != modeAuto {
		return
	}
	reason = strings.TrimSpace(strings.TrimPrefix(reason, "Cannot set permission mode to auto:"))
	if reason == "" {
		reason = "it gave no reason"
	}
	c.state.Mode = modeDefault
	c.state.ModeNotice = "Claude Code turned Auto down (" + shorten(reason, 200) + "), so this conversation is in Ask."
	// The message being answered was recorded as sent in Auto. Readers may
	// hold the old record, so replace it.
	for i := len(c.state.Messages) - 1; i >= 0; i-- {
		message := &c.state.Messages[i]
		if message.Role != "user" || message.Sent == nil {
			continue
		}
		if auto := modeText(c.state.Tool, modeAuto); message.Sent.Permissions == auto {
			sent := *message.Sent
			sent.Permissions = modeText(c.state.Tool, modeDefault)
			message.Sent = &sent
			message.rev = c.state.Version + 1
		}
		break
	}
	c.change()
}

// leavePlan ends plan mode after its plan was approved, and returns the mode
// the conversation goes back to: the one it had before Plan.
func (c *chatSession) leavePlan() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Mode != modePlan {
		return modeDefault
	}
	c.state.Mode, c.state.PlanFrom = c.state.PlanFrom, ""
	c.change()
	return c.state.Mode
}

// afterPlan describes the mode an approved plan returns the conversation to.
func (c *chatSession) afterPlan() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Mode != modePlan {
		return ""
	}
	return modeText(c.state.Tool, c.state.PlanFrom)
}

// codexSandbox is the sandbox a Codex turn runs in for a conversation mode.
func codexSandbox(mode string) string {
	if mode == modePlan {
		return "read-only"
	}
	return "workspace-write"
}

func (m *chatManager) setMode(id, mode string) error {
	c, err := m.get(id)
	if err != nil {
		return err
	}
	if mode == modeAuto {
		c.mu.Lock()
		check := c.state.Review == nil && validMode(c.state.Tool, mode) && !busyChat(c.state.Status)
		c.mu.Unlock()
		if check {
			if err := m.checkAuto(); err != nil {
				return err
			}
		}
	}
	c.mu.Lock()
	if c.state.Review != nil {
		c.mu.Unlock()
		return errors.New("a review only reads; it has no permission mode")
	}
	if !validMode(c.state.Tool, mode) {
		c.mu.Unlock()
		return fmt.Errorf("this agent has no %q mode", mode)
	}
	if busyChat(c.state.Status) {
		c.mu.Unlock()
		return errors.New("finish or stop the response before changing the mode")
	}
	previous, planFrom, notice := c.state.Mode, c.state.PlanFrom, c.state.ModeNotice
	switch {
	case mode != modePlan:
		c.state.PlanFrom = ""
	case previous != modePlan:
		c.state.PlanFrom = previous
	}
	c.state.Mode, c.state.ModeNotice = mode, ""
	c.change()
	c.mu.Unlock()
	if err := m.save(c); err != nil {
		c.mu.Lock()
		c.state.Mode, c.state.PlanFrom, c.state.ModeNotice = previous, planFrom, notice
		c.change()
		c.mu.Unlock()
		return err
	}
	return nil
}

// approveOption answers a request with one of the wider grants the agent
// itself offered for it, such as allowing a command for the rest of the
// session. An option the request did not offer is refused.
func (m *chatManager) approveOption(id, request, option string) error {
	c, err := m.get(id)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.pending[request]
	if p == nil || p.Answered {
		return errors.New("this request is no longer pending")
	}
	offered := false
	for _, choice := range p.View.Options {
		offered = offered || choice.ID == option
	}
	if !offered || strings.TrimSpace(option) == "" {
		return errors.New("the agent did not offer that choice for this request")
	}
	select {
	case p.Reply <- approvalReply{Allow: true, Option: option}:
		p.Answered = true
		return nil
	default:
		return errors.New("request already answered")
	}
}

// ChatModes lists the permission modes the conversation's agent supports.
func (a *Workspace) ChatModes(id string) ([]ModeOption, error) {
	if err := a.chatReady(); err != nil {
		return nil, err
	}
	c, err := a.chats.get(id)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Review != nil {
		return []ModeOption{}, nil
	}
	return chatModes(c.state.Tool), nil
}

// SetChatMode changes a conversation's permission mode from its next message.
func (a *Workspace) SetChatMode(id, mode string) error {
	if err := a.chatReady(); err != nil {
		return err
	}
	return a.chats.setMode(id, mode)
}

// AnswerChatOption allows a request using a wider grant the agent offered.
func (a *Workspace) AnswerChatOption(id, request, option string) error {
	if err := a.chatReady(); err != nil {
		return err
	}
	return a.chats.approveOption(id, request, option)
}
