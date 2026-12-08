// Package ui is cliptui's Bubble Tea front end: a filterable clip list on
// the left, a text or kitty-image preview on the right, and the keys that
// act on the selected clip (copy back, pin, delete, user actions).
package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.design/x/clipboard"

	"cliptui/internal/clipops"
	"cliptui/internal/config"
	"cliptui/internal/rules"
	"cliptui/internal/store"
	"cliptui/internal/wire"
)

// Palette and panel styles follow notif-tui: green header/selection bar,
// muted gray for secondary text, left-bordered detail panel.
var (
	titleStyle       = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#393939")).Background(lipgloss.Color("#B3CB74")).Padding(0, 1)
	selectedStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#393939")).Background(lipgloss.Color("#B3CB74")).Bold(true)
	dimStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	helpStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	errStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)
	statusStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("#B3CB74")).Bold(true)
	panelBorderStyle = lipgloss.NewStyle().BorderStyle(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("#6D7891")).BorderLeft(true).PaddingLeft(1)

	textKindStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#7AA2F7")).Bold(true)
	imageKindStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFD080")).Bold(true)
	pinStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFD080")).Bold(true)
)

const (
	headerRows = 1
	// maxRows is how many clips the list shows at once (fewer if the
	// window is too short); it scrolls a line at a time past that.
	maxRows = 10
	// listHeight is handed to bubbles/list so everything fits on one
	// "page": we draw the visible window of rows ourselves, because the
	// list's own pagination jumps a page at a time instead of scrolling.
	listHeight = 1 << 20
	footerRows = 1
	// previewTextCap bounds how much of a huge clip gets wrapped per frame;
	// nobody reads past the first screenful in a preview anyway.
	previewTextCap = 16 * 1024
)

// keyForce quits from the delete and clear prompts, whatever the keymap.
var keyForce = key.NewBinding(key.WithKeys("ctrl+c"))

type Model struct {
	ctx     context.Context
	st      *store.Store
	actions []config.Action
	grids   [2]string // yabai grid for the popup: [preview hidden, shown]
	popup   *popupWindow
	list    list.Model
	images  *imager

	width  int
	height int

	selectedID string // to notice when the selection moves
	paste      bool   // quit via enter: main pastes into the previous window
	preview    bool   // right-hand preview pane shown (off by default; p toggles)
	offset     int    // index of the first visible row (scroll position)
	status     string
	statusErr  bool
	confirmDel string // id of the clip a delete waits on y/d for; "" if none
	// confirmClear: C asked which span to clear; the next key answers.
	confirmClear bool
	// kind narrows the list to text (T) or image (I) clips; "" shows all.
	kind store.Kind

	menu    []menuEntry // the actions menu (tab), nil when closed
	menuSel int
	rich    richCache // rule previews (preview_cmd, HTML) by clip id

	previewMode string         // config preview_mode
	native      *nativePreview // the panel app's floating preview, when connected
	blurred     bool           // the terminal says another window or tab has focus

	keys     *keymap   // [keys] in actions.toml over the defaults
	seqFirst string    // while typing a filter: a key that may start a sequence (kj)...
	seqAt    time.Time // ...and when it was typed
}

// New builds the TUI over every clip currently in the store. cfgErr, if
// set, is shown in the status line rather than refusing to start: a typo
// in actions.toml shouldn't cost the user their clipboard history.
func New(ctx context.Context, st *store.Store, cfg config.Config, cfgErr error) (Model, error) {
	clips, err := st.List()
	if err != nil {
		return Model{}, err
	}

	rs, rulesErr := rules.New(cfg.Rules, cfg.UseBuiltinRules())
	activeRules = rs

	l := list.New(toItems(clips), delegate{}, 0, 0)
	l.SetShowTitle(false)
	l.SetShowHelp(false)
	l.SetStatusBarItemName("clip", "clips")
	// q/esc/ctrl+c are handled in Update so Esc can still clear a filter.
	l.DisableQuitKeybindings()
	keys := newKeymap(cfg.Bindings)
	l.KeyMap = listKeyMap(keys)

	m := Model{
		ctx:     ctx,
		st:      st,
		actions: cfg.Actions,
		grids:   [2]string{cfg.WindowGrid, cfg.PreviewGrid},
		popup:   &popupWindow{opacity: cfg.PopupOpacity},
		list:    l,
		images:  newImager(),
		rich:    richCache{},

		previewMode: cfg.PreviewMode,
		keys:        keys,
	}
	if cfgErr != nil {
		m.setStatus(cfgErr.Error(), true)
	} else if rulesErr != nil {
		m.setStatus(rulesErr.Error(), true)
	}
	if c, ok := m.selected(); ok {
		m.selectedID = c.ID
	}
	return m, nil
}

