package config

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SequenceTimeout is how quickly the second key of a two-key sequence
// (normal = "kj") must follow the first, in milliseconds.
const SequenceTimeout = 300

// DefaultKeys are the list's commands and their keys, used by both the
// TUI and the panel. A [keys] entry in actions.toml replaces one
// command's keys (an empty list unbinds it); the rest keep these.
var DefaultKeys = map[string][]string{
	"down":         {"j", "down", "ctrl+n", "ctrl+j"},
	"up":           {"k", "up", "ctrl+p", "ctrl+k"},
	"page_down":    {"ctrl+d", "pgdown"},
	"page_up":      {"ctrl+u", "ctrl+b", "pgup"},
	"top":          {"g", "home"},
	"bottom":       {"G", "end"},
	"paste":        {"enter"},
	"copy":         {"y"},
	"preview":      {"v", "ctrl+v"},
	"pin":          {"P"},
	"delete":       {"d"},
	"menu":         {"tab", "l", "right", "ctrl+f"},
	"search":       {"i", "/"},
	"normal":       {"esc", "ctrl+]", "kj"},
	"filter_text":  {"T"},
	"filter_image": {"I"},
	"clear":        {"C"},
	"open_url":     {"o"},
	"quit":         {"q", "esc", "ctrl+c"},
}

// InsertCommands are the commands that also work while typing a filter
// (insert mode), through their keys that don't type text (ctrl+ or alt+
// combinations and named keys like enter or the arrows; not left and
// right, which move in the filter text). normal works only there.
var InsertCommands = []string{"normal", "paste", "down", "up", "page_down", "page_up", "preview", "menu", "quit"}

// EditsText reports whether k (canonical) moves the cursor in the filter
// text, so it never runs a command while typing.
func EditsText(k string) bool { return k == "left" || k == "right" }

// KeyList is one command's keys; actions.toml may give one key as a
// plain string.
type KeyList []string

func (k *KeyList) UnmarshalTOML(v any) error {
	switch x := v.(type) {
	case string:
		*k = KeyList{x}
	case []any:
		out := KeyList{}
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return fmt.Errorf("keys: %v is not a string", e)
			}
			out = append(out, s)
		}
		*k = out
	default:
		return fmt.Errorf("keys: want a key or a list of keys, got %v", v)
	}
	return nil
}

var namedKeys = map[string]string{
	"enter": "enter", "return": "enter",
	"esc": "esc", "escape": "esc",
	"tab": "tab", "backspace": "backspace", "space": "space",
	"up": "up", "down": "down", "left": "left", "right": "right",
	"pgup": "pgup", "pageup": "pgup", "page_up": "pgup",
	"pgdown": "pgdown", "pagedown": "pgdown", "page_down": "pgdown",
	"home": "home", "end": "end",
}

