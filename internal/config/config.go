// Package config loads cliptui's user-facing settings: how long history is
// kept, the
// popup window, the custom actions (the Alfred-style "run a command on
// this clip" part), and the rules that decide how clips are shown.
package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// Default yabai grids for the `tui clip` popup window (rows:cols:x:y:w:h):
// compact when the preview is hidden, bigger when it's shown. The compact
// one should match the cliptui rule in yabairc, which sizes the window
// when it opens.
const (
	DefaultWindowGrid  = "96:20:9:42:2:11"
	DefaultPreviewGrid = "96:40:16:41:8:13"
	// DefaultPopupOpacity is the popup's kitty background opacity; kitty
	// blurs what shows through (background_blur in kitty.conf).
	DefaultPopupOpacity = 0.8
	// DefaultPanelFontSize is the macOS panel's text size in points; the
	// rows and the panel itself scale with it.
	DefaultPanelFontSize = 15
	// The panel's (and its preview's) background: a dark tint at this
	// opacity over a blur of this radius.
	DefaultPanelOpacity      = 0.7
	DefaultPanelBlur         = 20
	DefaultPanelPreviewWidth = 800
	DefaultPanelRowGap       = 4
)

// Action is one user-defined command, run against the selected clip:
// bound to Key in the TUI and the panel, and listed in the panel's
// actions menu (tab). Cmd runs through `sh -c` with {{text}} (text
// content, shell-quoted) and {{file}} (image path, for image clips)
// substituted in first.
type Action struct {
	Key  string `toml:"key" json:"key"` // optional: a menu-only action has none
	Name string `toml:"name" json:"name"`
	Cmd  string `toml:"cmd" json:"cmd"`
	When string `toml:"when" json:"when"` // "text", "image", or "" for any
	// Rule limits the action to clips that a rule of this name matched
	// (see Rule), e.g. "url" for an "open in browser" action.
	Rule string `toml:"rule" json:"rule"`
	// Output says what to do with the command's stdout: "status" (the
	// default) shows its first line; "copy" puts it on the clipboard and
	// closes; "paste" does that and pastes it into the app you came from.
	Output string `toml:"output" json:"output"`
	Quit   bool   `toml:"quit" json:"quit"` // close cliptui after running
}

// Rule classifies clips: the first rule whose Kind and Match fit a clip
// decides how it's shown. Mask hides the text in the list and preview
// (copying and pasting still use the full text); Preview "html" renders
// the text, or PreviewCmd's output, as a web page in the panel; and
// PreviewCmd, when set, is run (like an action's cmd) to produce the
// preview instead of the clip itself: a fetcher for a URL, OCR for an
// image, and so on.
type Rule struct {
	Name       string `toml:"name" json:"name"`
	Kind       string `toml:"kind" json:"kind"`   // "text", "image", or "" for any
	Match      string `toml:"match" json:"match"` // Go regexp on the text; "" matches all
	Mask       bool   `toml:"mask" json:"mask"`
	Preview    string `toml:"preview" json:"preview"` // "text" (default) or "html"
	PreviewCmd string `toml:"preview_cmd" json:"preview_cmd"`
	// OnCopy runs (through sh -c, in the daemon) when a clip this rule
	// matches is copied for the first time: the text on stdin, the clip
	// in $CLIPTUI_ID etc. Its stdout, if any, replaces the clipboard.
	OnCopy string `toml:"on_copy" json:"on_copy"`
}

