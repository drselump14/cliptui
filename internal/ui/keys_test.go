package ui

import (
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"

	"cliptui/internal/config"
)

func filterModel(t *testing.T, cfg config.Config) Model {
	t.Helper()
	m, _ := newTestModel(t, cfg, "alpha", "beta", "kappa")
	return drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
}

// ctrl+] and esc leave the filter prompt and keep the filter.
func TestNormalModeKeys(t *testing.T) {
	for _, leave := range []tea.KeyMsg{{Type: tea.KeyCtrlCloseBracket}, {Type: tea.KeyEsc}} {
		m := filterModel(t, config.Config{})
		for _, k := range []string{"/", "a", "l"} {
			m = drive(t, m, keyMsg(k))
		}
		m = drive(t, m, leave)
		if m.list.FilterState() != list.FilterApplied || m.list.FilterValue() != "al" {
			t.Fatalf("%s: state %v filter %q, want applied \"al\"", leave, m.list.FilterState(), m.list.FilterValue())
		}
	}
}

// k then j, quickly, leaves the filter prompt; the k doesn't stay in it.
func TestKJSequence(t *testing.T) {
	m := filterModel(t, config.Config{})
	for _, k := range []string{"/", "a", "k", "j"} {
		m = drive(t, m, keyMsg(k))
	}
	if m.list.FilterState() != list.FilterApplied || m.list.FilterValue() != "a" {
		t.Fatalf("state %v filter %q, want applied \"a\"", m.list.FilterState(), m.list.FilterValue())
	}

	// Typed slowly, k and j are just text.
	m = filterModel(t, config.Config{})
	m = drive(t, m, keyMsg("/"))
	m = drive(t, m, keyMsg("k"))
	time.Sleep(seqTimeout + 50*time.Millisecond)
	m = drive(t, m, keyMsg("j"))
	if m.list.FilterState() != list.Filtering || m.list.FilterValue() != "kj" {
		t.Fatalf("state %v filter %q, want still typing \"kj\"", m.list.FilterState(), m.list.FilterValue())
	}
}

// [keys] rebinds commands; the old keys stop working.
func TestRebindKeys(t *testing.T) {
	b, err := config.ResolveKeys(map[string]config.KeyList{"preview": {"p"}, "down": {"n"}, "normal": {"jk"}})
	if err != nil {
		t.Fatal(err)
	}
	m := filterModel(t, config.Config{Bindings: b})
	if m = drive(t, m, keyMsg("v")); m.preview {
		t.Fatal("v still toggles the preview")
	}
	if m = drive(t, m, keyMsg("p")); !m.preview {
		t.Fatal("p doesn't toggle the preview")
	}
	if m = drive(t, m, keyMsg("j")); m.list.Index() != 0 {
		t.Fatal("j still moves down")
	}
	if m = drive(t, m, keyMsg("n")); m.list.Index() != 1 {
		t.Fatal("n doesn't move down")
	}
	for _, k := range []string{"/", "a", "j", "k"} {
		m = drive(t, m, keyMsg(k))
	}
	if m.list.FilterState() != list.FilterApplied || m.list.FilterValue() != "a" {
		t.Fatalf("jk: state %v filter %q", m.list.FilterState(), m.list.FilterValue())
	}
	if got := m.keys.label("preview"); got != "p" {
		t.Fatalf("preview label %q", got)
	}
}