// NormalizeKey turns a key as written in actions.toml into its canonical
// form: modifiers in the order ctrl+alt+shift+, named keys lowercase
// ("Escape" → "esc"), shift+letter as the capital letter, ctrl+letter
// lowercase. Two plain characters ("kj") are a sequence, typed quickly.
func NormalizeKey(s string) (string, error) {
	if s == " " {
		return "space", nil
	}
	rest := strings.TrimSpace(s)
	if rest == "" {
		return "", fmt.Errorf("empty key")
	}
	var ctrl, alt, shift bool
	for {
		i := strings.IndexByte(rest, '+')
		if i <= 0 || i == len(rest)-1 { // "+" alone, or "ctrl++"'s last "+", is the key
			break
		}
		switch strings.ToLower(rest[:i]) {
		case "ctrl", "control":
			ctrl = true
		case "alt", "opt", "option":
			alt = true
		case "shift":
			shift = true
		default:
			return "", fmt.Errorf("key %q: unknown modifier %q (use ctrl, alt, shift)", s, rest[:i])
		}
		rest = rest[i+1:]
	}
	base := rest
	if n, ok := namedKeys[strings.ToLower(base)]; ok {
		base = n
		if shift && n != "tab" {
			return "", fmt.Errorf("key %q: shift only goes with tab or a letter", s)
		}
	} else {
		switch utf8.RuneCountInString(base) {
		case 1:
			r, _ := utf8.DecodeRuneInString(base)
			if !unicode.IsPrint(r) {
				return "", fmt.Errorf("key %q: not a printable character", s)
			}
			switch {
			case shift && ctrl:
				return "", fmt.Errorf("key %q: ctrl+shift isn't told apart from ctrl in a terminal", s)
			case shift && unicode.IsLetter(r):
				base, shift = string(unicode.ToUpper(r)), false
			case shift:
				return "", fmt.Errorf("key %q: write the shifted character itself", s)
			case ctrl:
				base = strings.ToLower(base)
			}
		case 2:
			if ctrl || alt || shift || strings.ContainsFunc(base, func(r rune) bool { return !unicode.IsPrint(r) || r == ' ' }) {
				return "", fmt.Errorf("key %q: a sequence is two plain characters, like \"kj\"", s)
			}
		default:
			return "", fmt.Errorf("key %q: unknown key", s)
		}
	}
	var b strings.Builder
	if ctrl {
		b.WriteString("ctrl+")
	}
	if alt {
		b.WriteString("alt+")
	}
	if shift {
		b.WriteString("shift+")
	}
	b.WriteString(base)
	return b.String(), nil
}

// IsSequence reports whether k (canonical) is a two-key sequence.
func IsSequence(k string) bool {
	_, isNamed := namedKeys[k]
	return !isNamed && !strings.Contains(k, "+") && utf8.RuneCountInString(k) == 2
}

// TypesText reports whether k (canonical) types text in the filter:
// a plain character, space included. Those keys don't run commands while
// typing a filter.
func TypesText(k string) bool {
	return k == "space" || (!strings.Contains(k, "+") || k == "+") && utf8.RuneCountInString(k) == 1
}

// ResolveKeys merges the user's [keys] over DefaultKeys. It always
// returns a usable map: entries with a problem keep their defaults, and
// the problems come back as the error.
func ResolveKeys(user map[string]KeyList) (map[string][]string, error) {
	out := make(map[string][]string, len(DefaultKeys))
	for c, ks := range DefaultKeys {
		out[c] = slices.Clone(ks)
	}
	var errs []string
	names := make([]string, 0, len(user))
	for c := range user {
		names = append(names, c)
	}
	sort.Strings(names)
	for _, c := range names {
		if _, ok := DefaultKeys[c]; !ok {
			errs = append(errs, fmt.Sprintf("unknown command %q", c))
			continue
		}
		ks, ok := []string{}, true
		for _, k := range user[c] {
			n, err := NormalizeKey(k)
			if err == nil && IsSequence(n) && c != "normal" {
				err = fmt.Errorf("key %q: only normal takes a sequence", k)
			}
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", c, err))
				ok = false
				break
			}
			if !slices.Contains(ks, n) {
				ks = append(ks, n)
			}
		}
		if ok {
			out[c] = ks
		}
	}
	errs = append(errs, clashes(out)...)
	if len(errs) > 0 {
		return out, fmt.Errorf("keys: %s", strings.Join(errs, "; "))
	}
	return out, nil
}

// clashes lists keys bound to two commands in normal mode. (While typing
// a filter, InsertCommands' order decides: esc is normal there, not quit.)
func clashes(m map[string][]string) []string {
	var out []string
	var cmds []string
	for c := range m {
		if c != "normal" {
			cmds = append(cmds, c)
		}
	}
	sort.Strings(cmds)
	owner := map[string]string{}
	for _, c := range cmds {
		for _, k := range m[c] {
			if o, dup := owner[k]; dup {
				out = append(out, fmt.Sprintf("%q is both %s and %s", k, o, c))
			}
			owner[k] = c
		}
	}
	return out
}