type Config struct {
	// KeepText / KeepImages: how long unpinned clips of each kind are
	// kept ("3 months", "7 days", "forever", "off"; see Retention).
	KeepText   string `toml:"keep_text" json:"keep_text"`
	KeepImages string `toml:"keep_images" json:"keep_images"`
	// HistoryKeep optionally caps the number of unpinned clips on top of
	// that (0, the default: no cap).
	HistoryKeep int    `toml:"history_keep" json:"history_keep"`
	WindowGrid  string `toml:"window_grid" json:"window_grid"`   // popup size, preview hidden
	PreviewGrid string `toml:"preview_grid" json:"preview_grid"` // popup size, preview shown
	// PopupOpacity is the popup's background opacity (1 = opaque).
	PopupOpacity float64 `toml:"popup_opacity" json:"popup_opacity"`
	// PanelFontSize is the macOS panel's text size (points).
	PanelFontSize float64 `toml:"panel_font_size" json:"panel_font_size"`
	// PanelOpacity is the panels' background tint opacity (1 = solid).
	PanelOpacity float64 `toml:"panel_opacity" json:"panel_opacity"`
	// PanelBlur is the blur radius behind the panels (0 = none).
	PanelBlur int `toml:"panel_blur" json:"panel_blur"`
	// PanelPreviewWidth is the preview panel's maximum width (points).
	PanelPreviewWidth int `toml:"panel_preview_width" json:"panel_preview_width"`
	// PanelRowGap is the space between rows in the panel (points). A
	// pointer so 0 (no gap) can be told apart from unset.
	PanelRowGap *int `toml:"panel_row_gap" json:"panel_row_gap"`
	// PreviewMode is where the terminal UI shows its preview:
	// "terminal" (default) is its own right-hand pane; "native" has the
	// macOS panel app draw it over that pane when it can.
	PreviewMode string   `toml:"preview_mode" json:"preview_mode"`
	Actions     []Action `toml:"actions" json:"actions"`
	Rules       []Rule   `toml:"rules" json:"rules"`
	// BuiltinRules adds cliptui's own rules (secret, html, url) after
	// yours. Yours come first, so a rule of yours with the same name or
	// an overlapping match wins. Default true.
	BuiltinRules *bool `toml:"builtin_rules" json:"builtin_rules"`
	// Env is extra environment for bundled scripts (`cliptui script
	// NAME`), their settings: e.g. CLIPTUI_S3_BUCKET for upload-s3. It
	// only fills in variables that aren't set already. Not sent to the
	// panel.
	Env map[string]string `toml:"env" json:"-"`
	// Keys rebinds the list's commands ([keys] in actions.toml; see
	// DefaultKeys). Bindings is the result over the defaults, what the TUI
	// uses and the panel gets (as "keys").
	Keys     map[string]KeyList  `toml:"keys" json:"-"`
	Bindings map[string][]string `toml:"-" json:"keys"`
}

// UseBuiltinRules reports whether the built-in rules apply.
func (c Config) UseBuiltinRules() bool { return c.BuiltinRules == nil || *c.BuiltinRules }

