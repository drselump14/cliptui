# cliptui

Alfred-style clipboard history for macOS, as a terminal app. A small
daemon records every text and image you copy; the TUI lets you find an old
clip with vim keys and fuzzy filter, preview it (images render inline in
kitty), and copy it back to the clipboard.

```
cliptui          open the picker in the terminal
cliptui serve    watch the clipboard and record history (launchd runs this)
```

There's also a native macOS panel (`mac/`, see below): a floating,
blurred, Alfred-like window over whatever you're doing. It shows the same
history with the same keys and calls the `cliptui` binary for its data.

Things it deliberately skips:

- **Passwords.** Copies that password managers mark as concealed/transient
  (the nspasteboard.org convention) are never stored. For anything else,
  use [secure copy](#secure-copy).
- **Duplicates.** Copying something that's already in history moves it
  back to the top and bumps its copy count; no second row.

## Install

```sh
cd ~/repos/my-project/cliptui
go build -o cliptui .
install -m 755 cliptui ~/.local/bin/cliptui   # what the `tui` launcher runs
```

There are two copies of the binary: the repo build
(`~/repos/my-project/cliptui/cliptui`), which the launchd agent runs, and
`~/.local/bin/cliptui`, which the `tui` launcher runs. After rebuilding,
reinstall and restart the agent (see below) so they match.

The picker is registered in `~/.config/tui/apps.toml` as `clip`, so
`tui clip` opens it in its own kitty window. No global hotkey is bound;
add one in your hotkey config if you want it.

yabai sizes that window. The rule lives in `contrib/yabai/cliptui.sh`;
yabairc sources every `*.sh` in `~/.config/yabai/yabairc.d/`, so link it
there:

```sh
mkdir -p ~/.config/yabai/yabairc.d
ln -sfn "$PWD/contrib/yabai/cliptui.sh" ~/.config/yabai/yabairc.d/
```

with this in yabairc, before `yabai -m rule --apply`:

```sh
for f in "$HOME/.config/yabai/yabairc.d/"*.sh; do
  [ -r "$f" ] && . "$f"
done
```

## macOS panel

`mac/` is a small SwiftUI app, "Cliptui Panel". It's a floating,
see-through, blurred panel that doesn't take focus from the app you're
in. It centers on the screen with the mouse and shows 10 clips. `v`
opens the preview in a second panel beside it, on whichever side has
room. Images get a panel shaped like the image.

Its look is set in `actions.toml`, and the panel rereads it each time it
opens:

```toml
panel_font_size     = 15    # text size; the panel scales with it
panel_opacity       = 0.7   # background tint: 1 = solid, lower = more see-through
panel_blur          = 20    # blur radius behind both panels; 0 = none
panel_preview_width = 800   # widest the preview panel gets
```

The blur is the window-server background blur that kitty's
`background_blur` uses. It's a private macOS API, looked up at runtime;
if a macOS update removes it, the panels are just unblurred.
It reads and changes history by running `cliptui list` / `pin` /
`delete` / `config` / `run-action`, so the Go binary stays the only thing
that touches the database.

```sh
cd ~/repos/my-project/cliptui
go build -o cliptui . && install -m 755 cliptui ~/.local/bin/cliptui
mac/build.sh          # -> mac/build/Cliptui Panel.app (needs Xcode CLT, macOS 14+)
```

The panel runs `~/.local/bin/cliptui` (or `$CLIPTUI_BIN`), so reinstall
that after changing the Go side.

**Hotkey.** None is bound; bind this in your hotkey tool:

```sh
"$HOME/repos/my-project/cliptui/mac/build/Cliptui Panel.app/Contents/MacOS/cliptui-panel" --toggle
```

The first press starts the panel (it stays running in the background, no
Dock icon); later presses toggle it. It also hides on `esc` and when you
click elsewhere.

**Keeping it warm (optional).** To have it running from login, so the
first press is instant, there's an agent in `contrib/` (not loaded):

```sh
cp contrib/com.dr_selump14.cliptui.panel.plist ~/Library/LaunchAgents/
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.dr_selump14.cliptui.panel.plist
# after mac/build.sh:
launchctl kickstart -k gui/$(id -u)/com.dr_selump14.cliptui.panel
```

**Paste.** `enter` puts the clip on the clipboard, hides the panel, and
sends ⌘V to the app you were in. Sending ⌘V needs the Accessibility
permission. The panel uses it directly when it has it. That happens when
the process that launched it has the permission (a terminal or your
hotkey tool usually does), or when you add "Cliptui Panel" under System
Settings → Privacy & Security → Accessibility. Otherwise it asks
Hammerspoon (`hs`) to send the keystroke. The build is ad-hoc signed, so
macOS may forget that grant after a rebuild; remove the entry and add it
again.

Pasting multi-line text or text with tabs into kitty pops up kitty's own
"Allow paste?" dialog (its `paste_actions` setting), not the panel's.

Panel keys are the TUI's (table below), plus `esc` closes and the arrow and
page keys move. The actions menu (`l`) works as in the terminal (see
Keys).

The panel also renders HTML previews (see Rules). JavaScript is off and
every network load is blocked, so a preview never contacts a server.
Links in it don't navigate.

## Importing Alfred's clipboard history

```sh
cliptui import-alfred                 # everything keep_text / keep_images keep
cliptui import-alfred -limit 500      # at most the newest 500 of those
cliptui import-alfred -no-mirror      # don't copy them to iCloud Drive
```

Reads Alfred's `~/Library/Application Support/Alfred/Databases/clipboard.alfdb`
(read-only, never modified) and copies text and image clips into cliptui,
keeping their original copy times. Alfred's images are TIFFs and are
converted to PNG. Alfred's "copied files" entries are skipped (cliptui has
no file kind). Safe to rerun: clips already in cliptui are skipped.

