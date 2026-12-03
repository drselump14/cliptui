package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// pasteLua runs inside Hammerspoon, which already holds the Accessibility
// permission that focusing other apps' windows and synthetic keystrokes
// need. orderedWindows is front to back, so the first standard window
// that isn't cliptui's own (the focused one) is the one the user was in
// before opening cliptui. Focus it, give it a beat to become key, ⌘V.
//
// (yabai's `window --focus recent` would be the obvious tool, but it
// reports "could not locate the most recently focused window" here.)
const pasteLua = `
local self = hs.window.focusedWindow()
local selfID = self and self:id()
for _, w in ipairs(hs.window.orderedWindows()) do
  if w:id() ~= selfID and w:isStandard() then
    w:focus()
    local deadline = hs.timer.secondsSinceEpoch() + 1
    while hs.window.focusedWindow() == nil or hs.window.focusedWindow():id() ~= w:id() do
      if hs.timer.secondsSinceEpoch() > deadline then return "error: focus did not move" end
      hs.timer.usleep(20000)
    end
    hs.timer.usleep(60000)
    hs.eventtap.keyStroke({"cmd"}, "v", 0)
    return "ok " .. w:application():name()
  end
end
return "error: no previous window"
`

// PasteToPrevious pastes the clipboard into the window the user was in
// before cliptui's own, Alfred-style. Call it after the TUI has exited.
func PasteToPrevious() error {
	out, err := output("hs", "-c", pasteLua)
	if err != nil {
		return fmt.Errorf("hammerspoon (hs CLI, needs hs.ipc): %w", err)
	}
	// hs prints "-- Loading extension" chatter before the return value.
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "ok") {
		return fmt.Errorf("hammerspoon: %s", last)
	}
	return nil
}

// output runs a helper with a timeout, so a hung one can't keep cliptui
// (and its window) alive, resolving it from Homebrew even under a
// minimal PATH.
func output(name string, args ...string) ([]byte, error) {
	path := name
	if p, err := exec.LookPath(name); err == nil {
		path = p
	} else {
		for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
			if _, err := os.Stat(dir + "/" + name); err == nil {
				path = dir + "/" + name
				break
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, path, args...).Output()
}