func (m Model) Init() tea.Cmd { return tea.Batch(m.popup.find(), connectNative(m.previewMode)) }

// nativeOn reports whether the preview goes to the panel app's floating
// panel instead of the right-hand pane.
func (m Model) nativeOn() bool { return m.native != nil && m.native.alive() }

// WantsPaste reports whether the user picked a clip with enter, so main
// should paste it into the previously focused window once the TUI is gone.
func (m Model) WantsPaste() bool { return m.paste }

type actionDoneMsg struct {
	name   string
	out    string
	err    error
	quit   bool
	output string // the action's output setting: "", "status", "copy" or "paste"
}

func (m *Model) setStatus(s string, isErr bool) {
	m.status = s
	m.statusErr = isErr
}

func (m Model) selected() (store.Clip, bool) {
	it, ok := m.list.SelectedItem().(clipItem)
	if !ok {
		return store.Clip{}, false
	}
	return it.clip, true
}

// leftWidth is the whole width while the preview is hidden, else it
// splits the screen 50:50: the list gets half, the preview (border and
// padding included) the other half.
func (m Model) leftWidth() int {
	if !m.preview {
		return m.width
	}
	return m.width / 2
}

func (m Model) paneHeight() int {
	return max(1, m.height-headerRows-footerRows)
}