Only clips your retention would keep are imported (text copied in the
last `keep_text`, images in the last `keep_images`); the daemon would
expire older ones anyway.

## How long history is kept

Like Alfred's Clipboard History settings, each kind has its own age
limit, set in `actions.toml`:

```toml
keep_text   = "3 months"   # default
keep_images = "7 days"     # default
# history_keep = 5000      # optional: also cap the number of unpinned clips
```

Ages read as `24 hours`, `7 days`, `2 weeks`, `3 months`, `1 year` (or
`24h`, `7d`, `2w`, `3mo`, `1y`), `forever`, or `off` to not record that
kind at all. A clip's age counts from when it was last copied. Pinned
clips are always kept. The daemon expires clips after every copy and
once an hour, and deletes an expired image's file and iCloud mirror
entry with it. It reads these at startup, so restart it after a change.

## Clearing recent history

Like Alfred's "clear last 5 minutes": drop what you just copied without
going clip by clip. `C` in the picker or the panel, or from a shell:

```sh
cliptui clear 5m     # unpinned clips copied in the last 5 minutes
cliptui clear 2h     # any Go duration, or 2d for days
cliptui clear all    # every unpinned clip
```

Pinned clips always stay. It only edits history: whatever is on the
clipboard right now stays there.

## Secure copy

`cliptui secure-copy` copies without the copy entering history. What it
copies is marked as concealed (`org.nspasteboard.ConcealedType`), the same
mark password managers use: cliptui skips it, and so do other clipboard
managers and sync tools that honor the convention. Paste it as usual.

```sh
cliptui secure-copy                  # the front app's selection (presses ⌘C):
                                     # bind this to a global hotkey
echo "$TOKEN" | cliptui secure-copy  # what's piped in, like pbcopy
mix phx.gen.secret | cliptui secure-copy   # slow commands too
cliptui secure-copy -clear 30s       # either way, empty the clipboard 30s later
                                     # unless you've copied something else
```

Piped input loses one trailing newline (`echo` adds one; a password
pasted with it would submit the form). From a terminal it waits for the
pipe however long the command takes. Without one (run by skhd or
Hammerspoon), a pipe silent for 200ms counts as no input, because hotkey
tools such as Hammerspoon's `hs.task` open a stdin pipe they never write
to; `-` makes it wait anyway. A socket on stdin counts as a pipe, so
Neovim's `vim.system` (libuv hands stdin over as a socket) works too:

