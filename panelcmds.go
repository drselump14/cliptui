package main

// Subcommands the native macOS panel (mac/) drives cliptui through, so all
// data handling (store, iCloud mirror, image blobs, user actions) stays in
// Go and the panel is only a UI. Each prints JSON or plain text to stdout
// and errors to stderr with a non-zero exit.

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"cliptui/internal/clipops"
	"cliptui/internal/config"
	"cliptui/internal/paths"
	"cliptui/internal/rules"
	"cliptui/internal/store"
	"cliptui/internal/wire"
)

// previewTimeout bounds a rule's preview_cmd (a fetcher can hang).
const previewTimeout = 15 * time.Second

// panelCmd runs one of the panel-facing subcommands; ok is false if name
// isn't one of them.
func panelCmd(name string, args []string) (code int, ok bool) {
	switch name {
	case "list", "pin", "delete", "config", "run-action", "preview", "clear":
	default:
		return 0, false
	}
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "cliptui "+name+":", err)
		return 1
	}

	if name == "config" {
		cfg, err := config.Load()
		if err != nil {
			fmt.Fprintln(os.Stderr, "warning: config:", err)
		}
		return writeJSON(cfg), true
	}

	if err := os.MkdirAll(paths.DataDir(), 0o755); err != nil {
		return fail(err), true
	}
	st, err := store.Open(paths.DBPath())
	if err != nil {
		return fail(err), true
	}
	defer st.Close()

	cfg, cfgErr := config.Load()
	rs, rulesErr := rules.New(cfg.Rules, cfg.UseBuiltinRules())
	if name == "list" {
		// Config problems only warn: the panel should still list clips.
		for _, err := range []error{cfgErr, rulesErr} {
			if err != nil {
				fmt.Fprintln(os.Stderr, "warning:", err)
			}
		}
	}

	// Every remaining command but list and clear takes the clip id last.
	need := map[string]int{"list": 0, "pin": 1, "delete": 1, "run-action": 2, "preview": 1, "clear": 1}[name]
	if len(args) != need {
		return fail(fmt.Errorf("want %d argument(s), got %d", need, len(args))), true
	}

	switch name {
	case "list":
		clips, err := st.List()
		if err != nil {
			return fail(err), true
		}
		out := make([]wire.Clip, len(clips))
		for i, c := range clips {
			out[i] = wire.FromClip(c, rs)
		}
		return writeJSON(out), true

	case "clear":
		// SPAN: 5m, 10m, 1h, 2d, or all. Pinned clips always stay.
		since, err := clipops.ClearCutoff(args[0], time.Now())
		if err != nil {
			return fail(err), true
		}
		n, err := clipops.ClearSince(st, since)
		if err != nil {
			return fail(err), true
		}
		fmt.Printf("cleared %d clip%s\n", n, map[bool]string{true: "", false: "s"}[n == 1])
		return 0, true

	case "pin":
		c, err := clipops.TogglePin(st, args[0])
		if err != nil {
			return fail(err), true
		}
		return writeJSON(wire.FromClip(c, rs)), true

	case "delete":
		c, err := st.Get(args[0])
		if err != nil {
			return fail(err), true
		}
		if err := clipops.Delete(st, c); err != nil {
			return fail(err), true
		}
		return 0, true

	case "preview":
		c, err := st.Get(args[0])
		if err != nil {
			return fail(err), true
		}
		r, ok := rs.Match(c)
		if !ok || r.PreviewCmd == "" {
			return fail(fmt.Errorf("no rule with a preview_cmd matches this clip")), true
		}
		out, err := rules.RunPreview(r, c, previewTimeout)
		if err != nil {
			return fail(err), true
		}
		os.Stdout.Write(out)
		return 0, true

	case "run-action":
		// KEY, or #N for the Nth action (0-based) in actions.toml, which
		// is how the panel's menu runs actions that have no key.
		var a config.Action
		found := false
		if n, err := strconv.Atoi(strings.TrimPrefix(args[0], "#")); strings.HasPrefix(args[0], "#") && err == nil {
			if n >= 0 && n < len(cfg.Actions) {
				a, found = cfg.Actions[n], true
			}
		} else {
			a, found = clipops.FindAction(cfg.Actions, args[0])
		}
		if !found {
			return fail(fmt.Errorf("no action %q", args[0])), true
		}
		c, err := st.Get(args[1])
		if err != nil {
			return fail(err), true
		}
		r, _ := rs.Match(c)
		cmd, err := clipops.ActionCmd(a, c, r.Name)
		if err != nil {
			return fail(err), true
		}
		// stdout is the action's output (the panel may paste it), so
		// stderr goes to ours, not into it.
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fail(err), true
		}
		return 0, true
	}
	return 0, true
}

func writeJSON(v any) int {
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(v); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
