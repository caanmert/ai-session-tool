package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/caanmert/ai-session-tool/internal/application"
)

type ChatMessage struct {
	ID     string `json:"id"`
	Role   string `json:"role"`
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Name   string `json:"name,omitempty"`
	Status string `json:"status,omitempty"`
	Model  string `json:"model,omitempty"`
	// Images names the images attached to a user message.
	Images []string `json:"images,omitempty"`
	// Turn is set on the message that started a turn once the turn ends.
	Turn *TurnStats `json:"turn,omitempty"`
	// At is when the message first arrived, in RFC 3339. Empty for messages
	// saved before times were kept.
	At string `json:"at,omitempty"`
	// Sent records what ais sent to the agent with a user's message; see
	// chat_sent.go. Empty for messages saved before it was kept.
	Sent *SentTurn `json:"sent,omitempty"`
	// Auto is set on a message ais sent to the agent on its own, such as a
	// failed check; see keep_going.go.
	Auto bool `json:"auto,omitempty"`
	// rev is the conversation version that last changed this message. It lets
	// a reader that is already up to version N receive only newer messages.
	rev int64
}
type ChatQuestion struct {
	ID      string   `json:"id"`
	Text    string   `json:"text"`
	Options []string `json:"options"`
	Secret  bool     `json:"secret,omitempty"`
}

// ApprovalOption is a wider grant the agent itself offered for a request,
// such as allowing a command for the rest of the session or adding a rule to
// its own settings. ais never invents one.
type ApprovalOption struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}
type ChatApproval struct {
	ID        string         `json:"id"`
	Title     string         `json:"title"`
	Detail    string         `json:"detail"`
	Questions []ChatQuestion `json:"questions"`
	// Options are offered next to "Allow once". Empty when the agent offers
	// nothing wider for this request.
	Options []ApprovalOption `json:"options,omitempty"`
	// Plan holds the proposed plan when the agent asks to leave plan mode.
	Plan string `json:"plan,omitempty"`
	// AfterPlan describes the permission mode that approving the plan returns
	// the conversation to.
	AfterPlan string `json:"afterPlan,omitempty"`
}
type ChatState struct {
	Settings         ModelSettings `json:"settings"`
	ReviewerSettings ModelSettings `json:"reviewerSettings"`
	ActiveModel      string        `json:"activeModel"`
	// WebSearch is Codex's web search for this conversation: "" for Codex's
	// own setting, or disabled, cached or live.
	WebSearch string `json:"webSearch,omitempty"`
	// Checkpoints are the working tree before each turn (and before each
	// restore), newest last, so a turn can be undone.
	Checkpoints []Checkpoint `json:"checkpoints,omitempty"`
	// Context is how full the model's context is after the latest response.
	Context *ContextUsage `json:"context,omitempty"`
	// Comparison links the two conversations of a comparison; see chat_compare.go.
	Comparison string `json:"comparison,omitempty"`
	// HandedFrom and HandedTo link a conversation continued with the other
	// agent; see chat_handoff.go.
	HandedFrom string   `json:"handedFrom,omitempty"`
	HandedTo   []string `json:"handedTo,omitempty"`
	// ContinuedFrom and ContinuedIn link a conversation continued with the
	// same agent in a new one, for a fresh context.
	ContinuedFrom string   `json:"continuedFrom,omitempty"`
	ContinuedIn   []string `json:"continuedIn,omitempty"`
	// Pipeline ties the conversation to a guided task; see pipeline.go.
	Pipeline *PipelineLink `json:"pipeline,omitempty"`
	// Schedule names the scheduled task that opened the conversation.
	Schedule string `json:"schedule,omitempty"`
	// Backlog names the backlog job that opened the conversation; see backlog.go.
	Backlog *BacklogLink `json:"backlog,omitempty"`
	// Copy is set when the conversation works in its own copy of the
	// project; see chat_copy.go.
	Copy *WorkCopy `json:"copy,omitempty"`
	// Limits bound a part of a parallel run; see run_limits.go.
	Limits *PartLimits `json:"limits,omitempty"`
	// Mode is the permission mode for the next message; see chat_modes.go.
	Mode string `json:"mode"`
	// PlanFrom is the mode the conversation had before Plan; an approved plan
	// returns it there.
	PlanFrom string `json:"planFrom,omitempty"`
	// ModeNotice says why the conversation is not in the mode the user chose.
	ModeNotice string         `json:"modeNotice,omitempty"`
	ID         string         `json:"id"`
	Tool       string         `json:"tool"`
	Project    string         `json:"project"`
	SessionID  string         `json:"sessionId"`
	SourceKey  string         `json:"sourceKey"`
	Title      string         `json:"title"`
	Status     string         `json:"status"`
	Error      string         `json:"error"`
	Messages   []ChatMessage  `json:"messages"`
	Approvals  []ChatApproval `json:"approvals"`
	Review     *ReviewState   `json:"review,omitempty"`
	UpdatedAt  time.Time      `json:"updatedAt"`
	Shortened  bool           `json:"shortened"`
	// Earlier counts the older messages a read left out; ChatEarlier loads
	// them. Never saved: it describes one read.
	Earlier int   `json:"earlier,omitempty"`
	Version int64 `json:"version"`
	Closed  bool  `json:"closed"`
}