// previewRect is the right pane's content area in cells, i.e. right of
// the list, its border (1 col) and padding (1 col), below the header and
// the one-line meta caption plus a blank line.
func (m Model) previewRect() rect {
	left := m.leftWidth() + 2
	top := headerRows + 2
	return rect{
		w: max(1, m.width-left),
		h: max(1, m.paneHeight()-2),
		l: left,
		t: top,
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.list.SetSize(m.leftWidth(), listHeight)
		m.afterListChange() // row count may have changed: re-clamp the scroll
		return m, m.previewCmd()

	case tea.BlurMsg:
		m.blurred = true
		if m.nativeOn() {
			m.native.hide()
		}
		return m, nil

	case tea.FocusMsg:
		m.blurred = false
		return m, m.previewCmd()

	case nativeReadyMsg:
		m.native = msg.n
		m.list.SetSize(m.leftWidth(), listHeight)
		return m, m.previewCmd()

	case richDoneMsg:
		res := msg.res
		m.rich[msg.id] = &res
		return m, nil

	case actionDoneMsg:
		switch {
		case msg.err != nil:
			detail := firstLine(msg.out)
			if detail == "" {
				detail = msg.err.Error()
			}
			m.setStatus(msg.name+": "+detail, true)
			return m, nil
		case msg.output == "copy" || msg.output == "paste":
			// The command's stdout becomes the clip: copy it, and for
			// "paste" have main paste it on the way out.
			if _, err := clipboard.Write(m.ctx, clipboard.FmtText, []byte(msg.out)); err != nil {
				m.setStatus(msg.name+": copy: "+err.Error(), true)
				return m, nil
			}
			m.paste = msg.output == "paste"
			return m, tea.Quit
		case msg.quit:
			return m, tea.Quit
		}
		ack := msg.name + ": done"
		if line := firstLine(msg.out); line != "" {
			ack = msg.name + ": " + line
		}
		m.setStatus(ack, false)
		return m, nil

	case tea.KeyMsg:
		// While the filter prompt is open keys type text, but for the
		// insert-mode commands on ctrl+…, enter, esc and the like.
		if m.list.FilterState() == list.Filtering {
			return m.updateFiltering(msg)
		}
		// A delete waiting for confirmation takes the next key: y or d
		// deletes, anything else (but ctrl+c, which quits) keeps the clip.
		if m.confirmDel != "" {
			if key.Matches(msg, keyForce) {
				return m, tea.Quit
			}
			id := m.confirmDel
			m.confirmDel = ""
			m.status = ""
			if k := msg.String(); k == "y" || k == "d" {
				if c, ok := m.selected(); ok && c.ID == id {
					return m.deleteSelected()
				}
			}
			m.setStatus("not deleted", false)
			return m, nil
		}
		// C waits for a span key (1..n, clearSpanFor); anything else cancels.
		if m.confirmClear {
			if key.Matches(msg, keyForce) {
				return m, tea.Quit
			}
			m.confirmClear = false
			m.status = ""
			if span, ok := clearSpanFor(msg.String()); ok {
				return m.clearSpan(span)
			}
			m.setStatus("not cleared", false)
			return m, nil
		}
		m.status = ""
		if m.menu != nil {
			return m.updateMenu(msg)
		}

		k := msg.String()
		switch m.keys.normal[k] {
		case "menu":
			return m.openMenu(), nil
		case "quit":
			// Esc with a filter applied belongs to the list (clears it);
			// the cursor stays on the clip it was on.
			if k == "esc" && m.list.FilterState() != list.Unfiltered {
				c, had := m.selected()
				m.list.ResetFilter()
				if had {
					for i, it := range m.list.Items() {
						if ci, ok := it.(clipItem); ok && ci.clip.ID == c.ID {
							m.list.Select(i)
							break
						}
					}
				}
				return m, m.afterListChange()
			}
			return m, tea.Quit
		case "paste":
			return m.copyBack(true)
		case "copy":
			return m.copyBack(false)
		case "preview":
			return m.togglePreview()
		case "down", "up", "page_down", "page_up", "top", "bottom":
			return m.move(m.keys.normal[k])
		case "search":
			return m.updateList(msg) // the list's Filter binding has the search keys
		case "pin":
			return m.togglePin()
		case "delete":
			return m.askDelete(), nil
		case "filter_text":
			return m.toggleKind(store.KindText)
		case "filter_image":
			return m.toggleKind(store.KindImage)
		case "clear":
			return m.askClear(), nil
		case "open_url":
			// A user action on the same key wins.
			if a, ok := m.actionFor(k); ok {
				return m.runAction(a)
			}
			if it, ok := m.list.SelectedItem().(clipItem); ok && it.rule.Name == "url" {
				return m.openURL(it.clip)
			}
			return m, nil
		}
		if a, ok := m.actionFor(k); ok {
			return m.runAction(a)
		}
	}
	return m.updateList(msg)
}

// updateFiltering handles a key while the filter prompt is open.
func (m Model) updateFiltering(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	// The second key of a sequence (normal = "kj"), typed quickly: the
	// first one went into the filter; take it out again, and leave.
	first := m.seqFirst
	m.seqFirst = ""
	if first != "" && m.keys.seqs[first+k] && time.Since(m.seqAt) < seqTimeout {
		v := []rune(m.list.FilterValue())
		if len(v) > 0 {
			v = v[:len(v)-1]
		}
		if len(v) == 0 {
			m.list.ResetFilter()
		} else {
			m.list.SetFilterText(string(v)) // filters now and applies it
		}
		return m, m.afterListChange()
	}
	switch c := m.keys.insert[k]; c {
	case "quit":
		return m, tea.Quit
	case "preview":
		return m.togglePreview()
	case "normal":
		return m.acceptFilter()
	case "menu":
		// The actions menu for the highlighted match, keeping the filter.
		nm, cmd := m.acceptFilter()
		return nm.(Model).openMenu(), cmd
	case "paste":
		// Pastes the highlighted match right away, instead of only
		// applying the filter (which needed a second enter).
		nm, cmd := m.acceptFilter()
		if m = nm.(Model); len(m.list.VisibleItems()) > 0 {
			return m.copyBack(true)
		}
		return m, cmd
	case "down", "up", "page_down", "page_up":
		// Apply the filter and move, so the first press already reaches
		// the next match.
		nm, cmd := m.acceptFilter()
		nm, cmd2 := nm.(Model).move(c)
		return nm, tea.Batch(cmd, cmd2)
	}
	if m.keys.starts[k] {
		m.seqFirst, m.seqAt = k, time.Now()
	}
	return m.updateList(msg)
}

