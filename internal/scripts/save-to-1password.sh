#!/bin/sh
# Save a text clip to 1Password as an API Credential; prints its op:// reference.
#
# A port of Alfred's "iop", for an action with output = "copy" (or an
# on_copy hook): asks for a name, saves the clip, deletes it from cliptui's
# history, and prints the reference, which then replaces the clip.
#
# cliptui gives the clip on stdin and its id in $CLIPTUI_ID. The secret
# goes to op on stdin too, so it never shows up in ps.
# Needs: op (1Password CLI, signed in), jq.
export PATH="/opt/homebrew/bin:/usr/local/bin:$HOME/.local/bin:$PATH"

secret=$(cat)
[ -n "$secret" ] || { echo "empty clip" >&2; exit 1; }

title=$(osascript -e 'activate' -e 'text returned of (display dialog "Save to 1Password as an API Credential named:" default answer "" with title "cliptui" buttons {"Cancel", "Save"} default button "Save" cancel button "Cancel")' 2>/dev/null) ||
	{ echo "canceled" >&2; exit 1; }
[ -n "$title" ] || { echo "no name given" >&2; exit 1; }

json=$(printf %s "$secret" |
	jq -Rs --arg title "$title" '{title: $title, category: "API_CREDENTIAL",
		fields: [{id: "credential", type: "CONCEALED", label: "credential", value: .}]}' |
	op item create --format json -) ||
	{ echo "1Password: save failed" >&2; exit 1; }

ref=$(printf %s "$json" | jq -r '.fields[] | select(.id == "credential") | .reference')

if [ -n "$CLIPTUI_ID" ]; then
	cliptui delete "$CLIPTUI_ID" >/dev/null || echo "saved, but not deleted from history" >&2
fi
printf %s "$ref"