// ChatUpdate answers a read. State is nil when nothing changed. When Partial
// is set, State.Messages holds only the messages changed since the reader's
// version, in conversation order; First and Count describe the full list so
// the reader can drop trimmed messages and detect a missed update.
type ChatUpdate struct {
	Version int64      `json:"version"`
	State   *ChatState `json:"state"`
	Partial bool       `json:"partial,omitempty"`
	First   string     `json:"first,omitempty"`
	Count   int        `json:"count,omitempty"`
}
type approvalReply struct {
	Allow   bool
	Answers map[string]string
	// Option is the ID of the ApprovalOption chosen, or "" for a one-time answer.
	Option string
	// Unattended is set on a refusal because nobody was there.
	Unattended bool
}
type pendingApproval struct {
	View     ChatApproval
	Reply    chan approvalReply
	Cancel   context.CancelFunc
	Answered bool
}
type chatSession struct {
	mu         sync.Mutex
	state      ChatState
	cancel     context.CancelFunc
	done       chan struct{}
	pending    map[string]*pendingApproval
	dismissed  map[string]bool
	changed    chan struct{} // closed on the next change; guarded by mu
	usage      turnUsage     // the running turn's usage; guarded by mu
	unattended bool          // nobody answers this turn's requests; guarded by mu
	saveMu     sync.Mutex
	reviewMu   sync.Mutex
	settingsMu sync.Mutex
}
type chatManager struct {
	mu      sync.Mutex
	items   map[string]*chatSession
	drafts  map[string]ReviewDraft
	dataDir string
	closed  bool
	command func(string, ...string) *exec.Cmd
	// gh runs the GitHub CLI; replaced in tests so no real request is made.
	gh              func(ctx context.Context, dir string, args ...string) (string, error)
	catalogs        map[string]*modelCache
	usage           map[string]*usageCache
	skillLists      map[string]*skillCache
	projectRuns     map[string]*projectRun
	discoveryCtx    context.Context
	cancelDiscovery context.CancelFunc
	// runMu keeps two starts of a run's waiting parts from passing its
	// agent limit together.
	runMu sync.Mutex
	// minute is the unit of a part's time limit; shorter in tests.
	minute time.Duration
	// spending holds back turns ais starts on its own; see spending.go.
	spending SpendingLimits
	// usageFor reads an agent's plan usage; replaced in tests.
	usageFor func(ctx context.Context, tool string) AgentUsage
	// autonomy is what each project allows without asking; see autonomy.go.
	autonomy *autonomyStore
}

