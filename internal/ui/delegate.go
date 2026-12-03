package ui

import (
	"fmt"
	"image"
	_ "image/png"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"cliptui/internal/config"
	"cliptui/internal/rules"
	"cliptui/internal/store"
)

// clipItem wraps a store.Clip so bubbles/list can show and filter it.
// label is the single-line text the row shows, computed once up front
// (for images that means decoding the PNG header for its dimensions,
// which is too slow to redo on every render).
type clipItem struct {
	clip  store.Clip
	label string
	rule  config.Rule // the first rule that matched, Name "" if none
}

func (i clipItem) FilterValue() string { return i.clip.Preview() }

// activeRules classifies clips (masking and so on). New sets it from the
// config; nil (in tests) matches nothing.
var activeRules *rules.Set

func newItem(c store.Clip) clipItem {
	r, _ := activeRules.Match(c)
	label := rowLabel(c)
	if r.Mask {
		label = rules.Masked(r, c.Text)
	}
	return clipItem{clip: c, label: label, rule: r}
}

func toItems(clips []store.Clip) []list.Item {
	items := make([]list.Item, len(clips))
	for i, c := range clips {
		items[i] = newItem(c)
	}
	return items
}

// rowLabel flattens a clip into one line: text with all whitespace runs
// (newlines included) collapsed to single spaces, images as their size.
func rowLabel(c store.Clip) string {
	if c.Kind == store.KindImage {
		if w, h, ok := imageSize(c.ImagePath); ok {
			return fmt.Sprintf("image %d×%d", w, h)
		}
		return "image"
	}
	return strings.Join(strings.Fields(c.Text), " ")
}

func imageSize(path string) (int, int, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

// relTime is the short, muted age shown at the right edge of each row.
func relTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	default:
		return t.Local().Format("Jan 02")
	}
}

// delegate renders one line per clip: cursor, pin marker, kind letter,
// truncated preview, and age right-aligned. Plain letters (T/I) rather than
// Nerd Font icons, matching notif-tui, which assumes no patched font.
type delegate struct{}

const timeColWidth = 6 // "Jan 02"

func (delegate) Height() int                             { return 1 }
func (delegate) Spacing() int                            { return 0 }
func (delegate) Update(_ tea.Msg, _ *list.Model) tea.Cmd { return nil }

func (delegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	it, ok := item.(clipItem)
	if !ok {
		return
	}
	width := m.Width()
	selected := index == m.Index()

	pin := " "
	if it.clip.Pinned {
		pin = "*"
	}
	kind := "T"
	if it.clip.Kind == store.KindImage {
		kind = "I"
	}
	age := fmt.Sprintf("%*s", timeColWidth, relTime(it.clip.UpdatedAt))

	// "▸ " + pin + kind + " " + label + " " + age
	labelWidth := width - 2 - 1 - 1 - 1 - 1 - timeColWidth
	if labelWidth < 1 {
		labelWidth = 1
	}
	label := ansi.Truncate(it.label, labelWidth, "…")
	label += strings.Repeat(" ", max(0, labelWidth-ansi.StringWidth(label)))

	if selected {
		line := "▸ " + pin + kind + " " + label + " " + age
		fmt.Fprint(w, selectedStyle.Render(line))
		return
	}

	kindStyle := textKindStyle
	if it.clip.Kind == store.KindImage {
		kindStyle = imageKindStyle
	}
	fmt.Fprint(w, "  "+
		pinStyle.Render(pin)+
		kindStyle.Render(kind)+" "+
		label+" "+
		dimStyle.Render(age))
}