// acceptFilter leaves the filter prompt, keeping the filter.
func (m Model) acceptFilter() (tea.Model, tea.Cmd) {
	return m.updateList(tea.KeyMsg{Type: tea.KeyTab}) // AcceptWhileFiltering, listKeyMap
}

// move runs a movement command.
func (m Model) move(cmd string) (tea.Model, tea.Cmd) {
	last := max(0, len(m.list.VisibleItems())-1)
	switch cmd {
	case "down":
		m.list.Select(min(m.list.Index()+1, last))
	case "up":
		m.list.Select(max(m.list.Index()-1, 0))
	case "page_down":
		m.list.Select(min(m.list.Index()+m.rows(), last))
	case "page_up":
		m.list.Select(max(0, m.list.Index()-m.rows()))
	case "top":
		m.list.Select(0)
	case "bottom":
		m.list.Select(last)
	}
	return m, m.afterListChange()
}

// listKeyMap leaves the list only its filter keys: search starts typing
// a filter, tab accepts it (acceptFilter), esc clears it. Moving and
// everything else is ours (Update), so [keys] decides them.
func listKeyMap(km *keymap) list.KeyMap {
	off := key.NewBinding(key.WithDisabled())
	l := list.DefaultKeyMap()
	l.CursorUp, l.CursorDown, l.PrevPage, l.NextPage, l.GoToStart, l.GoToEnd = off, off, off, off, off, off
	l.ShowFullHelp, l.CloseFullHelp, l.Quit, l.ForceQuit = off, off, off, off
	var search []string
	for _, k := range km.keys["search"] {
		search = append(search, teaKey(k))
	}
	l.Filter = key.NewBinding(key.WithKeys(search...))
	l.AcceptWhileFiltering = key.NewBinding(key.WithKeys("tab"))
	l.CancelWhileFiltering = key.NewBinding(key.WithKeys("esc"))
	l.ClearFilter = key.NewBinding(key.WithKeys("esc"))
	return l
}

// updateList forwards msg to the list, keeps the cursor in range, and
// refreshes the preview if the selection moved.
func (m Model) updateList(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, tea.Batch(cmd, m.afterListChange())
}

func (m *Model) afterListChange() tea.Cmd {
	n := len(m.list.VisibleItems())
	if n > 0 && m.list.Index() >= n {
		m.list.Select(n - 1)
	}
	// Scroll just enough to keep the cursor inside the visible rows.
	idx := m.list.Index()
	if idx < m.offset {
		m.offset = idx
	}
	if idx >= m.offset+m.rows() {
		m.offset = idx - m.rows() + 1
	}
	m.offset = max(0, min(m.offset, n-m.rows()))
	id := ""
	if c, ok := m.selected(); ok {
		id = c.ID
	}
	if id == m.selectedID {
		return nil
	}
	m.selectedID = id
	return m.previewCmd()
}

