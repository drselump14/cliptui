package ui

import (
	"encoding/json"
	"os"
	"strconv"
	"sync/atomic"

	tea "github.com/charmbracelet/bubbletea"
)

// popupWindow resizes cliptui's own window when the preview is toggled,
// but only when cliptui runs as the `tui clip` popup: a kitty OS window
// titled "clip" ("tui-clip" from tui), the same thing the yabairc rule matches. Run from an
// ordinary terminal, it never touches that terminal's window.
type popupWindow struct {
	id      atomic.Int64 // yabai/OS window id; 0 = not a popup, don't resize
	opacity float64      // kitty background opacity for the popup
}

// find looks up the OS window cliptui runs in: kitty tells us which OS
// window holds our kitty window ($KITTY_WINDOW_ID), yabai its title. If
// it's the popup, it also makes the window's background translucent
// (kitty blurs what shows through, per background_blur in kitty.conf).
// This used to be a yabai window_created signal, but that raced kitty:
// the signal sometimes fired before kitty had registered the window.
func (p *popupWindow) find() tea.Cmd {
	kid := os.Getenv("KITTY_WINDOW_ID")
	if kid == "" || os.Getenv("KITTY_LISTEN_ON") == "" {
		return nil
	}
	return func() tea.Msg {
		out, err := output(kittenPath(), "@", "ls", "--match", "id:"+kid)
		if err != nil {
			return nil
		}
		var osWins []struct {
			PlatformWindowID int64 `json:"platform_window_id"`
		}
		if json.Unmarshal(out, &osWins) != nil || len(osWins) != 1 {
			return nil
		}
		wid := osWins[0].PlatformWindowID

		out, err = output("yabai", "-m", "query", "--windows", "--window", strconv.FormatInt(wid, 10))
		if err != nil {
			return nil
		}
		var w struct {
			Title string `json:"title"`
		}
		if json.Unmarshal(out, &w) != nil || (w.Title != "clip" && w.Title != "tui-clip") {
			return nil
		}
		p.id.Store(wid)
		if p.opacity > 0 && p.opacity < 1 {
			_, _ = output(kittenPath(), "@", "set-background-opacity", "--match", "id:"+kid,
				strconv.FormatFloat(p.opacity, 'f', 2, 64))
		}
		return nil
	}
}

// resize puts the popup on a yabai grid (rows:cols:x:y:w:h).
func (p *popupWindow) resize(grid string) tea.Cmd {
	return func() tea.Msg {
		if id := p.id.Load(); id != 0 && grid != "" {
			_, _ = output("yabai", "-m", "window", strconv.FormatInt(id, 10), "--grid", grid)
		}
		return nil
	}
}