func dir() string {
	if d := os.Getenv("CLIPTUI_CONFIG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "cliptui")
}

func Path() string { return filepath.Join(dir(), "actions.toml") }

const example = `# cliptui settings. Actions are Alfred-style commands you run on a clip;
# rules decide how clips are shown. {{text}} is the clip's text
# (shell-quoted, so write it bare); {{file}} is the image's path.

# How long unpinned clips are kept (pinned ones always are), like Alfred:
# "24 hours", "7 days", "2 weeks", "3 months", "1 year", "forever", or
# "off" to not record that kind at all.
# keep_text   = "3 months"
# keep_images = "7 days"
# history_keep = 5000      # optional cap on the number of unpinned clips
# preview_mode = "terminal"  # or "native": the panel app draws the preview pane
# panel_font_size = 15     # macOS panel text size; the panel grows with it
# panel_opacity   = 0.7    # panel background: 1 = solid, lower = more see-through
# panel_blur      = 20     # blur radius behind the panels; 0 = none
# panel_preview_width = 800  # widest the preview panel gets
# panel_row_gap   = 4      # space between rows; 0 = none

# --- actions: a key in the list, and an entry in the panel's tab menu ---

# [[actions]]
# key  = "o"
# name = "open in browser"
# cmd  = "open {{text}}"
# rule = "url"              # only for clips the "url" rule matched

# [[actions]]
# name   = "paste as UPPERCASE"
# cmd    = "printf %s {{text}} | tr a-z A-Z"
# when   = "text"
# output = "paste"          # stdout replaces the clip: "status" | "copy" | "paste"

# [[actions]]
# key  = "O"
# name = "reveal image in Finder"
# cmd  = "open -R {{file}}"
# when = "image"

# --- rules: the first one that matches a clip applies ---
# Built in (after yours; builtin_rules = false turns them off):
#   secret  API keys, tokens, private keys, password-like strings: masked
#   html    text that is an HTML document or fragment: rendered as a page
#   url     a single http(s) URL: nothing special, but actions can use rule = "url"

# [[rules]]
# name  = "otp"
# match = '^\d{6}$'
# mask  = true              # shown as dots; enter still pastes the real text

# [[rules]]
# name        = "url"       # replaces the built-in url rule
# match       = '^https?://\S+$'
# preview     = "html"
# preview_cmd = "curl -sL --max-time 8 {{text}}"   # fetch the page for the preview

# [[rules]]
# name        = "ocr"
# kind        = "image"
# preview_cmd = "shortcuts run 'Extract Text' --input-path {{file}}"
#
# [[rules]]
# name    = "secret"   # a built-in's name, no match: uses its pattern
# on_copy = "~/.config/cliptui/scripts/save-to-1password.sh"   # run on new copies

# --- keys: rebind the list's commands (TUI and panel) ---
# Each entry replaces that command's keys; [] unbinds it. Keys look like
# "j", "G", "ctrl+]", "alt+x", "enter", "esc", "tab", "space", "pgdown".
# Commands and their defaults:
#   down j down ctrl+n ctrl+j · up k up ctrl+p ctrl+k
#   page_down ctrl+d pgdown · page_up ctrl+u ctrl+b pgup
#   top g home · bottom G end · paste enter · copy y · preview v ctrl+v
#   pin P · delete d · menu tab l right ctrl+f · search i / · open_url o
#   filter_text T · filter_image I · clear C · quit q esc ctrl+c
#   normal esc ctrl+] kj   (leave the filter; "kj" = k then j, quickly)
# While typing a filter only the keys that don't type text work (ctrl+…,
# enter, esc, arrows), for normal, paste, down, up, page_*, preview, quit.

# [keys]
# preview = ["v", "ctrl+v"]
# normal  = ["esc", "ctrl+]", "jk"]
`

// Load reads ~/.config/cliptui/actions.toml, writing a commented example
// there first if nothing exists yet. Bindings is always filled in, with
// the defaults where the file has a problem.
func Load() (Config, error) {
	cfg, err := load()
	b, kerr := ResolveKeys(cfg.Keys)
	cfg.Bindings = b
	if err == nil && kerr != nil {
		err = fmt.Errorf("%s: %w", Path(), kerr)
	}
	return cfg, err
}

func load() (Config, error) {
	cfg := Config{PanelFontSize: DefaultPanelFontSize, PanelOpacity: DefaultPanelOpacity, PanelBlur: DefaultPanelBlur, PanelPreviewWidth: DefaultPanelPreviewWidth, WindowGrid: DefaultWindowGrid, PreviewGrid: DefaultPreviewGrid, PopupOpacity: DefaultPopupOpacity}
	path := Path()

	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.MkdirAll(dir(), 0o755); err != nil {
			return cfg, err
		}
		if err := os.WriteFile(path, []byte(example), 0o644); err != nil {
			return cfg, err
		}
		return cfg, nil
	}

	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return cfg, fmt.Errorf("parse %s: %w", path, err)
	}
	if cfg.WindowGrid == "" {
		cfg.WindowGrid = DefaultWindowGrid
	}
	if cfg.PopupOpacity <= 0 || cfg.PopupOpacity > 1 {
		cfg.PopupOpacity = DefaultPopupOpacity
	}
	if cfg.PanelOpacity <= 0 || cfg.PanelOpacity > 1 {
		cfg.PanelOpacity = DefaultPanelOpacity
	}
	if cfg.PanelBlur < 0 || cfg.PanelBlur > 100 {
		cfg.PanelBlur = DefaultPanelBlur
	}
	if cfg.PanelRowGap == nil || *cfg.PanelRowGap < 0 || *cfg.PanelRowGap > 24 {
		g := DefaultPanelRowGap
		cfg.PanelRowGap = &g
	}
	if cfg.PanelPreviewWidth < 200 {
		cfg.PanelPreviewWidth = DefaultPanelPreviewWidth
	}
	if cfg.PanelFontSize < 9 || cfg.PanelFontSize > 32 {
		cfg.PanelFontSize = DefaultPanelFontSize
	}
	if cfg.PreviewGrid == "" {
		cfg.PreviewGrid = DefaultPreviewGrid
	}
	if cfg.HistoryKeep < 0 {
		cfg.HistoryKeep = 0
	}
	if _, err := cfg.Retention(); err != nil {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}
