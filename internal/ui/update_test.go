package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"

	"cliptui/internal/config"
	"cliptui/internal/store"
)

func keyMsg(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// drive feeds msg and synchronously runs any resulting cmds (one level of
// batches), feeding their messages back, like the tea runtime would.
func drive(t *testing.T, m Model, msg tea.Msg) Model {
	nm, cmd := m.Update(msg)
	m = nm.(Model)
	var run func(c tea.Cmd)
	pending := []tea.Msg{}
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		done := make(chan tea.Msg, 1)
		go func() { done <- c() }()
		select {
		case r := <-done:
			if b, ok := r.(tea.BatchMsg); ok {
				for _, c2 := range b {
					run(c2)
				}
				return
			}
			if r != nil {
				pending = append(pending, r)
			}
		case <-time.After(200 * time.Millisecond):
		}
	}
	run(cmd)
	for _, p := range pending {
		if _, q := p.(tea.QuitMsg); q {
			continue
		}
		m = drive(t, m, p)
	}
	return m
}

// Pinning while a filter is applied, clearing the filter with Esc (which
// must not quit), then deleting must remove exactly the selected clip.
func TestPinFilteredThenDelete(t *testing.T) {
	// Pin and delete touch the iCloud mirror: keep it out of the real one.
	t.Setenv("CLIPTUI_ICLOUD_DIR", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"pwned thing", "hello", "example", "func main", "short note", "gitlab", "email", "stripe"} {
		if _, err := st.Upsert(store.KindText, s, "", store.HashText(s)); err != nil {
			t.Fatal(err)
		}
	}
	m, err := New(context.Background(), st, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	// "p" and "d" while typing the filter are filter text, not commands.
	// tab applies the filter without pasting (enter would paste and quit).
	for _, k := range []string{"/", "p", "w", "n", "d", "tab", "P", "esc"} {
		m = drive(t, m, keyMsg(k))
	}
	if c, ok := m.selected(); !ok || c.Text != "pwned thing" || !c.Pinned {
		t.Fatalf("selected %+v, want pinned \"pwned thing\"", c)
	}
	// d asks first; any other key keeps the clip.
	m = drive(t, m, keyMsg("d"))
	m = drive(t, m, keyMsg("j"))
	if clips, _ := st.List(); len(clips) != 8 {
		t.Fatalf("a key other than y/d deleted a clip: %d left", len(clips))
	}
	if c, ok := m.selected(); !ok || c.Text != "pwned thing" {
		t.Fatalf("the cancelling key moved the cursor: %+v", c)
	}
	m = drive(t, m, keyMsg("d"))
	m = drive(t, m, keyMsg("y"))
	clips, _ := st.List()
	if len(clips) != 7 {
		t.Fatalf("got %d clips, want 7", len(clips))
	}
	for _, c := range clips {
		if c.Text == "pwned thing" || c.Pinned {
			t.Errorf("unexpected clip left: %+v", c)
		}
	}

	// Deleting the last row must not crash and must leave a selection.
	m = drive(t, m, keyMsg("G"))
	m = drive(t, m, keyMsg("d"))
	m = drive(t, m, keyMsg("d")) // d d confirms too
	if _, ok := m.selected(); !ok || len(m.list.Items()) != 6 {
		t.Fatalf("after deleting last row: %d items, selection ok=%v", len(m.list.Items()), ok)
	}
}

// The preview starts hidden (list uses the full width) and p toggles it.
func TestPreviewToggle(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Upsert(store.KindText, "one", "", store.HashText("one")); err != nil {
		t.Fatal(err)
	}
	m, err := New(context.Background(), st, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m = drive(t, m, tea.WindowSizeMsg{Width: 100, Height: 20})
	if m.preview || m.list.Width() != 100 || strings.Contains(m.View(), "│") {
		t.Fatalf("preview should start hidden with a full-width list")
	}
	m = drive(t, m, keyMsg("v"))
	if !m.preview || m.list.Width() != 50 || !strings.Contains(m.View(), "│") {
		t.Fatalf("v should show the preview at 50:50 (list width %d)", m.list.Width())
	}
	m = drive(t, m, keyMsg("v"))
	if m.preview || m.list.Width() != 100 {
		t.Fatalf("second v should hide it again")
	}
}

// The list shows visibleRows clips and scrolls one line at a time.
func TestScrollWindow(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 25 {
		s := fmt.Sprintf("clip %02d", i)
		if _, err := st.Upsert(store.KindText, s, "", store.HashText(s)); err != nil {
			t.Fatal(err)
		}
	}
	m, err := New(context.Background(), st, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m = drive(t, m, tea.WindowSizeMsg{Width: 80, Height: 40})
	rows := func() int { return strings.Count(m.View(), "\n") }
	start := rows()

	for range 10 {
		m = drive(t, m, keyMsg("j"))
	}
	if m.list.Index() != 10 || m.offset != 1 {
		t.Fatalf("after 10×j: index %d offset %d, want 10 and 1", m.list.Index(), m.offset)
	}
	if !strings.Contains(m.View(), "2–11") || rows() != start {
		t.Fatalf("view should show rows 2–11 at the same height:\n%s", m.View())
	}
	m = drive(t, m, keyMsg("G"))
	if m.offset != 15 {
		t.Fatalf("G: offset %d, want 15", m.offset)
	}
	m = drive(t, m, tea.KeyMsg{Type: tea.KeyCtrlU})
	if m.list.Index() != 14 || m.offset != 14 {
		t.Fatalf("ctrl+u: index %d offset %d, want 14 and 14", m.list.Index(), m.offset)
	}
	m = drive(t, m, keyMsg("g"))
	if m.offset != 0 {
		t.Fatalf("g: offset %d, want 0", m.offset)
	}
}

// T and I narrow the list to text / image clips (same key again: all);
// C then a span key clears recent unpinned clips, other keys cancel.
func TestKindFilterAndClear(t *testing.T) {
	t.Setenv("CLIPTUI_ICLOUD_DIR", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	imp := func(kind store.Kind, s string, age time.Duration) {
		if _, err := st.Import(kind, s, "", store.HashText(string(kind)+s), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	imp(store.KindText, "fresh text", time.Minute)
	imp(store.KindImage, "", 2*time.Minute)
	imp(store.KindText, "old text", 2*time.Hour)

	m, err := New(context.Background(), st, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	count := func() int { return len(m.list.VisibleItems()) }

	m = drive(t, m, keyMsg("I"))
	if count() != 1 {
		t.Fatalf("I shows %d clips, want the 1 image", count())
	}
	m = drive(t, m, keyMsg("T"))
	if count() != 2 {
		t.Fatalf("T shows %d clips, want 2 text", count())
	}
	m = drive(t, m, keyMsg("T"))
	if count() != 3 {
		t.Fatalf("T again shows %d clips, want all 3", count())
	}

	m = drive(t, m, keyMsg("C"))
	if f := m.footerView(); !strings.Contains(f, "Clear last") || !strings.Contains(f, "15m") || strings.Contains(f, "all") {
		t.Errorf("clear prompt footer %q", f)
	}
	m = drive(t, m, keyMsg("x")) // cancels
	if clips, _ := st.List(); len(clips) != 3 {
		t.Fatalf("a cancelled clear deleted clips: %d left", len(clips))
	}
	m = drive(t, m, keyMsg("C"))
	m = drive(t, m, keyMsg("1")) // 5m
	clips, _ := st.List()
	if len(clips) != 1 || clips[0].Text != "old text" || count() != 1 {
		t.Fatalf("after clearing 5m: store %+v, list shows %d", clips, count())
	}
	if !strings.Contains(m.status, "cleared 2 clips") {
		t.Errorf("status %q", m.status)
	}
}

// While typing a filter, down applies it and already moves to the next
// match (the list alone would only apply it), so one more enter pastes.
func TestFilterDownMovesCursor(t *testing.T) {
	t.Setenv("CLIPTUI_ICLOUD_DIR", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"note one", "other", "note two"} {
		if _, err := st.Upsert(store.KindText, s, "", store.HashText(s)); err != nil {
			t.Fatal(err)
		}
	}
	m, err := New(context.Background(), st, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	for _, k := range []string{"/", "n", "o", "t", "e"} {
		m = drive(t, m, keyMsg(k))
	}
	first, _ := m.selected()
	m = drive(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.list.FilterState() != list.FilterApplied {
		t.Fatalf("filter state %v, want applied", m.list.FilterState())
	}
	if c, ok := m.selected(); !ok || c.ID == first.ID || !strings.HasPrefix(c.Text, "note") {
		t.Fatalf("selected %+v after down, want the other note (first was %q)", c, first.Text)
	}
}

func TestFilterCtrlFOpensMenu(t *testing.T) {
	t.Setenv("CLIPTUI_ICLOUD_DIR", t.TempDir())
	st, err := store.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"note one", "other"} {
		if _, err := st.Upsert(store.KindText, s, "", store.HashText(s)); err != nil {
			t.Fatal(err)
		}
	}
	m, err := New(context.Background(), st, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	for _, k := range []string{"/", "n", "o", "t", "e"} {
		m = drive(t, m, keyMsg(k))
	}
	m = drive(t, m, tea.KeyMsg{Type: tea.KeyCtrlF})
	if m.menu == nil {
		t.Fatal("ctrl+f while typing a filter: menu not open")
	}
	if m.list.FilterState() != list.FilterApplied || m.list.FilterValue() != "note" {
		t.Fatalf("filter %v %q, want applied \"note\"", m.list.FilterState(), m.list.FilterValue())
	}
	if c, _ := m.selected(); c.Text != "note one" {
		t.Fatalf("menu is for %q, want the match", c.Text)
	}
}