func (m Model) previewCmd() tea.Cmd {
	if m.width == 0 {
		return nil
	}
	if m.nativeOn() {
		xp, yp, ok := gridPixels()
		if it, sel := m.list.SelectedItem().(clipItem); sel && ok && m.preview && !m.blurred {
			// Cover the pane right of its divider: padding column through
			// the last column, header line to footer.
			left := m.leftWidth() + 1
			m.native.show(wire.FromClip(it.clip, activeRules), dock{
				Cols: m.width, Rows: m.height, XPixel: xp, YPixel: yp,
				Col: left, Row: headerRows, W: m.width - left, H: m.paneHeight(),
			})
		} else {
			m.native.hide()
		}
		return m.images.show("", m.previewRect(), m.width, m.height)
	}
	path := "" // clears any placed image
	if it, ok := m.list.SelectedItem().(clipItem); ok && m.preview &&
		it.clip.Kind == store.KindImage && !needsRich(it.rule, it.clip) {
		path = it.clip.ImagePath
	}
	return tea.Batch(m.images.show(path, m.previewRect(), m.width, m.height), m.richCmd())
}

// togglePreview shows or hides the preview pane (p).
func (m Model) togglePreview() (tea.Model, tea.Cmd) {
	m.preview = !m.preview
	m.list.SetSize(m.leftWidth(), listHeight)
	grid := m.grids[0]
	if m.preview {
		grid = m.grids[1]
	}
	// Resizing the window sends a WindowSizeMsg, which re-lays out and
	// re-places any image preview at the new size.
	return m, tea.Batch(m.previewCmd(), m.popup.resize(grid))
}

// copyBack puts the selected clip on the system clipboard and quits: the
// whole point of the tool. With paste set, main then pastes it into the
// window the user came from (Alfred's default). The daemon sees the copy
// and bumps the clip back to the top of the history.
func (m Model) copyBack(paste bool) (tea.Model, tea.Cmd) {
	c, ok := m.selected()
	if !ok {
		return m, nil
	}
	format := clipboard.FmtText
	data := []byte(c.Text)
	if c.Kind == store.KindImage {
		b, err := os.ReadFile(c.ImagePath)
		if err != nil {
			m.setStatus("read image: "+err.Error(), true)
			return m, nil
		}
		format, data = clipboard.FmtImage, b
	}
	if _, err := clipboard.Write(m.ctx, format, data); err != nil {
		m.setStatus("copy: "+err.Error(), true)
		return m, nil
	}
	m.paste = paste
	return m, tea.Quit
}

func (m Model) togglePin() (tea.Model, tea.Cmd) {
	c, ok := m.selected()
	if !ok {
		return m, nil
	}
	if _, err := clipops.TogglePin(m.st, c.ID); err != nil {
		m.setStatus("pin: "+err.Error(), true)
		return m, nil
	}

	clips, err := m.st.List()
	if err != nil {
		m.setStatus("reload: "+err.Error(), true)
		return m, nil
	}
	items := m.kindItems(clips)
	cmd := m.list.SetItems(items)
	// Pinning doesn't reorder (the list is newest first), but follow the
	// clip by id anyway in case the list changed underneath. Filtered,
	// SetItems re-runs the filter asynchronously and rank order doesn't
	// depend on pins, so the cursor index already points at it.
	if m.list.FilterState() == list.Unfiltered {
		for i, it := range items {
			if it.(clipItem).clip.ID == c.ID {
				m.list.Select(i)
				break
			}
		}
	}
	if c.Pinned {
		m.setStatus("unpinned", false)
	} else {
		m.setStatus("pinned", false)
	}
	return m, tea.Batch(cmd, m.afterListChange())
}

// askDelete asks before deleting the selected clip; the next key answers.
func (m Model) askDelete() Model {
	it, ok := m.list.SelectedItem().(clipItem)
	if !ok {
		return m
	}
	m.menu = nil
	m.confirmDel = it.clip.ID
	label := it.label
	if r := []rune(label); len(r) > 40 {
		label = string(r[:40]) + "…"
	}
	m.setStatus(fmt.Sprintf("delete %q? y or d yes, any other key no", label), true)
	return m
}

