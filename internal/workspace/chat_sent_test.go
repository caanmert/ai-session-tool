package workspace

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestSentTurn(t *testing.T) {
	// A Claude turn in Plan mode with a chosen model, continuing its session.
	state := ChatState{Tool: "claude", Project: "/work/shop", SessionID: "native", Mode: modePlan, Settings: ModelSettings{Configured: true, Model: "opus", Effort: "high"}}
	sent := sentTurn(state, "Plan the retries", "Plan the retries", nil)
	if sent.Tool != "claude" || sent.Folder != "/work/shop" || !sent.Resumed || !sent.Configured || sent.Model != "opus" || sent.Effort != "high" || sent.Bytes != 16 || sent.Text != "" || sent.Review {
		t.Fatalf("claude turn: %+v", sent)
	}
	if !strings.HasPrefix(sent.Permissions, "Plan: Reads and proposes a plan.") || sent.WebSearch != "" {
		t.Fatalf("permissions: %+v", sent)
	}
	// A new Codex conversation on its own settings, with live web search and
	// an image.
	png := []byte("\x89PNG\r\n\x1a\nimage")
	codex := ChatState{Tool: "codex", Project: "/copies/a/shop", WebSearch: "live"}
	sent = sentTurn(codex, "Look", "Look", []savedImage{{Name: "shot.png", MediaType: "image/png", Data: base64.StdEncoding.EncodeToString(png)}})
	if sent.Resumed || sent.Configured || sent.Model != "" || sent.WebSearch != "live" || !strings.HasPrefix(sent.Permissions, "Default: ") {
		t.Fatalf("codex turn: %+v", sent)
	}
	if len(sent.Images) != 1 || sent.Images[0] != (SentImage{Name: "shot.png", MediaType: "image/png", Bytes: len(png)}) {
		t.Fatalf("image: %+v", sent.Images)
	}
	for _, n := range []int{1, 2, 3, 4} {
		data := strings.Repeat("x", n)
		got := sentTurn(codex, "a", "a", []savedImage{{Data: base64.StdEncoding.EncodeToString([]byte(data))}}).Images[0].Bytes
		if got != n {
			t.Errorf("%d bytes counted as %d", n, got)
		}
	}
	// A review shows a short line but sends instructions and the diff; the
	// record keeps the instructions and says the diff followed.
	review := ChatState{Tool: "codex", Project: "/work/shop", Review: &ReviewState{}, WebSearch: "live"}
	prompt := "Review only the diff below." + diffMarker + "diff --git a/x b/x"
	sent = sentTurn(review, prompt, "Review this working-tree snapshot with codex.", nil)
	if !sent.Review || sent.Folder != "" || sent.Text != "Review only the diff below." || !sent.WithDiff || sent.Bytes != len(prompt) || sent.WebSearch != "" || !strings.HasPrefix(sent.Permissions, "Review only") {
		t.Fatalf("review turn: %+v", sent)
	}
}

func TestSentTurnIsRecorded(t *testing.T) {
	m := fakeChats(t, "normal")
	state := createChat(t, m, t.TempDir(), "codex", "")
	if err := m.send(state.ID, "Help me"); err != nil {
		t.Fatal(err)
	}
	done := waitChat(t, m, state.ID, func(s ChatState) bool { return !busyChat(s.Status) })
	sent := done.Messages[0].Sent
	if sent == nil || sent.Tool != "codex" || sent.Folder != done.Project || sent.Bytes != len("Help me") || sent.Resumed {
		t.Fatalf("recorded: %+v", sent)
	}
	if done.Messages[1].Sent != nil {
		t.Fatal("only messages sent to the agent have a record")
	}
	// The record is saved with the conversation.
	c, _ := m.get(state.ID)
	<-c.done
	reloaded := newChats(m.dataDir)
	defer reloaded.close()
	if err := reloaded.load(); err != nil {
		t.Fatal(err)
	}
	saved, err := reloaded.read(state.ID)
	if err != nil || saved.State.Messages[0].Sent == nil || saved.State.Messages[0].Sent.Bytes != 7 {
		t.Fatalf("saved: %+v %v", saved.State, err)
	}
}
