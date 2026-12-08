package ui

import (
	"net/url"
	"os/exec"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"cliptui/internal/clipops"
	"cliptui/internal/store"
)

// menuEntry is one line of the actions menu (tab): a built-in or one of
// the user's actions that applies to the selected clip.
type menuEntry struct {
	title string
	key   string // the list key that does the same, shown on the right
	cmd   string // its command in the keymap, for a built-in
	run   func(m Model) (tea.Model, tea.Cmd)
}

// openMenu builds the actions menu for the selected clip, Alfred-style:
// paste and copy first, what fits this clip (open a URL, open or reveal
// an image, the user's actions), then preview, pin and delete.
func (m Model) openMenu() Model {
	it, ok := m.list.SelectedItem().(clipItem)
	if !ok {
		return m
	}
	c := it.clip
	menu := []menuEntry{
		{"Paste", m.keys.label("paste"), "paste", func(m Model) (tea.Model, tea.Cmd) { return m.copyBack(true) }},
		{"Copy", m.keys.label("copy"), "copy", func(m Model) (tea.Model, tea.Cmd) { return m.copyBack(false) }},
	}
	if it.rule.Name == "url" {
		menu = append(menu, menuEntry{"Open in browser", m.keys.label("open_url"), "open_url", func(m Model) (tea.Model, tea.Cmd) { return m.openURL(c) }})
	}
	if c.Kind == store.KindImage {
		menu = append(menu,
			menuEntry{"Open image", "", "", func(m Model) (tea.Model, tea.Cmd) { return m.openWith("opened", c.ImagePath) }},
			menuEntry{"Reveal in Finder", "", "", func(m Model) (tea.Model, tea.Cmd) { return m.openWith("revealed", "-R", c.ImagePath) }},
		)
	}
	for _, a := range m.actions {
		if clipops.Applies(a, c, it.rule.Name) != "" {
			continue
		}
		a := a
		title := capitalize(clipops.ActionName(a))
		switch a.Output {
		case "paste":
			title += "  → paste"
		case "copy":
			title += "  → copy"
		}
		menu = append(menu, menuEntry{title, a.Key, "", func(m Model) (tea.Model, tea.Cmd) { return m.runAction(a) }})
	}
	pin := "Pin"
	if c.Pinned {
		pin = "Unpin"
	}
	menu = append(menu,
		menuEntry{"Toggle preview", m.keys.label("preview"), "preview", func(m Model) (tea.Model, tea.Cmd) { return m.togglePreview() }},
		menuEntry{pin, m.keys.label("pin"), "pin", func(m Model) (tea.Model, tea.Cmd) { return m.togglePin() }},
		menuEntry{"Delete", m.keys.label("delete"), "delete", func(m Model) (tea.Model, tea.Cmd) { return m.askDelete(), nil }},
	)
	m.menu = menu
	m.menuSel = 0
	return m
}

// updateMenu handles keys while the menu is open: j/k or the arrows
// move, enter or l runs, an entry's key runs it directly, esc/tab/←/h
// close.
func (m Model) updateMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k := msg.String(); k {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "tab", "left", "h":
		m.menu = nil
		return m, nil
	case "j", "down", "ctrl+n":
		m.menuSel = min(m.menuSel+1, len(m.menu)-1)
		return m, nil
	case "k", "up", "ctrl+p":
		m.menuSel = max(m.menuSel-1, 0)
		return m, nil
	case "enter", "l", "right":
		e := m.menu[m.menuSel]
		m.menu = nil
		return e.run(m)
	default:
		for _, e := range m.menu {
			if (e.cmd != "" && m.keys.normal[k] == e.cmd) || (e.cmd == "" && e.key != "" && e.key == k) {
				m.menu = nil
				return e.run(m)
			}
		}
	}
	return m, nil
}

// openURL opens a URL clip with the default browser (or whatever handles
// http links, such as a link router).
func (m Model) openURL(c store.Clip) (tea.Model, tea.Cmd) {
	u, err := url.Parse(strings.TrimSpace(c.Text))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		m.setStatus("not a web URL", true)
		return m, nil
	}
	return m.openWith("opened in browser", u.String())
}

// openWith runs macOS `open` with args in the background and reports
// done (or the error) in the status line.
func (m Model) openWith(done string, args ...string) (tea.Model, tea.Cmd) {
	return m, func() tea.Msg {
		out, err := exec.Command("open", args...).CombinedOutput()
		return actionDoneMsg{name: "open", out: firstLine(string(out)) + doneIfOK(err, done), err: err}
	}
}

func doneIfOK(err error, s string) string {
	if err != nil {
		return ""
	}
	return s
}

// menuView takes the list's place while the menu is open.
func (m Model) menuView() string {
	var b strings.Builder
	title := "  actions"
	if it, ok := m.list.SelectedItem().(clipItem); ok {
		title += " · " + it.label
	}
	b.WriteString(dimStyle.Render(truncateWidth(title, m.leftWidth())))
	w := m.leftWidth()
	for i, e := range m.menu {
		b.WriteString("\n")
		left := "  " + e.title
		right := e.key + " "
		pad := max(1, w-lipgloss.Width(left)-lipgloss.Width(right))
		line := truncateWidth(left, w-lipgloss.Width(right)-1) + strings.Repeat(" ", pad) + right
		if i == m.menuSel {
			b.WriteString(selectedStyle.Render(truncateWidth(line, w)))
		} else {
			b.WriteString(truncateWidth(left, w-lipgloss.Width(right)-1) + strings.Repeat(" ", pad) + dimStyle.Render(right))
		}
	}
	return b.String()
}

// menuHint is the footer while the menu is open.
func menuHint() string {
	return "l/↵ run  j/k move  h/esc back"
}

// capitalize upper-cases the first letter of a user action's name, so it
// matches the built-in entries ("Copy", "Pin") in the menu.
func capitalize(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