func (m Model) deleteSelected() (tea.Model, tea.Cmd) {
	c, ok := m.selected()
	if !ok {
		return m, nil
	}
	if err := clipops.Delete(m.st, c); err != nil {
		m.setStatus("delete: "+err.Error(), true)
		return m, nil
	}

	all := m.list.Items()
	keep := make([]list.Item, 0, len(all))
	for _, it := range all {
		if ci, ok := it.(clipItem); ok && ci.clip.ID == c.ID {
			continue
		}
		keep = append(keep, it)
	}
	// The cursor index stays put, so it lands on the next clip; when the
	// last row was deleted afterListChange clamps it back onto the list.
	cmd := m.list.SetItems(keep)
	m.setStatus("deleted", false)
	return m, tea.Batch(cmd, m.afterListChange())
}

// kindItems is clips as list items, narrowed to the T/I kind filter.
func (m Model) kindItems(clips []store.Clip) []list.Item {
	if m.kind != "" {
		kept := clips[:0:0]
		for _, c := range clips {
			if c.Kind == m.kind {
				kept = append(kept, c)
			}
		}
		clips = kept
	}
	return toItems(clips)
}

// reload re-reads the store into the list (kind filter applied) with the
// cursor back at the top.
func (m Model) reload() (Model, tea.Cmd) {
	clips, err := m.st.List()
	if err != nil {
		m.setStatus("reload: "+err.Error(), true)
		return m, nil
	}
	cmd := m.list.SetItems(m.kindItems(clips))
	m.list.Select(0)
	m.offset = 0
	return m, tea.Batch(cmd, m.afterListChange())
}

// toggleKind shows only k clips (T text, I images); the same key again
// shows everything.
func (m Model) toggleKind(k store.Kind) (tea.Model, tea.Cmd) {
	if m.kind == k {
		m.kind = ""
	} else {
		m.kind = k
	}
	m, cmd := m.reload()
	if m.status == "" {
		m.setStatus("showing "+kindLabel(m.kind), false)
	}
	return m, cmd
}

func kindLabel(k store.Kind) string {
	switch k {
	case store.KindText:
		return "text clips"
	case store.KindImage:
		return "images"
	}
	return "all clips"
}

// askClear asks how far back to clear; the next key answers (clearSpanFor).
// The footer shows the prompt while confirmClear is set (clearPromptView).
func (m Model) askClear() Model {
	m.menu = nil
	m.confirmClear = true
	m.status = ""
	return m
}

var (
	dangerStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#E55B55")).Bold(true)
	dangerKeyStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#9E3B37")).Bold(true).Padding(0, 1)
)

// clearPromptView is the footer while C waits for a span: keycaps in the
// danger color, like the panel's clear prompt.
func (m Model) clearPromptView() string {
	parts := []string{dangerStyle.Render("Clear last")}
	for i, span := range clipops.ClearSpans {
		parts = append(parts, dangerKeyStyle.Render(fmt.Sprint(i+1))+" "+span)
	}
	parts = append(parts, helpStyle.Render("· pinned stay · other key cancels"))
	return lipgloss.NewStyle().MaxWidth(m.width).Render(strings.Join(parts, "  "))
}

// clearSpanFor maps the key pressed at the clear prompt to a span:
// 1..n for clipops.ClearSpans in order.
func clearSpanFor(k string) (string, bool) {
	for i, span := range clipops.ClearSpans {
		if k == fmt.Sprint(i+1) {
			return span, true
		}
	}
	return "", false
}

func (m Model) clearSpan(span string) (tea.Model, tea.Cmd) {
	since, err := clipops.ClearCutoff(span, time.Now())
	if err != nil {
		m.setStatus(err.Error(), true)
		return m, nil
	}
	n, err := clipops.ClearSince(m.st, since)
	if err != nil {
		m.setStatus("clear: "+err.Error(), true)
		return m, nil
	}
	m, cmd := m.reload()
	what := "the last " + span
	m.setStatus(fmt.Sprintf("cleared %d clip%s (%s)", n, map[bool]string{true: "", false: "s"}[n == 1], what), false)
	return m, cmd
}

func (m Model) actionFor(k string) (config.Action, bool) {
	return clipops.FindAction(m.actions, k)
}

