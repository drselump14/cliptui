package clipd

import (
	"bytes"
	"context"
	"log"
	"strings"
	"syscall"
	"time"

	"golang.design/x/clipboard"

	"cliptui/internal/clipops"
	"cliptui/internal/config"
	"cliptui/internal/mirror"
	"cliptui/internal/store"
)

// hookTimeout bounds an on_copy command; it may be waiting on a dialog.
const hookTimeout = 10 * time.Minute

func clipboardText() string {
	b, _ := clipboard.Read(context.Background(), clipboard.FmtText)
	return string(b)
}

func setClipboardText(s string) error {
	_, err := clipboard.Write(context.Background(), clipboard.FmtText, []byte(s))
	return err
}

// hookFor returns the rule whose on_copy should run for a clip just
// stored for the first time, and claims the (single) hook slot for it.
func (d *Daemon) hookFor(c store.Clip) (config.Rule, bool) {
	if d.Rules == nil || c.Kind != store.KindText {
		return config.Rule{}, false
	}
	r, ok := d.Rules().Match(c)
	if !ok || r.OnCopy == "" {
		return config.Rule{}, false
	}
	d.mu.Lock()
	loop := c.Text == d.lastHookOut
	d.mu.Unlock()
	if loop {
		return config.Rule{}, false // a hook's own output: don't feed it back
	}
	if !d.hookBusy.CompareAndSwap(false, true) {
		log.Printf("cliptui: on_copy (%s): another one is still running; skipped", r.Name)
		return config.Rule{}, false
	}
	return r, true
}

// runHook runs r.OnCopy for c. The clip's iCloud mirror entry waits for
// it (the hook may delete the clip), and its stdout, if any, replaces the
// clipboard as long as the clipboard still holds c.
func (d *Daemon) runHook(r config.Rule, c store.Clip) {
	defer d.hookBusy.Store(false)

	cmd := clipops.ClipCmd(r.OnCopy, c)
	cmd.Env = append(cmd.Env, "CLIPTUI_RULE="+r.Name)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Its own process group, so a timeout takes dialogs and all with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	err := cmd.Start()
	if err == nil {
		t := time.AfterFunc(d.hookTimeout, func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
		err = cmd.Wait()
		t.Stop()
	}
	if err != nil {
		why := firstLine(stderr.String())
		if why == "" {
			why = err.Error()
		}
		log.Printf("cliptui: on_copy (%s): %s", r.Name, why)
	}

	if d.mirror {
		if now, gerr := d.st.Get(c.ID); gerr == nil { // still kept
			if werr := mirror.Write(now); werr != nil {
				log.Printf("cliptui: mirror: %v", werr)
			}
		}
	}

	out := strings.TrimSuffix(stdout.String(), "\n")
	if err != nil || out == "" {
		return
	}
	if d.readText() != c.Text {
		log.Printf("cliptui: on_copy (%s): the clipboard changed meanwhile; left it alone", r.Name)
		return
	}
	d.mu.Lock()
	d.lastHookOut = out
	d.mu.Unlock()
	if werr := d.writeText(out); werr != nil {
		log.Printf("cliptui: on_copy (%s): copy output: %v", r.Name, werr)
	}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}