func newChats(dir string) *chatManager {
	m := &chatManager{items: map[string]*chatSession{}, drafts: map[string]ReviewDraft{}, dataDir: dir, command: exec.Command, gh: runGH, minute: time.Minute}
	m.discoveryCtx, m.cancelDiscovery = context.WithCancel(context.Background())
	return m
}
func (m *chatManager) load() error {
	entries, err := os.ReadDir(m.dataDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		// Only app-created UUID filenames may identify records. Bound disk reads.
		if _, err := uuid.Parse(strings.TrimSuffix(entry.Name(), ".json")); err != nil {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.Size() > chatFileLimit {
			continue
		}
		data, err := os.ReadFile(filepath.Join(m.dataDir, entry.Name()))
		if err != nil {
			return err
		}
		var state ChatState
		if json.Unmarshal(data, &state) != nil || state.ID+".json" != entry.Name() {
			continue
		}
		if state.Messages == nil {
			state.Messages = []ChatMessage{}
		}
		state.Approvals = []ChatApproval{}
		if busyChat(state.Status) {
			state.Status = "stopped"
			state.Error = "The previous run was interrupted. Send a message to continue."
		}
		state.Version++
		m.items[state.ID] = &chatSession{state: state, pending: map[string]*pendingApproval{}}
	}
	return nil
}

// A conversation keeps its newest messages up to these limits; older ones are
// dropped and the conversation is marked shortened. The agent keeps its own
// full transcript either way.
const (
	chatMessageLimit = 5000
	chatTextLimit    = 8 << 20
	// chatFileLimit bounds a saved conversation read from disk; JSON escaping
	// can make the file larger than its text.
	chatFileLimit = 64 << 20
	// chatPage is how many of the newest messages a window receives when it
	// reads a whole conversation. Older ones are loaded on request.
	chatPage = 300
)

func busyChat(status string) bool {
	return status == "running" || status == "waiting" || status == "stopping"
}
func cloneState(state ChatState) ChatState {
	data, _ := json.Marshal(state)
	var copy ChatState
	_ = json.Unmarshal(data, &copy)
	return copy
}
func (c *chatSession) change() {
	c.state.Version++
	c.state.UpdatedAt = time.Now()
	if c.changed != nil {
		close(c.changed)
		c.changed = nil
	}
}
func (m *chatManager) get(id string) (*chatSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.items[id]
	if c == nil {
		return nil, errors.New("conversation not found")
	}
	return c, nil
}
func (m *chatManager) list() []ChatState {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := []ChatState{}
	for _, c := range m.items {
		c.mu.Lock()
		if c.state.Closed {
			c.mu.Unlock()
			continue
		}
		// The list has no messages: leave them out before copying.
		head := c.state
		head.Messages = nil
		head.Approvals = nil
		state := cloneState(head)
		state.Messages = []ChatMessage{}
		state.Approvals = []ChatApproval{}
		if state.Review != nil {
			state.Review.Snapshot.Diff = ""
			for i := range state.Review.Snapshot.Files {
				state.Review.Snapshot.Files[i].Patch = ""
			}
		}
		c.mu.Unlock()
		result = append(result, state)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].UpdatedAt.Before(result[j].UpdatedAt) })
	return result
}

// read returns the whole conversation.
func (m *chatManager) read(id string) (ChatUpdate, error) {
	return m.watch(context.Background(), id, -1, 0, 0)
}