// runAction runs a user action from actions.toml against the selected
// clip. It runs non-interactively with output captured (the TUI owns the
// terminal), and reports the first line of output in the status line.
func (m Model) runAction(a config.Action) (tea.Model, tea.Cmd) {
	c, ok := m.selected()
	if !ok {
		return m, nil
	}
	r, _ := activeRules.Match(c)
	cmd, err := clipops.ActionCmd(a, c, r.Name)
	if err != nil {
		m.setStatus(err.Error(), true)
		return m, nil
	}
	name := clipops.ActionName(a)
	m.setStatus(name+": running…", false)
	quit, output := a.Quit, a.Output
	return m, func() tea.Msg {
		if output == "copy" || output == "paste" {
			// Only stdout is the new clip; stderr explains a failure.
			out, err := cmd.Output()
			if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
				out = ee.Stderr
			}
			return actionDoneMsg{name: name, out: string(out), err: err, quit: quit, output: output}
		}
		out, err := cmd.CombinedOutput()
		return actionDoneMsg{name: name, out: string(out), err: err, quit: quit, output: output}
	}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

func (m Model) View() string {
	if m.width == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render("cliptui"))
	b.WriteString("\n")

	h := m.paneHeight()
	body := m.listView()
	if m.menu != nil {
		body = m.menuView()
	}
	left := lipgloss.NewStyle().Width(m.leftWidth()).Height(h).MaxHeight(h).Render(body)
	if m.preview {
		// With the native preview the pane stays blank: the panel app
		// lays its preview over it.
		pane := ""
		if !m.nativeOn() {
			pane = m.previewView()
		}
		right := panelBorderStyle.Render(padToHeight(pane, h))
		left = lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	}
	b.WriteString(left)
	b.WriteString("\n")
	b.WriteString(m.footerView())
	return b.String()
}

func (m Model) previewView() string {
	r := m.previewRect()
	c, ok := m.selected()
	if !ok {
		msg := "No clips yet. Is the daemon running? (cliptui serve)"
		if m.list.FilterState() != list.Unfiltered {
			msg = "No matches."
		}
		return lipgloss.NewStyle().Width(r.w).Render(dimStyle.Render(msg))
	}

	meta := fmt.Sprintf("%s · copied %d× · %s", c.Kind, c.CopyCount, c.UpdatedAt.Local().Format("Mon Jan 02 15:04"))
	if c.Pinned {
		meta = "pinned · " + meta
	}
	if it, ok := m.list.SelectedItem().(clipItem); ok && it.rule.Name != "" {
		meta += " · " + it.rule.Name
		if needsRich(it.rule, c) {
			res := m.rich[c.ID]
			if res != nil && res.note != "" && res.state == richDone {
				meta += " · " + res.note
			}
			header := dimStyle.Render(truncateWidth(meta, r.w))
			switch {
			case res == nil || res.state == richLoading:
				return header + "\n\n" + dimStyle.Render("fetching preview…")
			case res.state == richFailed:
				return header + "\n\n" + lipgloss.NewStyle().Width(r.w).Render(errStyle.Render(res.text))
			}
			return header + "\n\n" + lipgloss.NewStyle().Width(r.w).Render(capText(res.text))
		}
	}
	header := dimStyle.Render(truncateWidth(meta, r.w))

	if c.Kind == store.KindImage {
		if !m.images.enabled {
			return header + "\n\n" + lipgloss.NewStyle().Width(r.w).Render(c.ImagePath+"\n\n"+
				dimStyle.Render("(inline image preview needs a plain kitty window, not tmux)"))
		}
		// The image itself is drawn by kitten icat over this blank area.
		return header
	}

	if it, ok := m.list.SelectedItem().(clipItem); ok && it.rule.Mask {
		return header + "\n\n" + lipgloss.NewStyle().Width(r.w).Render(it.label+"\n\n"+
			dimStyle.Render("Hidden by the "+it.rule.Name+" rule. enter and y still use the full text."))
	}

	return header + "\n\n" + lipgloss.NewStyle().Width(r.w).Render(capText(c.Text))
}