```lua
-- visual mode: secure-copy the selection
vim.keymap.set("x", "<leader>Y", function()
  local lines = vim.fn.getregion(vim.fn.getpos("v"), vim.fn.getpos("."), { type = vim.fn.mode() })
  vim.api.nvim_feedkeys(vim.keycode("<Esc>"), "nx", false)
  vim.system({ "cliptui", "secure-copy", "-clear", "30s" }, { stdin = table.concat(lines, "\n") })
end)
```

The hotkey can't do this: in a terminal ⌘C copies the terminal's own
selection, not Neovim's visual selection.

- To press ⌘C, the app that runs it (Hammerspoon, skhd, your terminal) needs
  Accessibility access: System Settings > Privacy & Security >
  Accessibility. Without it the command says so and copies nothing.
- It presses the key at the C position of a US layout, so it may not be
  ⌘C on layouts that move C (Dvorak, Colemak).
- With nothing selected it changes nothing and exits 1.
- While it runs it also tells the daemon to skip changes for a moment
  (`pause-until` in the data folder, a second or two), so the unmarked
  copy is never caught before it's marked.
- `-clear` leaves a small background process waiting that long.

## Running the daemon

The TUI only shows what the daemon has recorded. To try it without
installing anything:

```sh
./cliptui serve        # Ctrl-C to stop
```

To start it at login and keep it running, there's a launchd agent in
`contrib/`. It is **not** installed or loaded; do that yourself once
you're happy with the tool:

```sh
cp contrib/com.dr_selump14.cliptui.plist ~/Library/LaunchAgents/
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.dr_selump14.cliptui.plist
```

Stop it with `launchctl bootout gui/$(id -u)/com.dr_selump14.cliptui`.
After rebuilding: `launchctl kickstart -k gui/$(id -u)/com.dr_selump14.cliptui`.

