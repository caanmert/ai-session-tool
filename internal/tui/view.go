package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/caanmert/ai-session-tool/internal/model"
	"github.com/caanmert/ai-session-tool/internal/render"
	"github.com/caanmert/ai-session-tool/internal/textutil"
	"github.com/caanmert/ai-session-tool/internal/ui"
)

func (m Model) View() string {
	if m.width == 0 {
		return ""
	}
	listH, previewH := m.layout()
	parts := []string{m.header()}
	parts = append(parts, m.list(listH)...)
	if previewH > 0 {
		parts = append(parts, m.separator())
		switch {
		case m.help:
			parts = append(parts, fit(m.helpView(), previewH)...)
		case m.statsBy != "":
			parts = append(parts, fit(m.statsView(previewH), previewH)...)
		default:
			m.preview.Width, m.preview.Height = m.width, previewH
			parts = append(parts, fit(m.preview.View(), previewH)...)
		}
	}
	parts = append(parts, m.footer())
	for i, p := range parts {
		parts[i] = ansi.Truncate(p, m.width, "…")
	}
	return strings.Join(parts, "\n")
}

// fit returns exactly n lines of s, padding with empty lines.
func fit(s string, n int) []string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	for len(lines) < n {
		lines = append(lines, "")
	}
	return lines
}

func (m Model) header() string {
	t := m.d.Theme
	title := t.Bold(" ais")
	var info string
	switch {
	case m.loading && !m.scanned:
		info = m.spinner.View() + t.Faint(" scanning sessions…")
	default:
		claude, codex, archived := 0, 0, 0
		for _, s := range m.sessions {
			switch {
			case s.Archived:
				archived++
			case s.Tool == model.ToolCodex:
				codex++
			default:
				claude++
			}
		}
		total := len(m.sessions) - archived
		count := fmt.Sprintf("%d sessions", total)
		if !m.query.empty() {
			count = fmt.Sprintf("%d of %d sessions", len(m.view), total)
			byText := 0
			for _, i := range m.view {
				if !m.query.matchWords(m.sessions[i]) {
					byText++
				}
			}
			if byText > 0 {
				count += fmt.Sprintf(" (%d by conversation)", byText)
			}
		}
		info = t.Faint(count+"  ·  ") + t.Tool(model.ToolClaude, fmt.Sprintf("%s claude %d", ui.Mark(model.ToolClaude), claude)) +
			t.Faint("  ") + t.Tool(model.ToolCodex, fmt.Sprintf("%s codex %d", ui.Mark(model.ToolCodex), codex))
		if m.loading {
			info += "  " + m.spinner.View()
		}
		if archived > 0 && !m.query.archived {
			info += t.Faint(fmt.Sprintf("  ·  %d archived", archived))
		}
		if m.warnings > 0 {
			info += t.Faint("  ·  ") + t.Warn(fmt.Sprintf("%d warnings (ais doctor)", m.warnings))
		}
	}
	return title + "  " + info
}

// columns decides which list columns fit the terminal width.
type columns struct {
	project, branch, tokens bool
	titleW                  int
}

func (m Model) columns() columns {
	c := columns{project: m.width >= 70, branch: m.width >= 100, tokens: m.width >= 85}
	// cursor 2, live 2, tool 8 (mark, space, name), age 4, msgs 4, plus
	// two-space gaps.
	used := 2 + 2 + 8 + 2 + 2 + 4 + 2 + 4
	if c.project {
		used += 14 + 2
	}
	if c.branch {
		used += 16 + 2
	}
	if c.tokens {
		used += 6 + 2
	}
	c.titleW = max(m.width-used, 10)
	return c
}

func (m Model) list(n int) []string {
	t := m.d.Theme
	if !m.scanned {
		return fit("", n)
	}
	if len(m.view) == 0 {
		msg := "  no sessions found — run `ais setup` for session locations and next steps"
		if !m.query.empty() {
			msg = "  no sessions match — esc clears the filter"
		}
		return fit(t.Faint(msg), n)
	}
	c := m.columns()
	now := m.d.Now()
	var rows []string
	for i := m.top; i < len(m.view) && i < m.top+n; i++ {
		s := m.sessions[m.view[i]]
		sel := i == m.cursor
		pad := func(text string, w int, right bool) string {
			text = textutil.Truncate(text, w)
			gap := strings.Repeat(" ", max(w-ui.Width(text), 0))
			if right {
				return gap + text
			}
			return text + gap
		}

		cursor := "  "
		if sel {
			cursor = t.Tool(s.Tool, "▌ ")
			if !t.Color {
				cursor = "> "
			}
		}
		live := "  "
		if s.Live != nil {
			live = t.Live(ui.LiveMark + " ")
		}
		title := render.Title(t, s, c.titleW, sel)
		title += strings.Repeat(" ", max(c.titleW-ui.Width(title), 0))
		row := cursor + live + t.Tool(s.Tool, ui.Mark(s.Tool)+" "+pad(string(s.Tool), 6, false)) + "  " + title
		if c.project {
			row += "  " + t.Faint(pad(s.Project(), 14, false))
		}
		if c.branch {
			row += "  " + t.Branch(pad(s.GitBranch, 16, false))
		}
		row += "  " + t.Age(now, s.UpdatedAt, pad(render.Age(now, s.UpdatedAt), 4, true))
		row += "  " + t.Faint(pad(fmt.Sprint(s.MessageCount()), 4, true))
		if c.tokens {
			row += "  " + t.Faint(pad(render.Tokens(s.Usage.Total()), 6, true))
		}
		rows = append(rows, row)
	}
	return fit(strings.Join(rows, "\n"), n)
}