// capText bounds a preview's text (nobody reads past the first screenful)
// and expands tabs, which render at unpredictable widths, so wrapping
// stays exact.
func capText(text string) string {
	if len(text) > previewTextCap {
		text = text[:previewTextCap]
		for !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
	}
	return strings.ReplaceAll(text, "\t", "    ")
}

// rows is how many clips fit: maxRows, or fewer in a short window
// (header, count line and footer take the other three lines).
func (m Model) rows() int {
	return max(1, min(maxRows, m.height-headerRows-footerRows-1))
}

// listView is the filter/count line plus the rows()-high window of
// rows starting at m.offset, drawn with the list's own delegate.
func (m Model) listView() string {
	var b strings.Builder
	items := m.list.VisibleItems()
	b.WriteString(m.listStatus(len(items)))

	if len(items) == 0 {
		msg := "No clips yet. Is the daemon running? (cliptui serve)"
		if m.list.FilterState() != list.Unfiltered {
			msg = "No matches."
		}
		b.WriteString("\n" + dimStyle.Render("  "+msg))
		return b.String()
	}
	end := min(len(items), m.offset+m.rows())
	for i := m.offset; i < end; i++ {
		b.WriteString("\n")
		delegate{}.Render(&b, m.list, i, items[i])
	}
	return b.String()
}

// listStatus is the line above the rows: the filter prompt while typing,
// otherwise the count (and the active filter, and the scroll position
// once there's more than fits).
func (m Model) listStatus(n int) string {
	if m.list.FilterState() == list.Filtering {
		return m.list.FilterInput.View()
	}
	noun := "clips"
	if n == 1 {
		noun = "clip"
	}
	if m.kind != "" {
		noun = kindLabel(m.kind)
		if n == 1 {
			noun = strings.TrimSuffix(noun, "s")
		}
	}
	line := fmt.Sprintf("  %d %s", n, noun)
	if m.list.FilterState() == list.FilterApplied {
		line = fmt.Sprintf("  “%s” %d of %d", m.list.FilterValue(), n, len(m.list.Items()))
	}
	if n > m.rows() {
		line += fmt.Sprintf("  ·  %d–%d", m.offset+1, min(n, m.offset+m.rows()))
	}
	return dimStyle.Render(truncateWidth(line, m.leftWidth()))
}

func (m Model) footerView() string {
	if m.confirmClear {
		return m.clearPromptView()
	}
	if m.status != "" {
		st := statusStyle
		if m.statusErr {
			st = errStyle
		}
		return st.Render(truncateWidth(m.status, m.width))
	}
	if m.menu != nil {
		return helpStyle.Render(truncateWidth(menuHint(), m.width))
	}
	var hints string
	for _, h := range [][2]string{{"paste", "paste"}, {"menu", "actions"}, {"copy", "copy"}, {"search", "find"},
		{"preview", "view"}, {"pin", "pin"}, {"delete", "del"}, {"filter_text", "text"}, {"filter_image", "img"},
		{"clear", "clear"}, {"quit", "quit"}} {
		if l := m.keys.label(h[0]); l != "" {
			hints += "  " + l + " " + h[1]
		}
	}
	hints = strings.TrimPrefix(hints, "  ")
	for _, a := range m.actions {
		if a.Key != "" { // menu-only actions are in the actions menu
			hints += fmt.Sprintf("  %s %s", a.Key, clipops.ActionName(a))
		}
	}
	return helpStyle.Render(truncateWidth(hints, m.width))
}

// padToHeight pins a rendered block to exactly n lines (padding with blanks
// or truncating), so the preview's border always spans the full pane.
func padToHeight(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	for len(lines) < n {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// Cleanup erases any image still placed in the terminal. main calls it
// after the program exits, whichever way it exits.
func Cleanup() {
	closeNative()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, kittenPath(), "icat", "--clear", "--stdin=no", "--passthrough=none")
	cmd.Stdout = os.Stdout
	_ = cmd.Run()
}
