package ui

import (
	"html"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"cliptui/internal/config"
	"cliptui/internal/rules"
	"cliptui/internal/store"
)

// Rich previews: what a rule asks for beyond the clip's own text. A
// preview_cmd (a fetcher) runs in the background once per clip per
// session; HTML, the clip's own or fetched, is shown as readable text,
// since a terminal can't render a page.

type richState int

const (
	richLoading richState = iota + 1
	richDone
	richFailed
)

type richResult struct {
	state richState
	text  string // the preview, or the error
	note  string // shown after the meta line: where the text came from
}

// richCache is shared by every copy of the Model (Bubble Tea passes the
// model by value), keyed by clip id.
type richCache map[string]*richResult

type richDoneMsg struct {
	id  string
	res richResult
}

const richTimeout = 15 * time.Second

// needsRich reports whether r changes what the preview shows for c.
func needsRich(r config.Rule, c store.Clip) bool {
	if r.Mask {
		return false
	}
	return r.PreviewCmd != "" || (r.Preview == "html" && c.Kind == store.KindText)
}

// richCmd starts the selected clip's rich preview if it needs one and
// hasn't been started yet.
func (m Model) richCmd() tea.Cmd {
	it, ok := m.list.SelectedItem().(clipItem)
	if !ok || !m.preview || !needsRich(it.rule, it.clip) {
		return nil
	}
	if _, started := m.rich[it.clip.ID]; started {
		return nil
	}
	m.rich[it.clip.ID] = &richResult{state: richLoading}
	r, c := it.rule, it.clip
	return func() tea.Msg {
		res := richResult{state: richDone}
		text := c.Text
		if r.PreviewCmd != "" {
			out, err := rules.RunPreview(r, c, richTimeout)
			if err != nil {
				return richDoneMsg{c.ID, richResult{state: richFailed, text: err.Error()}}
			}
			text = string(out)
			res.note = "from " + r.Name + " preview_cmd"
		}
		if r.Preview == "html" {
			text = htmlToText(text)
			if res.note == "" {
				res.note = "HTML shown as text"
			} else {
				res.note += ", HTML shown as text"
			}
		}
		res.text = text
		return richDoneMsg{c.ID, res}
	}
}

var (
	reDropBlock = regexp.MustCompile(`(?is)<(script|style|head|noscript|template)\b.*?</(script|style|head|noscript|template)\s*>`)
	reComment   = regexp.MustCompile(`(?s)<!--.*?-->`)
	reBreak     = regexp.MustCompile(`(?i)<br\s*/?>`)
	reBlockEnd  = regexp.MustCompile(`(?i)</(p|div|section|article|header|footer|h[1-6]|tr|table|ul|ol|blockquote|pre)\s*>`)
	reItem      = regexp.MustCompile(`(?i)<li\b[^>]*>`)
	reCell      = regexp.MustCompile(`(?i)</t[dh]\s*>`)
	reTag       = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpaces    = regexp.MustCompile(`[ \t\f\v]+`)
	reBlank     = regexp.MustCompile(`\n\s*\n\s*\n+`)
)

// htmlToText turns HTML into readable plain text: scripts, styles and
// comments dropped, block ends and <br> as newlines, list items as
// bullets, every other tag removed, entities decoded. Nothing is fetched
// or run.
func htmlToText(s string) string {
	s = reDropBlock.ReplaceAllString(s, "")
	s = reComment.ReplaceAllString(s, "")
	s = reBreak.ReplaceAllString(s, "\n")
	s = reBlockEnd.ReplaceAllString(s, "\n\n")
	s = reItem.ReplaceAllString(s, "\n• ")
	s = reCell.ReplaceAllString(s, "  ")
	s = reTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(reSpaces.ReplaceAllString(l, " "))
	}
	s = strings.Join(lines, "\n")
	s = reBlank.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
