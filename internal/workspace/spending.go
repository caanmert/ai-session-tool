package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Spending limits hold back turns ais would start on its own (scheduled
// tasks, and the waiting parts of a parallel run) when an agent reports that
// a plan limit is used up to the user's stop. They rest on the usage each
// agent reports for its plan; token costs are not used, since Claude Code's
// is an estimate at API prices and Codex reports none. What the user starts
// is never held, and when usage can't be read nothing is held.

// SpendingLimits are the stops, as a percentage of any plan limit; 0 is off.
type SpendingLimits struct {
	Claude int `json:"claude"`
	Codex  int `json:"codex"`
}

var spendingStops = []int{0, 50, 75, 90, 95}

func (s SpendingLimits) stop(tool string) int {
	if tool == "claude" {
		return s.Claude
	}
	if tool == "codex" {
		return s.Codex
	}
	return 0
}

func checkSpending(limits SpendingLimits) error {
	for _, stop := range []int{limits.Claude, limits.Codex} {
		valid := false
		for _, allowed := range spendingStops {
			valid = valid || stop == allowed
		}
		if !valid {
			return errors.New("a stop is off, 50%, 75%, 90% or 95%")
		}
	}
	return nil
}

func readSpending(path string) (SpendingLimits, error) {
	limits := SpendingLimits{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return limits, nil
	}
	if err != nil {
		return limits, err
	}
	if err := json.Unmarshal(data, &limits); err != nil {
		return SpendingLimits{}, fmt.Errorf("the spending limits could not be read: %w", err)
	}
	if checkSpending(limits) != nil {
		return SpendingLimits{}, errors.New("the saved spending limits are not valid; set them again in Settings")
	}
	return limits, nil
}

func writeSpending(path string, limits SpendingLimits) error {
	data, err := json.MarshalIndent(limits, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".spending-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

// spendingHold says why ais should not start a turn of an agent on its own,
// or nil. It reads the agent's usage, which starts no model turn.
func (m *chatManager) spendingHold(ctx context.Context, tool string) error {
	m.mu.Lock()
	stop := m.spending.stop(tool)
	usageFor := m.usageFor
	m.mu.Unlock()
	if stop == 0 {
		return nil
	}
	if usageFor == nil {
		usageFor = func(ctx context.Context, tool string) AgentUsage { return m.agentUsage(ctx, tool, false) }
	}
	ctx, cancel := context.WithTimeout(ctx, usageReadLimit+5*time.Second)
	defer cancel()
	usage := usageFor(ctx, tool)
	if usage.Reason != "" {
		return nil
	}
	if usage.Blocked {
		return fmt.Errorf("%s says its plan limit is reached", toolName(tool))
	}
	for _, limit := range usage.Limits {
		if limit.Percent >= float64(stop) {
			return fmt.Errorf("%s: %s is %d%% used, at or over your stop at %d%%", toolName(tool), limit.Label, int(limit.Percent), stop)
		}
	}
	return nil
}

// SpendingLimits returns the stops for turns ais starts on its own.
func (a *Workspace) SpendingLimits() (SpendingLimits, error) {
	if err := a.chatReady(); err != nil {
		return SpendingLimits{}, err
	}
	if a.spendingError != nil {
		return SpendingLimits{}, a.spendingError
	}
	a.chats.mu.Lock()
	defer a.chats.mu.Unlock()
	return a.chats.spending, nil
}

// SetSpendingLimits saves the stops; they apply from the next start.
func (a *Workspace) SetSpendingLimits(limits SpendingLimits) error {
	if err := checkSpending(limits); err != nil {
		return err
	}
	if err := a.chatReady(); err != nil {
		return err
	}
	if a.spendingPath == "" {
		return errors.New("the app is still starting")
	}
	if err := writeSpending(a.spendingPath, limits); err != nil {
		return err
	}
	a.spendingError = nil
	a.chats.mu.Lock()
	a.chats.spending = limits
	a.chats.mu.Unlock()
	return nil
}
