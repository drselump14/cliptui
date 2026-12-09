// Package rules decides how a clip is shown: masked, rendered as HTML,
// or previewed through a command. The first matching rule applies. The
// user's rules from actions.toml come first, then the built-in ones.
package rules

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"cliptui/internal/clipops"
	"cliptui/internal/config"
	"cliptui/internal/store"
)

// Builtin rules, applied after the user's.
var Builtin = []config.Rule{
	{
		// Well-known credential formats. Password-like strings with no
		// recognizable format are caught by looksLikePassword below.
		Name: "secret",
		Kind: "text",
		Match: `^\s*(` + strings.Join([]string{
			`sk-[A-Za-z0-9_-]{20,}`,                                      // OpenAI, Anthropic, Stripe-style
			`(sk|pk|rk)_(live|test)_[A-Za-z0-9]{16,}`,                    // Stripe
			`gh[pousr]_[A-Za-z0-9]{30,}`,                                 // GitHub tokens
			`github_pat_[A-Za-z0-9_]{40,}`,                               // GitHub fine-grained
			`glpat-[A-Za-z0-9_-]{20,}`,                                   // GitLab
			`xox[abprs]-[A-Za-z0-9-]{10,}`,                               // Slack
			`AKIA[0-9A-Z]{16}`,                                           // AWS access key id
			`AIza[0-9A-Za-z_-]{35}`,                                      // Google API key
			`eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]+`, // JWT
			`AGE-SECRET-KEY-1[02-9AC-HJ-NP-Z]{58}`,                       // age identity (bech32)
			`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*`,
		}, "|") + `)\s*$`,
		Mask: true,
	},
	{
		Name:    "html",
		Kind:    "text",
		Match:   `(?is)^\s*(<!doctype html|<html[\s>]|<(div|p|table|ul|ol|span|body|section|article|main|a|img|h[1-6]|meta|style)[\s>/]).*>\s*$`,
		Preview: "html",
	},
	{
		Name:  "url",
		Kind:  "text",
		Match: `^\s*https?://\S+\s*$`,
	},
}

type rule struct {
	config.Rule
	re *regexp.Regexp // nil: matches every clip of the kind
	// passwords: also match password-like strings, which a regexp can't
	// express (it needs "has all of" character classes). Only the
	// built-in secret rule sets it.
	passwords bool
}

// Set is a compiled, ordered rule list.
type Set struct {
	rules []rule
}

// New compiles the user's rules followed by the built-in ones (when
// builtin). A rule whose regexp doesn't compile is left out and
// reported in err; the rest still apply.
//
// A user rule named after a built-in one, without its own match, takes
// the built-in's pattern and fills its other unset fields from it: so
// `name = "secret"` plus `on_copy` hooks every known key format. Only
// the built-in itself also catches password-like strings.
func New(user []config.Rule, builtin bool) (*Set, error) {
	all := make([]config.Rule, 0, len(user)+len(Builtin))
	for _, r := range user {
		all = append(all, inherit(r))
	}
	if builtin {
		all = append(all, Builtin...)
	}
	s := &Set{}
	var bad []string
	for i, r := range all {
		if r.Name == "" {
			r.Name = fmt.Sprintf("rule %d", i+1)
		}
		cr := rule{Rule: r, passwords: i >= len(user) && r.Name == "secret"}
		if r.Match != "" {
			re, err := regexp.Compile(r.Match)
			if err != nil {
				bad = append(bad, fmt.Sprintf("%s: %v", r.Name, err))
				continue
			}
			cr.re = re
		}
		s.rules = append(s.rules, cr)
	}
	if len(bad) > 0 {
		return s, fmt.Errorf("rules skipped: %s", strings.Join(bad, "; "))
	}
	return s, nil
}

// inherit fills a user rule from the built-in of the same name when it
// has no match of its own.
func inherit(r config.Rule) config.Rule {
	if r.Match != "" {
		return r
	}
	for _, b := range Builtin {
		if b.Name != r.Name {
			continue
		}
		r.Match = b.Match
		if r.Kind == "" {
			r.Kind = b.Kind
		}
		r.Mask = r.Mask || b.Mask
		if r.Preview == "" {
			r.Preview = b.Preview
		}
		if r.PreviewCmd == "" {
			r.PreviewCmd = b.PreviewCmd
		}
	}
	return r
}

// Match returns the first rule that applies to c.
func (s *Set) Match(c store.Clip) (config.Rule, bool) {
	if s == nil {
		return config.Rule{}, false
	}
	for _, r := range s.rules {
		if r.Kind != "" && r.Kind != string(c.Kind) {
			continue
		}
		if r.re != nil {
			if c.Kind != store.KindText || !r.re.MatchString(c.Text) {
				if !(r.passwords && c.Kind == store.KindText && looksLikePassword(c.Text)) {
					continue
				}
			}
		}
		return r.Rule, true
	}
	return config.Rule{}, false
}

// looksLikePassword: one 12–64 character token with no spaces, using
// lower and upper case letters, digits and symbols, and not a URL. Ids,
// hashes and code (which lack one of the four classes) don't qualify.
func looksLikePassword(s string) bool {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n < 12 || n > 64 || strings.Contains(s, "://") {
		return false
	}
	var lower, upper, digit, symbol bool
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			return false
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		default:
			symbol = true
		}
	}
	return lower && upper && digit && symbol
}

// Masked is what a masked clip shows instead of its text.
func Masked(r config.Rule, text string) string {
	return fmt.Sprintf("•••••••• %s · %d chars", r.Name, utf8.RuneCountInString(text))
}

// maxPreview caps a preview command's output.
const maxPreview = 4 << 20

// RunPreview runs r.PreviewCmd for c and returns its stdout. A fetcher
// that hangs is cut off after timeout.
func RunPreview(r config.Rule, c store.Clip, timeout time.Duration) ([]byte, error) {
	if r.PreviewCmd == "" {
		return nil, fmt.Errorf("rule %s has no preview_cmd", r.Name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", clipops.ExpandAction(r.PreviewCmd, c))
	// On timeout kill the whole pipeline (curl | ...), not only sh, and
	// stop waiting for output a stray child still holds open.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("preview_cmd timed out after %s", timeout)
	}
	if err != nil {
		msg := err.Error()
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		return nil, fmt.Errorf("preview_cmd: %s", msg)
	}
	if len(out) > maxPreview {
		out = out[:maxPreview]
	}
	return out, nil
}