func (m Model) separator() string {
	t := m.d.Theme
	label := " preview "
	switch {
	case m.help:
		label = " keys "
	case m.statsBy != "":
		label = " stats · by " + m.statsBy + " "
	}
	if m.focus == focusPreview && !m.help && m.statsBy == "" {
		label = " preview · scrolling (tab to go back) "
	}
	left := "──"
	rest := max(m.width-ui.Width(left+label), 0)
	if m.focus == focusPreview && !m.help && m.statsBy == "" {
		return t.Faint(left) + t.Bold(label) + t.Faint(strings.Repeat("─", rest))
	}
	return t.Faint(left + label + strings.Repeat("─", rest))
}

func (m Model) footer() string {
	t := m.d.Theme
	if m.filtering {
		return m.filter.View()
	}
	switch m.prompt {
	case promptRename, promptTag:
		return " " + m.input.View()
	case promptTrash:
		s, _ := m.current()
		return " " + t.Warn("move ") + t.Bold(textutil.Truncate(s.Title, max(m.width-40, 10))) + t.Warn(" to the trash? ") + t.Bold("y") + t.Faint("/n")
	}
	if m.status != "" {
		if m.statusError {
			return " " + t.Error(m.status)
		}
		return " " + t.OK(m.status)
	}
	type hint struct {
		text string
		prio int // lower stays longer on narrow screens
	}
	key := func(k, desc string, prio int) hint { return hint{t.Bold(k) + " " + t.Faint(desc), prio} }
	hints := []hint{
		key("enter", "resume", 0), key("f", "fork", 3), key("n", "new", 5), key("y", "copy", 6),
		key("r", "rename", 4), key("t", "tag", 4), key("p", "pin", 5), key("d", "trash", 6),
		key("/", "filter", 1), key("s", "stats", 6), key("tab", "preview", 7), key("?", "keys", 2), key("q", "quit", 2),
	}
	if !m.query.empty() {
		hints = append([]hint{{t.Faint("filter: ") + m.filter.Value(), 0}, key("esc", "clear", 1)}, hints...)
	}
	sep := t.Faint("  ·  ")
	// Drop the least important hints until the line fits.
	for maxPrio := 7; maxPrio >= 0; maxPrio-- {
		var parts []string
		for _, h := range hints {
			if h.prio <= maxPrio {
				parts = append(parts, h.text)
			}
		}
		line := " " + strings.Join(parts, sep)
		if ui.Width(line) <= m.width || maxPrio == 0 {
			return line
		}
	}
	return ""
}

func (m Model) helpView() string {
	t := m.d.Theme
	k := func(keys, desc string) string {
		return fmt.Sprintf("   %s  %s", t.ID(fmt.Sprintf("%-10s", keys)), desc)
	}
	left := []string{
		"", " " + t.Bold("Sessions"),
		k("↑↓ j/k", "move   pgup/pgdn page   g/G first/last"),
		k("enter", "resume in its project; back here when it exits"),
		k("f", "fork: continue in a new session, keep the original"),
		k("n", "new session in the same project and tool"),
		k("y", "copy the resume command"),
		k("s", "stats: usage by day, model, project; again to cycle"),
		k("ctrl+r", "rescan"),
		"", " " + t.Bold("Organize"),
		k("r", "rename (empty restores the tool's title)"),
		k("t", "tags: bug +auth -old adds and removes"),
		k("p", "pin to the top / unpin"),
		k("a", "archive (hidden unless is:archived) / unarchive"),
		k("d", "move to the trash (ais restore brings it back)"),
	}
	right := []string{
		"", " " + t.Bold("Filter"),
		k("/", "filter; enter keeps it, esc clears"),
		"   " + t.Faint("words match titles, prompts, tags and conversations"),
		"   " + t.Faint("t:codex  p:api  b:main  #tag"),
		"   " + t.Faint("is:live  is:pinned  is:archived"),
		"", " " + t.Bold("Preview"),
		k("tab", "focus it, then ↑↓ pgup/pgdn g/G"),
		k("J/K", "scroll the preview from the list"),
		"", " " + t.Bold("Other"),
		k("?  esc", "close this help"),
		k("q", "quit"),
	}
	if m.width < 120 {
		return strings.Join(append(left, right...), "\n")
	}
	colW := 0
	for _, l := range left {
		colW = max(colW, ui.Width(l))
	}
	var b strings.Builder
	for i := 0; i < max(len(left), len(right)); i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		b.WriteString(l + strings.Repeat(" ", colW-ui.Width(l)+4) + r + "\n")
	}
	return b.String()
}
