package workspace

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// A split task is a guided task whose planner divides the work into parts
// that run in parallel, each in its own work copy, instead of planning one
// build. ais reads the parts from the plan; the user edits them and starts
// them as a parallel run, within limits (see run_limits.go). Nothing starts
// on its own.

// PlanPart is one part of a split task, ready to give to an agent.
type PlanPart struct {
	Title string `json:"title"`
	// Prompt is the part's message: its instructions, its place among the
	// parts, and the whole task for context.
	Prompt string `json:"prompt"`
}

const maxParts = 8

// splitPrompt is the planner's first message in a split task.
func splitPrompt(task string) string {
	return fmt.Sprintf(`Split this task into parts that different agents can do at the same time, each in its own copy of the project. Don't change any files.

Task:
%s

Read what you need in the project. Then reply with 2 to 6 independent parts in exactly this form, and nothing between them:

### Part 1: <short title>
<what to do: the files to change, what to change in each, and how to check it>

### Part 2: <short title>
<…>

Parts must not change the same files. If the task can't be split well, reply with a single part.`, task)
}

var partHeading = regexp.MustCompile(`(?m)^#{1,4}[ \t]*Part[ \t]+\d+[ \t]*[:.)\-–—]?[ \t]*(.*)$`)

// splitParts reads the parts from a split task's plan. Text before the first
// part is ignored; a plan without part headings is one part.
func splitParts(plan, task string) []PlanPart {
	plan = strings.TrimSpace(plan)
	type found struct{ title, body string }
	parts := []found{}
	heads := partHeading.FindAllStringSubmatchIndex(plan, -1)
	for i, head := range heads {
		end := len(plan)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		title := strings.TrimSpace(strings.Trim(plan[head[2]:head[3]], "*_` "))
		body := strings.TrimSpace(plan[head[1]:end])
		if body == "" && title == "" {
			continue
		}
		parts = append(parts, found{title, body})
	}
	if len(parts) == 0 {
		parts = []found{{"", plan}}
	}
	if len(parts) > maxParts {
		parts = parts[:maxParts]
	}
	result := make([]PlanPart, 0, len(parts))
	for i, part := range parts {
		title := part.title
		if title == "" {
			title = fmt.Sprintf("Part %d", i+1)
		}
		body := part.body
		if body == "" {
			body = title
		}
		result = append(result, PlanPart{
			Title: title,
			Prompt: fmt.Sprintf("%s\n\n%s\n\nThis is part %d of %d of a larger task. The other parts are done at the same time by other agents, each in its own copy of the project, so change only what this part needs. Finish by running the project's checks.\n\nThe whole task, for context:\n%s",
				title, body, i+1, len(parts), task),
		})
	}
	return result
}

// setPipelineRun records the parallel run a split task's parts started as.
func (m *chatManager) setPipelineRun(id, run string) error {
	name, err := runName(run)
	if err != nil {
		return err
	}
	plan, _, _ := m.pipelineChats(id)
	if plan == nil {
		return errors.New("that task's plan conversation is gone")
	}
	plan.mu.Lock()
	link := plan.state.Pipeline
	switch {
	case link == nil || !link.Split:
		plan.mu.Unlock()
		return errors.New("this task is not split into parts")
	case link.Run != "":
		plan.mu.Unlock()
		return fmt.Errorf("the parts already run as %q", link.Run)
	}
	link.Run = name
	plan.change()
	plan.mu.Unlock()
	return m.save(plan)
}

// StartSplitTask starts a split task: the planner divides the task into
// parallel parts in Plan mode and changes nothing.
func (a *Workspace) StartSplitTask(project, task, planner string) (ChatState, error) {
	if err := a.chatReady(); err != nil {
		return ChatState{}, err
	}
	if err := a.checkAgent(planner, project); err != nil {
		return ChatState{}, err
	}
	return a.chats.startPlan(project, task, planner, true)
}

// SetPipelineRun records the run a split task's parts were started as.
func (a *Workspace) SetPipelineRun(id, run string) error {
	if err := a.chatReady(); err != nil {
		return err
	}
	return a.chats.setPipelineRun(id, run)
}
