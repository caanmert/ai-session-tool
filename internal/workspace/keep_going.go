package workspace

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Keep going until the check passes. In a project that turned it on, ais runs
// the project's check after a turn that changed files. When it fails, the
// agent gets the end of its output as the next message, up to the number of
// tries the user set, counted from the user's last message. The conversation
// stays busy meanwhile, so Stop ends it at any point, and every step is noted
// in it. Spending limits and a part's own limits hold the extra turns.
//
// A project outside Git is never checked, as ais can't tell there whether a
// turn changed anything.

// checkTimeout bounds one check; tests shorten it.
var checkTimeout = 15 * time.Minute

const (
	checkTailLines = 120
	checkTailBytes = 8000
)

// outputTail is the end of a command's output, and whether any was left out.
func outputTail(output string) (string, bool) {
	output = strings.TrimRight(output, "\n")
	lines := strings.Split(output, "\n")
	if len(lines) > checkTailLines {
		lines = lines[len(lines)-checkTailLines:]
	}
	text := strings.Join(lines, "\n")
	if len(text) > checkTailBytes {
		text = text[len(text)-checkTailBytes:]
		for !utf8.ValidString(text) && len(text) > 0 {
			text = text[1:]
		}
	}
	return text, text != output
}

// checkFailure is the message that gives a failed check back to the agent.
func checkFailure(run ProjectRunState) string {
	message := fmt.Sprintf("ais ran this project's check, %s, after your changes, and it failed with exit code %d. Find the cause and fix it, without weakening the check.", codeSpan(run.Command), run.ExitCode)
	text, cut := outputTail(run.Output)
	if strings.TrimSpace(text) == "" {
		return message + " It printed nothing."
	}
	what := "Its output"
	if cut || run.Shortened {
		what = "The end of its output"
	}
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fmt.Sprintf("%s %s:\n\n%stext\n%s\n%s", message, what, fence, text, fence)
}

// runCheck runs a command as the conversation's project run, where the Run
// panel shows it, and waits for it to end.
func (m *chatManager) runCheck(ctx context.Context, chatID, command string) (ProjectRunState, error) {
	if _, err := m.startProjectRun(chatID, command); err != nil {
		return ProjectRunState{}, err
	}
	m.mu.Lock()
	run := m.projectRuns[chatID]
	m.mu.Unlock()
	timer := time.NewTimer(checkTimeout)
	defer timer.Stop()
	select {
	case <-run.done:
		return run.snapshot(), nil
	case <-ctx.Done():
		_ = m.stopProjectRun(chatID)
		return ProjectRunState{}, ctx.Err()
	case <-timer.C:
		_ = m.stopProjectRun(chatID)
		return ProjectRunState{}, fmt.Errorf("it was still running after %s, so ais stopped it", checkTimeout)
	}
}

// changedSince says whether a project's files differ from a checkpoint.
func changedSince(ctx context.Context, project, commit string) (bool, error) {
	root, err := repoRoot(ctx, project)
	if err != nil {
		return false, err
	}
	changes, err := restoreChanges(ctx, root, commit)
	return len(changes) > 0, err
}

// keepGoing checks the work after a turn and returns the message for the next
// one, or "" when the conversation goes back to the user. before is the
// checkpoint from before the turn, and tries how often the check already went
// back since the user's message.
func (m *chatManager) keepGoing(ctx context.Context, c *chatSession, before string, tries int) string {
	rules := m.autonomyFor(ctx, c)
	c.mu.Lock()
	id, tool, project, mode := c.state.ID, c.state.Tool, c.state.Project, c.state.Mode
	c.mu.Unlock()
	if rules.Tries == 0 || rules.Check == "" || mode == modePlan || before == "" {
		return ""
	}
	note := ChatMessage{ID: fmt.Sprintf("check/%d", time.Now().UnixNano()), Role: "system", Kind: "text"}
	say := func(format string, args ...any) {
		note.Text = fmt.Sprintf(format, args...)
		c.message(note, false)
	}
	changed, err := changedSince(ctx, project, before)
	if err != nil || !changed {
		if tries > 0 && err == nil {
			say("The agent changed nothing this time, so ais didn't run the check again.")
		}
		return ""
	}
	command := codeSpan(rules.Check)
	say("Running the check %s…", command)
	run, err := m.runCheck(ctx, id, rules.Check)
	switch {
	case errors.Is(err, context.Canceled):
		say("The check %s was stopped.", command)
		return ""
	case err != nil:
		say("The check %s didn't finish: %v.", command, err)
		return ""
	case run.Stopped:
		say("The check %s was stopped, so ais sent nothing to the agent.", command)
		return ""
	case run.ExitCode == 0:
		say("The check passed: %s.", command)
		return ""
	case run.ExitCode < 0 || run.ExitCode == 126 || run.ExitCode == 127:
		// The command itself doesn't work; the agent's changes aren't why.
		text, _ := outputTail(run.Output)
		say("The check %s could not run (exit %d), so ais sent nothing to the agent. %s", command, run.ExitCode, shorten(text, 300))
		return ""
	case tries >= rules.Tries:
		say("The check %s still fails after %s. It's back to you; the Run panel has the output.", command, triesText(rules.Tries))
		return ""
	}
	if err := m.spendingHold(ctx, tool); err != nil {
		say("The check %s failed (exit %d). ais didn't send it back: %v.", command, run.ExitCode, err)
		return ""
	}
	if err := m.countTurn(c); err != nil {
		say("The check %s failed (exit %d). ais didn't send it back: %v.", command, run.ExitCode, err)
		return ""
	}
	say("The check %s failed (exit %d). ais sent its output back to the agent, try %d of %d.", command, run.ExitCode, tries+1, rules.Tries)
	return checkFailure(run)
}

func triesText(n int) string {
	if n == 1 {
		return "1 try"
	}
	return fmt.Sprintf("%d tries", n)
}

// countTurn counts one more turn against a part's limits, or says why it has
// none left.
func (m *chatManager) countTurn(c *chatSession) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := m.limitReached(c.state.Limits); err != nil {
		return err
	}
	if c.state.Limits != nil {
		c.state.Limits.Sent++
		c.change()
	}
	return nil
}