Logs: `~/.local/share/cliptui/daemon.log` (the daemon's own log) and
`~/Library/Logs/cliptui.log` (launchd's stdout/stderr, for crashes).

## Keys

| Key | Action |
| --- | --- |
| `j` / `k`, `↓` / `↑` | move (10 rows visible; the list scrolls) |
| `g` / `G` | first / last |
| `ctrl+d` / `ctrl+u` | down / up 10 (also `pgdown` / `pgup`) |
| `/`, `i` | type a filter (fuzzy); `esc`, `ctrl+]` or `kj` (typed quickly) stop typing and keep it, `enter` pastes the top match, `ctrl+f` opens its actions menu |
| `enter` | copy the clip, quit, and paste it into the window you came from |
| `y` | copy the clip to the clipboard and quit (no paste) |
| `v`, `ctrl+v` | show / hide the preview (hidden at start; the `tui clip` popup grows to fit it, the panel opens a second panel beside the list) |
| `P` | pin / unpin (pinned clips never expire; they keep their place in the list) |
| `d` | delete, after asking: `y` or `d` confirms, any other key keeps the clip |
| `o` | open a URL clip with your default browser (or whatever handles web links) |
| `T` / `I` | show only text / image clips; the same key again shows all |
| `C` | clear recent history: then `1` 5m, `2` 15m; any other key cancels. Pinned clips always stay |
| `l` (or `tab`, `→`, `ctrl+f`) | actions menu: in it `j`/`k` move, `l`/`enter` run, `h`/`esc` back |
| `esc` | clear the filter if one is applied (TUI), otherwise quit |
| `q`, `ctrl+c` | quit |
| *your keys* | custom actions from `actions.toml` |

Pasting goes through Hammerspoon (`hs` CLI, `require("hs.ipc")` in
`init.lua`): it focuses the window just behind cliptui's and sends ⌘V. If
that fails the clip is still on the clipboard. Since "the window behind"
is whatever was in front before cliptui, run it in its own window (as
`tui clip` does), not in a tab of the terminal you want to paste into.

While typing a filter every key is filter text, so `v`, `P`, `d` and action
keys don't fire; only keys that don't type text do (`ctrl+…`, `enter`,
`esc`, the arrows), plus the `kj` sequence.

**Your own keys.** A `[keys]` table in `actions.toml` rebinds any of
these, in the TUI and the panel alike. Each entry replaces that
command's keys (`[]` unbinds it); the rest keep their defaults:

```toml
[keys]
preview = ["p", "ctrl+v"]
normal  = ["esc", "ctrl+]", "jk"]   # leave the filter; "jk" = j then k, quickly
```

Commands (defaults): `down` (j ↓ ctrl+n ctrl+j), `up` (k ↑ ctrl+p
ctrl+k), `page_down` (ctrl+d pgdown), `page_up` (ctrl+u ctrl+b
pgup), `top` (g home), `bottom` (G end), `paste` (enter), `copy` (y),
`preview` (v ctrl+v), `pin` (P), `delete` (d), `menu` (tab l → ctrl+f),
`search` (i /), `normal` (esc ctrl+] kj), `filter_text` (T),
`filter_image` (I), `clear` (C), `open_url` (o), `quit` (q esc ctrl+c).
Keys are written like `j`, `G`, `ctrl+]`, `alt+x`, `enter`, `esc`, `tab`,
`space`, `pgdown`; a two-letter key like `kj` is a sequence (only for
`normal`), its second key within 300ms of the first. While typing a
filter `normal`, `paste`, `down`, `up`, `page_down`, `page_up`, `preview`,
`menu` and `quit` work through their non-text keys, in that order (so
`esc` is `normal` there, not `quit`); `ctrl+w`, `ctrl+u`, `backspace`
and `←` / `→` always edit the filter. A key on two commands, an unknown command or a bad key
is reported (in the TUI's status line, or by `cliptui config`) and that
entry keeps its defaults. The footers and the actions menu show your
keys.

The **actions menu** (`l`) lists what you can do with the selected clip:
paste, copy, open in browser (URLs, `o`), open or reveal in Finder (images),
every custom action that applies to it, preview, pin and delete. Each
entry shows its list key on the right; pressing that key in the menu
runs it too.

**Native preview (opt-in).** With `preview_mode = "native"` in
`actions.toml`, in kitty on your Mac, the panel app draws the preview
pane instead: a native preview laid over the right half of the kitty
window (HTML rendered as a page). It assumes kitty's grid is centered
in the window with no titlebar or tab bar. The default is the
terminal's own pane.

In the pane, image previews need a plain kitty window. Inside tmux, or
another terminal, image clips show their file path instead.

### The panel's search field

The macOS panel has two modes. It opens in **insert** mode, typing a
filter: `↑` / `↓` (or `ctrl+n` / `ctrl+p`) move while typing,
`backspace` / `ctrl+w` / `ctrl+u` delete a character / word /
everything, `enter` pastes the highlighted clip, `ctrl+f` (or `tab`)
opens its actions menu, and `esc`, `ctrl+]`
or `kj` go to **normal** mode, keeping the filter. Normal mode has the list keys
above; `i` (or `/`) goes back to typing, and `esc` closes the panel (it
opens fresh, with no filter, next time). So `esc esc` closes it.

The filter is fzf-style: space-separated terms, all of which must match,
in any order. A term with an uppercase letter is case-sensitive.

| Term | Matches |
| --- | --- |
| `foo` | substring, else the letters in order (fuzzy) |
| `'foo` | exact substring only |
| `^foo` / `foo$` | starts / ends with |
| `!foo` | doesn't contain |
| `is:image`, `is:text`, `is:pinned`, `is:url`, `is:<rule>` | kind, pinned, or rule (a prefix is enough: `is:pin`) |

Matches at the start rank first, then at a word start, then anywhere,
then tight and loose fuzzy matches; equal matches stay newest first.
Matched characters are highlighted. Masked clips are found by their
label and rule name, not by the hidden text.

## Custom actions

`~/.config/cliptui/actions.toml` (a commented example is written on first
run) holds actions: shell commands that run on the selected clip.

```toml
keep_text   = "3 months"   # how long unpinned clips are kept (see above)
keep_images = "7 days"
# The `tui clip` popup (a kitty window titled "clip"); ignored elsewhere.
popup_opacity = 0.8               # background opacity; kitty blurs behind it
window_grid   = "96:20:9:42:2:11"  # yabai grid with the preview hidden
preview_grid  = "96:40:16:41:8:13"  # yabai grid with the preview shown

[[actions]]
key  = "o"
name = "open in browser"
cmd  = "open {{text}}"
rule = "url"         # only for clips the "url" rule matched (see Rules)

[[actions]]
key  = "O"
name = "reveal image in Finder"
cmd  = "open -R {{file}}"
when = "image"       # "text", "image", or omit for both

[[actions]]
name   = "paste as UPPERCASE"   # no key: only in the actions menu (l)
cmd    = "printf %s {{text}} | tr a-z A-Z"
when   = "text"
output = "paste"     # stdout becomes the clip, then it's pasted

[[actions]]
key  = "s"
name = "save to notes"
cmd  = "printf '%s\n' {{text}} >> ~/notes/clips.txt"
quit = true          # close cliptui afterwards (default: stay open)
```

- `{{text}}` is the clip's text and `{{file}}` the image's PNG path. Both
  are substituted already single-quoted, so clip content can't inject
  shell syntax. Write them bare: `open {{text}}`, not `open '{{text}}'`.
- The clip also comes in on **stdin** (its text; empty for images), and
  as `$CLIPTUI_ID`, `$CLIPTUI_KIND` (`text` or `image`) and `$CLIPTUI_FILE`.
  Read secrets from stdin (`secret=$(cat)`): an expanded `{{text}}` is
  part of the command line, which `ps` shows while it runs.
  `cliptui delete "$CLIPTUI_ID"` removes the clip from history.
- Commands run through `sh -c`, non-interactively with output captured.
  Don't bind interactive programs like editors.
- `output` decides what happens to stdout. `"status"` (the default) shows
  its first line in the footer (or the error). `"copy"` puts the whole of
  it on the clipboard and closes; one trailing newline is dropped.
  `"paste"` does the same and then pastes it where you came from.
  Transforms (uppercase, `jq .`, strip formatting) are `output = "paste"`
  actions.
- `key` is optional. Without one the action is only in the actions menu
  (`l`). A key overrides a built-in key of the same name.
- `when` and `rule` both limit which clips an action shows up for and
  runs on.
- Override the config directory with `$CLIPTUI_CONFIG_DIR`.

### Bundled scripts

Some action scripts ship inside the binary; run them as
`cliptui script NAME` (no NAME lists them):

| Script | What it does |
| --- | --- |
| `save-to-1password` | text clip → 1Password API Credential; prints the `op://` reference (Alfred's "iop") |
| `upload-s3` | image clip → S3-compatible bucket (R2, S3); prints the public URL |

```toml
[[actions]]
key    = "u"
name   = "upload to R2, copy link"
when   = "image"
output = "copy"
cmd    = "~/.local/bin/cliptui script upload-s3"

# settings for bundled scripts; keep this table last in the file
[env]
CLIPTUI_S3_ENDPOINT   = "https://<account-id>.r2.cloudflarestorage.com"
CLIPTUI_S3_BUCKET     = "my-bucket"
CLIPTUI_S3_PUBLIC_URL = "https://shots.example.com"
CLIPTUI_S3_OP_ITEM    = "op://Private/my r2 keys"   # fields "access key id", "secret access key"
```

- Use the full path (`~/.local/bin/cliptui`): the launchd daemon, which
  runs `on_copy` hooks, has a bare `PATH`.
- `[env]` only fills in variables that aren't set already, and only for
  `cliptui script`. Each script's header comment lists its settings.
- `upload-s3` reads the keys from 1Password on each upload and hands
  them to `s5cmd` through the environment, so they never hit argv or
  disk. Object names are date-time plus 16 random hex characters. Needs
  `s5cmd`, `openssl`, `op`.
- To add one: drop `NAME.sh` in `internal/scripts/` with a one-line
  summary comment after the shebang, then rebuild.

## Rules

Rules decide how a clip is shown. The first rule that matches a clip
applies: yours from `actions.toml` in order, then the built-in ones.

```toml
[[rules]]
name  = "otp"
match = '^\d{6}$'    # Go regexp on the text; omit to match every clip of the kind
kind  = "text"       # "text", "image", or omit for both
mask  = true         # shown as dots; enter and y still use the full text

[[rules]]
name        = "url"  # same name as a built-in: yours wins, it's checked first
match       = '^https?://\S+$'
preview     = "html"
preview_cmd = "curl -sL --max-time 8 {{text}}"   # fetch the page for the preview

[[rules]]
name        = "ocr"
kind        = "image"
preview_cmd = "shortcuts run 'Extract Text' --input-path {{file}}"

[[rules]]
name    = "secret"   # a built-in's name and no match: uses its pattern
on_copy = "~/.config/cliptui/scripts/save-to-1password.sh"
```

- `mask` hides the text in the list and the preview, in the panel and the
  TUI. The row shows the rule's name and the length instead. Filtering
  still searches the real text.
- `preview = "html"` shows the clip as readable text in the terminal:
  tags, scripts and styles stripped, line breaks and list bullets kept.
  The panel renders it as a page.
- `preview_cmd` is a fetcher. When you preview a matching clip, cliptui
  runs the command (substituted like an action's `cmd`) in the
  background and shows its output instead, as text (as a page in the
  panel with `preview = "html"`). It runs only while the preview is open,
  at most once per clip each time cliptui opens, and it's cut off after
  15 s. An image clip with a `preview_cmd` (OCR, say) shows the output
  instead of the image. Test one with
  `cliptui preview ID` (ids come from `cliptui list`).
- `on_copy` runs in the daemon when a text clip the rule matches is copied
  for the first time, from any app (a site's "Copy API key" button, say).
  It gets the clip like an action does: text on stdin, `$CLIPTUI_ID`,
  plus `$CLIPTUI_RULE`. Whatever it prints replaces the clipboard, unless
  you've copied something else in the meantime. It may wait on a dialog
  (it's stopped after 10 minutes), and one runs at a time: a copy that
  matches while one is running is just stored. Copying a clip that's
  already in history doesn't run it again. The clip's iCloud mirror
  entry waits until it finishes, so a hook that deletes the clip
  (`cliptui delete "$CLIPTUI_ID"`) keeps it off iCloud. Failures go to
  the daemon log. The daemon rereads `actions.toml` when it changes.
- A rule named after a built-in one, without a `match`, takes the
  built-in's pattern and fills in anything you didn't set. For `secret`
  that's the known key formats only, not password-like strings, which the
  built-in rule still masks after it.
- `name` is what actions' `rule = "..."` refers to.

Built-in rules (`builtin_rules = false` at the top level turns them off):

| Rule | Matches | Does |
| --- | --- | --- |
| `secret` | API keys and tokens in well-known formats (OpenAI/Anthropic `sk-`, Stripe, GitHub, GitLab, Slack, AWS, Google, JWTs, age and PEM private keys), and password-like strings: one 12–64 character word with lower and upper case letters, digits and symbols | `mask` |
| `html` | text that starts with an HTML tag or doctype and ends with `>` | `preview = "html"` |
| `url` | a single `http(s)://` URL | nothing; it's there for `rule = "url"` actions |

Masking only changes what's on screen. Masked clips are still stored and
mirrored to iCloud Drive in full. Copies that password managers mark as
concealed are never stored at all (see the top of this file).

## Where data lives

| Path | What |
| --- | --- |
| `~/.local/share/cliptui/history.db` | sqlite history (`$CLIPTUI_DATA_DIR` overrides the directory) |
| `~/.local/share/cliptui/images/` | PNG blobs, named by content hash |
| `~/Library/Mobile Documents/com~apple~CloudDocs/cliptui/items/` | iCloud Drive mirror (`$CLIPTUI_ICLOUD_DIR` overrides) |

## iCloud mirror and the iPhone app

When iCloud Drive is on, the daemon also writes every clip to the iCloud
Drive folder above as a small `<id>.json` file (plus `<id>.png` for
images). Each file is written to a temp name and renamed into place, so
iCloud only ever syncs whole files. Deleting a clip in the TUI deletes its
mirror files too.

The sqlite database itself is deliberately kept out of iCloud Drive: a
database that's being written while iCloud syncs it can get corrupted.

That's all "share to iPhone" means today: your clips land in iCloud Drive
and you can see them in the Files app. A native iPhone companion app that
reads and syncs them is future work and isn't built here.
