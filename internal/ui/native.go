package ui

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/sys/unix"

	"cliptui/internal/paths"
	"cliptui/internal/wire"
)

// Native preview: instead of splitting the terminal, the TUI asks the
// macOS panel app (mac/) to show its floating preview panel beside the
// kitty window cliptui runs in. They talk over a unix socket, one JSON
// object per line:
//
//	{"op":"show","window":<kitty's OS window id>,"clip":{...wire.Clip},"dock":{...}}
//	{"op":"hide"}
//
// dock says where the TUI's (blank) preview pane is in the terminal
// grid, and how big the grid is in pixels, so the app can lay its
// native preview exactly over that pane: it looks like part of the
// kitty window and moves with it. The app hides it whenever the window
// is gone or its app isn't frontmost. Only the newest request
// matters, so a burst of j/k sends just the latest selection.

const panelBundleID = "com.dr_selump14.cliptui.panel"

type nativePreview struct {
	conn   net.Conn
	window int64

	mu      sync.Mutex
	pending []byte        // newest message not yet written
	wake    chan struct{} // cap 1: a message is pending
	dead    bool
}

// activeNative is the live connection, for Cleanup to hide the preview
// however cliptui exits.
var (
	activeNativeMu sync.Mutex
	activeNative   *nativePreview
)

type nativeReadyMsg struct{ n *nativePreview }

// nativeUsable: the floating preview needs a kitty OS window to sit
// beside (and kitty's remote control to find it), on this Mac: not
// inside tmux (the window would be tmux's client, maybe elsewhere) and
// not over SSH.
func nativeUsable(mode string) bool {
	if mode != "native" { // opt-in; the terminal pane is the default
		return false
	}
	for _, v := range []string{"TMUX", "SSH_CONNECTION", "SSH_TTY"} {
		if os.Getenv(v) != "" {
			return false
		}
	}
	return os.Getenv("KITTY_WINDOW_ID") != "" && os.Getenv("KITTY_LISTEN_ON") != ""
}

// connectNative finds the kitty OS window and connects to the panel app,
// launching it (by bundle id, in the background) if it isn't running.
// It yields a nativeReadyMsg, or nil to stay with the terminal preview.
func connectNative(mode string) tea.Cmd {
	if !nativeUsable(mode) {
		return nil
	}
	return func() tea.Msg {
		out, err := output(kittenPath(), "@", "ls", "--match", "id:"+os.Getenv("KITTY_WINDOW_ID"))
		if err != nil {
			return nil
		}
		var osWins []struct {
			PlatformWindowID int64 `json:"platform_window_id"`
		}
		if json.Unmarshal(out, &osWins) != nil || len(osWins) != 1 || osWins[0].PlatformWindowID == 0 {
			return nil
		}
		sock := paths.PreviewSocket()
		dial := func() net.Conn {
			c, err := net.DialTimeout("unix", sock, 300*time.Millisecond)
			if err != nil {
				return nil
			}
			return c
		}
		conn := dial()
		if conn == nil {
			if exec.Command("open", "-g", "-b", panelBundleID).Run() != nil {
				return nil
			}
			for deadline := time.Now().Add(3 * time.Second); conn == nil && time.Now().Before(deadline); {
				time.Sleep(100 * time.Millisecond)
				conn = dial()
			}
			if conn == nil {
				return nil
			}
		}
		n := &nativePreview{conn: conn, window: osWins[0].PlatformWindowID, wake: make(chan struct{}, 1)}
		go n.writer()
		activeNativeMu.Lock()
		activeNative = n
		activeNativeMu.Unlock()
		return nativeReadyMsg{n}
	}
}

func (n *nativePreview) writer() {
	for range n.wake {
		n.mu.Lock()
		b := n.pending
		n.pending = nil
		n.mu.Unlock()
		if b == nil {
			continue
		}
		_ = n.conn.SetWriteDeadline(time.Now().Add(time.Second))
		if _, err := n.conn.Write(b); err != nil {
			n.mu.Lock()
			n.dead = true
			n.mu.Unlock()
			return
		}
	}
}

// post replaces any unsent message with v.
func (n *nativePreview) post(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	n.mu.Lock()
	if n.dead {
		n.mu.Unlock()
		return
	}
	n.pending = append(b, '\n')
	n.mu.Unlock()
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

func (n *nativePreview) alive() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return !n.dead
}

// dock is the preview pane's place in the terminal: the grid's size in
// cells and pixels (TIOCGWINSZ), and the pane's cells within it.
type dock struct {
	Cols   int `json:"cols"`
	Rows   int `json:"rows"`
	XPixel int `json:"xpixel"`
	YPixel int `json:"ypixel"`
	Col    int `json:"col"`
	Row    int `json:"row"`
	W      int `json:"w"`
	H      int `json:"h"`
}

func (n *nativePreview) show(c wire.Clip, d dock) {
	n.post(map[string]any{"op": "show", "window": n.window, "clip": c, "dock": d})
}

// gridPixels is the terminal's size in pixels, or ok false if the
// terminal doesn't say (then the app can't dock the preview).
func gridPixels() (x, y int, ok bool) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Xpixel == 0 || ws.Ypixel == 0 {
		return 0, 0, false
	}
	return int(ws.Xpixel), int(ws.Ypixel), true
}

func (n *nativePreview) hide() { n.post(map[string]string{"op": "hide"}) }

// closeNative hides the preview and closes the connection, waiting
// briefly for the hide to go out.
func closeNative() {
	activeNativeMu.Lock()
	n := activeNative
	activeNative = nil
	activeNativeMu.Unlock()
	if n == nil {
		return
	}
	n.mu.Lock()
	dead := n.dead
	n.mu.Unlock()
	if !dead {
		_ = n.conn.SetWriteDeadline(time.Now().Add(300 * time.Millisecond))
		_, _ = n.conn.Write([]byte(`{"op":"hide"}` + "\n"))
	}
	n.conn.Close()
}
