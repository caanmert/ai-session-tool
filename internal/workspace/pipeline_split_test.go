package workspace

import (
	"strings"
	"testing"
)

func TestSplitTask(t *testing.T) {
	m := fakeChats(t, "pipeline")
	plan, err := m.startPlan(t.TempDir(), "Add retries\nand log them", "codex", true)
	if err != nil {
		t.Fatal(err)
	}
	link := plan.Pipeline
	if plan.Mode != modePlan || plan.Title != "Split: Add retries and log them" || link == nil || !link.Split {
		t.Fatalf("split plan: %+v %+v", plan, link)
	}
	done := waitChat(t, m, plan.ID, func(s ChatState) bool { return s.Status == "idle" && len(s.Messages) >= 2 })
	if !strings.Contains(done.Messages[0].Text, "### Part 1: <short title>") || !strings.Contains(done.Messages[0].Text, "Add retries\nand log them") {
		t.Fatalf("the planner is asked for parts: %q", done.Messages[0].Text)
	}
	view, err := m.pipeline(link.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The fake reply has no part headings, so it is one part.
	if view.Step != "planned" || !view.Split || len(view.Parts) != 1 || view.Parts[0].Title != "Part 1" || view.Run != "" {
		t.Fatalf("planned split: %+v", view)
	}
	if _, err := m.buildPipeline(link.ID, "a plan"); err == nil || !strings.Contains(err.Error(), "split into parts") {
		t.Fatalf("a split task is not built as one: %v", err)
	}
	if err := m.setPipelineRun(link.ID, " "); err == nil {
		t.Fatal("a run needs a name")
	}
	if err := m.setPipelineRun(link.ID, "retries"); err != nil {
		t.Fatal(err)
	}
	if err := m.setPipelineRun(link.ID, "again"); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("the run is recorded once: %v", err)
	}
	if view, _ := m.pipeline(link.ID); view.Run != "retries" {
		t.Fatalf("run: %+v", view)
	}
	// An ordinary guided task has no run to record.
	guided, err := m.startPipeline(t.TempDir(), "Add retries", "codex")
	if err != nil {
		t.Fatal(err)
	}
	waitChat(t, m, guided.ID, func(s ChatState) bool { return s.Status == "idle" })
	if err := m.setPipelineRun(guided.Pipeline.ID, "retries"); err == nil {
		t.Fatal("a guided task is not split")
	}
}

func TestSplitParts(t *testing.T) {
	plan := `Here is how I would split it.

### Part 1: Retry helper
Add src/retry.ts with bounded retries.
Test it.

## Part 2 - **Use it in checkout**
Call the helper from src/checkout.ts.

#### Part 3) Docs
`
	parts := splitParts(plan, "Make checkout retries safe")
	if len(parts) != 3 {
		t.Fatalf("parts: %+v", parts)
	}
	for i, want := range []string{"Retry helper", "Use it in checkout", "Docs"} {
		if parts[i].Title != want {
			t.Errorf("part %d title %q, want %q", i+1, parts[i].Title, want)
		}
	}
	first := parts[0].Prompt
	for _, want := range []string{"Retry helper\n\nAdd src/retry.ts with bounded retries.\nTest it.", "This is part 1 of 3", "The whole task, for context:\nMake checkout retries safe"} {
		if !strings.Contains(first, want) {
			t.Errorf("first prompt lacks %q:\n%s", want, first)
		}
	}
	// A heading with nothing under it still makes a part.
	if !strings.HasPrefix(parts[2].Prompt, "Docs\n\nDocs\n\n") {
		t.Errorf("empty part: %q", parts[2].Prompt)
	}
	// No headings: the whole plan is one part.
	if one := splitParts("Just do it all.", "Task"); len(one) != 1 || one[0].Title != "Part 1" || !strings.Contains(one[0].Prompt, "Just do it all.") {
		t.Fatalf("one part: %+v", one)
	}
	// At most eight parts.
	many := strings.Repeat("### Part 1: x\ny\n", 12)
	if got := len(splitParts(many, "Task")); got != maxParts {
		t.Fatalf("parts kept: %d", got)
	}
}