// watch returns what changed since version. A reader that is up to date waits
// up to wait for the next change, so an idle conversation costs no polling.
// Readers that are behind by a known amount receive a partial update. A full
// read holds at most page of the newest messages when page is above zero.
func (m *chatManager) watch(ctx context.Context, id string, version int64, wait time.Duration, page int) (ChatUpdate, error) {
	c, err := m.get(id)
	if err != nil {
		return ChatUpdate{}, err
	}
	c.mu.Lock()
	if version == c.state.Version && wait > 0 {
		if c.changed == nil {
			c.changed = make(chan struct{})
		}
		changed := c.changed
		c.mu.Unlock()
		timer := time.NewTimer(wait)
		select {
		case <-changed:
		case <-ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
		c.mu.Lock()
	}
	defer c.mu.Unlock()
	result := ChatUpdate{Version: c.state.Version}
	if version == c.state.Version {
		return result, nil
	}
	// Copy everything except messages through JSON, then copy only the
	// messages the reader needs. Message text is immutable once copied.
	head := c.state
	head.Messages = nil
	s := cloneState(head)
	if version > 0 && version < c.state.Version {
		result.Partial = true
		result.Count = len(c.state.Messages)
		if result.Count > 0 {
			result.First = c.state.Messages[0].ID
		}
		s.Messages = []ChatMessage{}
		for _, message := range c.state.Messages {
			if message.rev > version {
				s.Messages = append(s.Messages, message)
			}
		}
	} else {
		from := 0
		if page > 0 && len(c.state.Messages) > page {
			from = len(c.state.Messages) - page
		}
		s.Messages = append([]ChatMessage{}, c.state.Messages[from:]...)
		s.Earlier = from
	}
	result.State = &s
	return result, nil
}

// ChatPage is a run of older messages, and how many come before it.
type ChatPage struct {
	Messages []ChatMessage `json:"messages"`
	Earlier  int           `json:"earlier"`
}

// earlier returns up to limit messages just before the message before.
func (m *chatManager) earlier(id, before string, limit int) (ChatPage, error) {
	c, err := m.get(id)
	if err != nil {
		return ChatPage{}, err
	}
	if limit <= 0 || limit > chatMessageLimit {
		limit = chatPage
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	end := -1
	for i, message := range c.state.Messages {
		if message.ID == before {
			end = i
			break
		}
	}
	if end < 0 {
		return ChatPage{}, errors.New("that message is no longer in the conversation")
	}
	start := max(0, end-limit)
	return ChatPage{Messages: append([]ChatMessage{}, c.state.Messages[start:end]...), Earlier: start}, nil
}
func (m *chatManager) save(c *chatSession) error {
	if m.dataDir == "" {
		return nil
	}
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	c.mu.Lock()
	data, err := json.Marshal(c.state)
	id := c.state.ID
	c.mu.Unlock()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(m.dataDir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(m.dataDir, ".chat-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(m.dataDir, id+".json"))
}
func (m *chatManager) saveOrWarn(c *chatSession) {
	if err := m.save(c); err != nil {
		c.mu.Lock()
		c.state.Error = "Could not save desktop conversation: " + err.Error()
		c.change()
		c.mu.Unlock()
	}
}
func (m *chatManager) create(project, tool, sessionID, key string, messages []ChatMessage) (ChatState, error) {
	if tool != "codex" && tool != "claude" {
		return ChatState{}, errors.New("choose Codex or Claude Code")
	}
	if project == "" {
		return ChatState{}, errors.New("choose a project folder")
	}
	dir, err := application.Directory(project)
	if err != nil {
		return ChatState{}, err
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return ChatState{}, errors.New("the app is closing")
	}
	open := 0
	for _, c := range m.items {
		c.mu.Lock()
		match := key != "" && (c.state.SourceKey == key || (c.state.Tool == tool && c.state.SessionID == sessionID))
		if !c.state.Closed {
			open++
		}
		if match {
			c.state.Closed = false
			c.change()
		}
		state := cloneState(c.state)
		c.mu.Unlock()
		if match {
			m.mu.Unlock()
			m.saveOrWarn(c)
			return state, nil
		}
	}
	if open >= 100 {
		m.mu.Unlock()
		return ChatState{}, errors.New("close an older conversation before opening another (maximum 100)")
	}
	if messages == nil {
		messages = []ChatMessage{}
	}
	state := ChatState{ID: uuid.NewString(), Tool: tool, Project: dir, SessionID: sessionID, SourceKey: key, Title: "New conversation", Status: "idle", Messages: messages, Approvals: []ChatApproval{}, Version: 1, UpdatedAt: time.Now()}
	c := &chatSession{state: state, pending: map[string]*pendingApproval{}}
	m.items[state.ID] = c
	m.mu.Unlock()
	if err := m.save(c); err != nil {
		m.mu.Lock()
		delete(m.items, state.ID)
		m.mu.Unlock()
		return ChatState{}, err
	}
	return state, nil
}
func shorten(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	text = text[:limit]
	for !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}
	return text + "\n[Display shortened]"
}

// chatNow is the clock messages are stamped with; tests replace it.
var chatNow = time.Now

func (c *chatSession) message(item ChatMessage, appendText bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if item.Role == "assistant" && item.Kind == "text" && item.Model == "" {
		item.Model = c.state.ActiveModel
	}
	for i := range c.state.Messages {
		if c.state.Messages[i].ID == item.ID {
			old := &c.state.Messages[i]
			if appendText {
				old.Text = shorten(old.Text+item.Text, 100000)
			} else {
				old.Text = shorten(item.Text, 100000)
			}
			if item.Model != "" {
				old.Model = item.Model
			}
			if item.Status != "" {
				old.Status = item.Status
			}
			if item.Name != "" {
				old.Name = item.Name
			}
			old.rev = c.state.Version + 1
			c.boundMessages()
			c.change()
			return
		}
	}
	item.Text = shorten(item.Text, 100000)
	if item.At == "" {
		item.At = chatNow().UTC().Format(time.RFC3339)
	}
	item.rev = c.state.Version + 1
	c.state.Messages = append(c.state.Messages, item)
	c.boundMessages()
	c.change()
}
func (c *chatSession) boundMessages() {
	size := 0
	for _, msg := range c.state.Messages {
		size += len(msg.Text)
	}
	for len(c.state.Messages) > chatMessageLimit || size > chatTextLimit {
		size -= len(c.state.Messages[0].Text)
		c.state.Messages = c.state.Messages[1:]
		c.state.Shortened = true
	}
}
func (c *chatSession) sessionID(id string) {
	if id == "" {
		return
	}
	c.mu.Lock()
	c.state.SessionID = id
	c.change()
	c.mu.Unlock()
}

var errAgentsBusy = errors.New("eight agents are already running; stop or finish one first")

func (m *chatManager) send(id, text string) error { return m.sendWith(id, text, nil) }

// sendWith starts a turn with a message and, optionally, attached images.
func (m *chatManager) sendWith(id, text string, images []ChatImage) error {
	return m.start(id, text, images, false)
}

// start begins a turn. A compacting turn sends no message of the user's: the
// agent summarizes its own history; see chat_compact.go.
func (m *chatManager) start(id, text string, images []ChatImage, compact bool) error {
	if strings.TrimSpace(text) == "" || len(text) > reviewLimit+8192 {
		return errors.New("enter a message of up to 200,000 bytes")
	}
	c, err := m.get(id)
	if err != nil {
		return err
	}
	c.settingsMu.Lock()
	defer c.settingsMu.Unlock()
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return errors.New("the app is closing")
	}
	running := 0
	for _, other := range m.items {
		other.mu.Lock()
		if busyChat(other.state.Status) {
			running++
		}
		other.mu.Unlock()
	}
	if running >= 8 {
		m.mu.Unlock()
		return errAgentsBusy
	}
	c.mu.Lock()
	if c.state.Review == nil && len(text) > 200000 {
		c.mu.Unlock()
		m.mu.Unlock()
		return errors.New("message exceeds 200,000 bytes")
	}
	if busyChat(c.state.Status) {
		c.mu.Unlock()
		m.mu.Unlock()
		return errors.New("wait for this response or stop it before sending another message")
	}
	if c.state.Review != nil && len(c.state.Messages) > 0 {
		c.mu.Unlock()
		m.mu.Unlock()
		return errors.New("capture a fresh diff to run another review")
	}
	if c.state.Review != nil && len(images) > 0 {
		c.mu.Unlock()
		m.mu.Unlock()
		return errImagesInReview
	}
	if compact {
		if err := compactable(c.state); err != nil {
			c.mu.Unlock()
			m.mu.Unlock()
			return err
		}
	}
	limited := c.state.Limits != nil && c.state.Review == nil && !compact
	if limited {
		if err := m.limitReached(c.state.Limits); err != nil {
			c.mu.Unlock()
			m.mu.Unlock()
			return err
		}
	}
	// Check and store attachments before the turn starts, so a bad image
	// rejects the message instead of failing a running response.
	attached, err := m.saveImages(c.state.ID, images)
	if err != nil {
		c.mu.Unlock()
		m.mu.Unlock()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.done = make(chan struct{})
	done := c.done
	c.state.Status = "running"
	c.state.Closed = false
	c.state.Error = ""
	c.state.ModeNotice = ""
	c.state.ActiveModel = ""
	c.state.Approvals = []ChatApproval{}
	c.pending = map[string]*pendingApproval{}
	c.dismissed = map[string]bool{}
	c.usage = turnUsage{}
	var timeLeft time.Duration
	minutes := 0
	if limited {
		c.state.Limits.Sent++
		c.state.Limits.TimedOut = false
		timeLeft, minutes = m.timeLeft(c.state.Limits), c.state.Limits.Minutes
	}
	if c.state.Title == "New conversation" {
		c.state.Title = shorten(strings.ReplaceAll(text, "\n", " "), 80)
	}
	state := cloneState(c.state)
	c.change()
	c.mu.Unlock()
	m.mu.Unlock()
	display := text
	if state.Review != nil {
		display = "Review this working-tree snapshot with " + state.Tool + ".\nSnapshot: " + state.Review.Snapshot.Hash[:12]
	}
	names := []string{}
	for _, image := range attached {
		names = append(names, image.Name)
	}
	if len(names) == 0 {
		names = nil
	}
	userMessage := uuid.NewString()
	c.message(ChatMessage{ID: userMessage, Role: "user", Kind: "text", Text: display, Images: names, Sent: sentTurn(state, text, display, attached)}, false)
	m.saveOrWarn(c)
	started := time.Now()
	// A part with a time limit is stopped when it reaches it.
	var timedOut atomic.Bool
	var timer *time.Timer
	if timeLeft > 0 {
		timer = time.AfterFunc(timeLeft, func() {
			timedOut.Store(true)
			cancel()
		})
	}
	go func() {
		defer close(done)
		defer cancel()
		result, before, err := m.turn(ctx, c, state, text, attached, compact, userMessage)
		// Where the project asks for it, a failed check goes back to the
		// agent as the next message; see keep_going.go.
		for tries := 0; err == nil && ctx.Err() == nil && state.Review == nil && !compact; tries++ {
			next := m.keepGoing(ctx, c, before, tries)
			if next == "" {
				break
			}
			userMessage = uuid.NewString()
			state = c.nextTurn()
			c.message(ChatMessage{ID: userMessage, Role: "user", Kind: "text", Text: next, Sent: sentTurn(state, next, next, nil), Auto: true}, false)
			m.saveOrWarn(c)
			result, before, err = m.turn(ctx, c, state, next, nil, false, userMessage)
		}
		interrupted := ctx.Err() != nil
		if timer != nil {
			timer.Stop()
		}
		cancel()
		c.mu.Lock()
		c.cancel = nil
		c.unattended = false
		var run *WorkCopy
		if limited && c.state.Limits != nil {
			c.state.Limits.Worked += time.Since(started).Milliseconds()
			if c.state.Copy != nil && c.state.Copy.Run != "" {
				part := *c.state.Copy
				run = &part
			}
		}
		switch {
		case interrupted && timedOut.Load():
			c.state.Status = "stopped"
			c.state.Error = fmt.Sprintf("Stopped at this part's %d-minute limit. Lift its limits in the run's summary to continue.", minutes)
			if c.state.Limits != nil {
				c.state.Limits.TimedOut = true
			}
		case interrupted:
			c.state.Status = "stopped"
			c.state.Error = "Response stopped. Send a message to continue."
		case err != nil:
			c.state.Status = "error"
			c.state.Error = err.Error()
		default:
			c.state.Status = "idle"
		}
		if err == nil && !interrupted && c.state.Review != nil {
			if err := completeReview(c.state.Review, result); err != nil {
				c.state.Error = err.Error()
				c.state.Status = "error"
			}
		}
		c.change()
		c.mu.Unlock()
		m.saveOrWarn(c)
		// A part that finished frees an agent for the run's waiting parts.
		if run != nil {
			_ = m.startWaiting(run.Project, run.Run, true)
		}
	}()
	return nil
}

// turn runs one message through the agent. It returns the agent's result and
// the files as they were before it, as a checkpoint's commit, or "" without
// one.
func (m *chatManager) turn(ctx context.Context, c *chatSession, state ChatState, text string, images []savedImage, compact bool, messageID string) (result, before string, err error) {
	started := time.Now()
	// Retire approval handlers before allowing a new turn.
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		c.finishTurn(messageID, started)
		c.settle()
	}()
	// Keep the files as they are before the agent starts, so this turn
	// can be undone. A project outside Git simply has no checkpoint.
	if state.Review == nil && !compact {
		if point, err := m.addCheckpoint(ctx, c, state.Project, messageID, "turn"); err == nil {
			before = point.Commit
		}
	}
	state, cleanup, err := reviewDirectory(state)
	if err != nil {
		return "", before, err
	}
	defer cleanup()
	if state.Tool == "codex" {
		result, err = m.runCodex(ctx, c, state, text, images, compact)
	} else {
		result, err = m.runClaude(ctx, c, state, text, images)
	}
	return result, before, err
}

// settle leaves nothing of a turn that ended waiting or running.
func (c *chatSession) settle() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending = map[string]*pendingApproval{}
	c.state.Approvals = []ChatApproval{}
	if c.state.Status == "waiting" {
		c.state.Status = "running"
	}
	for i := range c.state.Messages {
		if c.state.Messages[i].Status == "running" {
			c.state.Messages[i].Status = "finished"
			c.state.Messages[i].rev = c.state.Version + 1
		}
	}
	c.change()
}

// nextTurn prepares a busy conversation for another turn and returns its
// state, with what the last turn set, such as the agent's session.
func (c *chatSession) nextTurn() ChatState {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dismissed = map[string]bool{}
	c.state.ModeNotice = ""
	c.state.ActiveModel = ""
	return cloneState(c.state)
}
func (c *chatSession) ask(ctx context.Context, view ChatApproval) (approvalReply, error) {
	if ctx.Err() == nil && c.declineUnattended(view) {
		return approvalReply{Unattended: true}, nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pending := &pendingApproval{View: view, Reply: make(chan approvalReply, 1), Cancel: cancel}
	c.mu.Lock()
	if ctx.Err() != nil {
		c.mu.Unlock()
		return approvalReply{}, ctx.Err()
	}
	if !busyChat(c.state.Status) || c.state.Status == "stopping" {
		c.mu.Unlock()
		return approvalReply{}, errors.New("turn is no longer accepting approvals")
	}
	if c.dismissed[view.ID] {
		c.mu.Unlock()
		return approvalReply{}, errors.New("approval request already resolved")
	}
	if c.pending[view.ID] != nil {
		c.mu.Unlock()
		return approvalReply{}, errors.New("duplicate approval request")
	}
	c.pending[view.ID] = pending
	c.state.Approvals = append(c.state.Approvals, view)
	c.state.Status = "waiting"
	c.change()
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if c.pending[view.ID] != pending {
			c.mu.Unlock()
			return
		}
		delete(c.pending, view.ID)
		for i, a := range c.state.Approvals {
			if a.ID == view.ID {
				c.state.Approvals = append(c.state.Approvals[:i], c.state.Approvals[i+1:]...)
				break
			}
		}
		if len(c.pending) == 0 && c.state.Status == "waiting" {
			c.state.Status = "running"
		}
		c.change()
		c.mu.Unlock()
	}()
	select {
	case reply := <-pending.Reply:
		return reply, nil
	case <-ctx.Done():
		return approvalReply{}, ctx.Err()
	}
}
func (m *chatManager) approve(id, request string, allow bool, answers map[string]string) error {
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
	if allow {
		for _, q := range p.View.Questions {
			if strings.TrimSpace(answers[q.ID]) == "" {
				return fmt.Errorf("answer %s before continuing", q.Text)
			}
			if len(answers[q.ID]) > 10000 {
				return errors.New("answer is too long")
			}
		}
	}
	select {
	case p.Reply <- approvalReply{Allow: allow, Answers: answers}:
		p.Answered = true
		return nil
	default:
		return errors.New("request already answered")
	}
}
func (m *chatManager) stop(id string) error {
	c, err := m.get(id)
	if err != nil {
		return err
	}
	c.mu.Lock()
	if c.cancel != nil {
		c.state.Status = "stopping"
		c.cancel()
		c.change()
	}
	c.mu.Unlock()
	return nil
}

// Closing hides the tab, preserving review links and saved metadata.
func (m *chatManager) remove(id string) error {
	c, err := m.get(id)
	if err != nil {
		return err
	}
	c.mu.Lock()
	if busyChat(c.state.Status) {
		c.mu.Unlock()
		return errors.New("stop this conversation before closing it")
	}
	c.state.Closed = true
	c.change()
	c.mu.Unlock()
	return m.save(c)
}
func (m *chatManager) close() {
	m.mu.Lock()
	m.closed = true
	m.cancelDiscovery()
	items := []*chatSession{}
	for _, c := range m.items {
		items = append(items, c)
	}
	m.mu.Unlock()
	m.stopAllProjectRuns()
	for _, c := range items {
		c.mu.Lock()
		if c.cancel != nil {
			c.cancel()
		}
		done := c.done
		c.mu.Unlock()
		if done != nil {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
			}
		}
	}
}
