#!/bin/sh
# Type the clip into the kitty window you were last in; images send their file path.
#
# For an action with quit = true. Text goes in as a bracketed paste (so a
# multi-line clip isn't run line by line); nothing presses Enter. The
# window is then focused and kitty brought to the front.
#
# Needs kitty remote control: `allow_remote_control yes` and a listen_on
# socket in kitty.conf. Settings (environment / [env] in actions.toml):
#
#   CLIPTUI_KITTY_SOCKETS  glob of kitty sockets, default /tmp/mykitty-*
#                          (listen_on unix:/tmp/mykitty adds -PID)
#   CLIPTUI_KITTY_EXCLUDE  window title to skip, default "clip" (cliptui's
#                          own `tui clip` window)
# Needs: kitty, jq.
export PATH="/opt/homebrew/bin:/usr/local/bin:/Applications/kitty.app/Contents/MacOS:$HOME/.local/bin:$PATH"

fail() {
	echo "$*" >&2
	exit 1
}

if [ "$CLIPTUI_KIND" = image ]; then
	[ -n "$CLIPTUI_FILE" ] || fail "image clip without a file"
	text=$CLIPTUI_FILE
else
	text=$(cat)
fi
[ -n "$text" ] || fail "empty clip"

sockets=${CLIPTUI_KITTY_SOCKETS:-/tmp/mykitty-*}
exclude=${CLIPTUI_KITTY_EXCLUDE:-clip}

# Pick the kitty instance whose OS window is focused (else was focused
# last), and in it the active window of the active tab, skipping the
# cliptui popup. Prints "SOCKET WINDOW_ID".
pick() {
	best="" fallback=""
	for s in $sockets; do
		[ -S "$s" ] || continue
		ls_json=$(kitty @ --to "unix:$s" ls 2>/dev/null) || continue
		for want in is_focused last_focused; do
			id=$(printf %s "$ls_json" | jq -r --arg want "$want" --arg ex "$exclude" '
				[.[] | select(.[$want] == true) | .tabs[] | select(.is_active)
				 | .windows[] | select(.is_active and .title != $ex) | .id] | first // empty')
			[ -n "$id" ] || continue
			if [ "$want" = is_focused ]; then
				best="$s $id"
			elif [ -z "$fallback" ]; then
				fallback="$s $id"
			fi
			break
		done
		[ -n "$best" ] && break
	done
	echo "${best:-$fallback}"
}

target=$(pick)
[ -n "$target" ] || fail "no kitty window found (remote control on? sockets: $sockets)"
sock=${target% *}
win=${target#* }

printf %s "$text" | kitty @ --to "unix:$sock" send-text --match "id:$win" \
	--bracketed-paste enable --stdin || fail "kitty send-text failed"
kitty @ --to "unix:$sock" focus-window --match "id:$win" >/dev/null 2>&1
open -a kitty
echo "sent to kitty window $win"
