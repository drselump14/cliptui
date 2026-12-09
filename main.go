// cliptui: Alfred-style clipboard history for macOS.
//
//	cliptui          open the picker TUI (j/k, / to filter, enter copies back)
//	cliptui serve    run the clipboard-watching daemon (launchd runs this)
//	cliptui import-alfred   copy Alfred's clipboard history into cliptui
//	cliptui secure-copy     copy the selection without keeping it in history
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.design/x/clipboard"

	"cliptui/internal/alfred"
	"cliptui/internal/clipd"
	"cliptui/internal/config"
	"cliptui/internal/mirror"
	"cliptui/internal/paths"
	"cliptui/internal/rules"
	"cliptui/internal/securecopy"
	"cliptui/internal/store"
	"cliptui/internal/ui"
)

const usage = `usage:
  cliptui          open the clipboard history picker
  cliptui serve    watch the clipboard and record history (run by launchd)
  cliptui import-alfred [-limit N] [-no-mirror]
                   copy Alfred's clipboard history (text and images) into cliptui
  cliptui secure-copy [-clear DURATION] [-wait DURATION] [-]
                   copy without it entering history: piped input, or else
                   the front app's selection (presses ⌘C; bind to a hotkey)
  cliptui clear SPAN
                   delete unpinned clips copied in the last SPAN (5m, 10m,
                   1h, 2d) or all of them (all); pinned clips stay
  cliptui script [NAME [ARGS...]]
                   run a script bundled in cliptui, for actions and hooks
                   (cmd = "cliptui script upload-s3"); no NAME lists them

used by the macOS panel (mac/):
  cliptui list | pin ID | delete ID | config | preview ID | run-action KEY|#N ID`

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "serve":
			os.Exit(serve())
		case "import-alfred":
			os.Exit(importAlfred(os.Args[2:]))
		case "secure-copy":
			os.Exit(secureCopy(os.Args[2:]))
		case "script":
			os.Exit(runScript(os.Args[2:]))
		case "_clear-after":
			os.Exit(clearAfter(os.Args[2:]))
		case "-h", "--help", "help":
			fmt.Println(usage)
			return
		default:
			if code, ok := panelCmd(os.Args[1], os.Args[2:]); ok {
				os.Exit(code)
			}
			fmt.Fprintf(os.Stderr, "unknown command %q\n%s\n", os.Args[1], usage)
			os.Exit(2)
		}
	}
	os.Exit(runTUI())
}

// runTUI returns an exit code instead of calling os.Exit itself, so its
// deferred image cleanup always runs (os.Exit skips defers).
func runTUI() int {
	if err := os.MkdirAll(paths.DataDir(), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	st, err := store.Open(paths.DBPath())
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: open store:", err)
		return 1
	}
	defer st.Close()

	cfg, cfgErr := config.Load()

	// Needed for the copy-back action (enter/y).
	if err := clipboard.Init(); err != nil {
		fmt.Fprintln(os.Stderr, "error: clipboard:", err)
		return 1
	}

	m, err := ui.New(context.Background(), st, cfg, cfgErr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}

	// Whatever way Run returns (quit, error, or a panic unwinding through
	// here), never leave an image placement behind on the shell prompt.
	defer ui.Cleanup()

	// Focus reports let the native preview hide while this terminal tab
	// isn't the focused one.
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithReportFocus())
	final, err := p.Run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	// enter = paste into the window the user came from. The clip is on the
	// clipboard either way, so a failed paste only costs a manual ⌘V.
	if fm, ok := final.(ui.Model); ok && fm.WantsPaste() {
		ui.Cleanup() // clear the image before focus leaves this window
		if err := ui.PasteToPrevious(); err != nil {
			fmt.Fprintln(os.Stderr, "paste:", err, "(clip is on the clipboard)")
		}
	}
	return 0
}

func serve() int {
	if err := os.MkdirAll(paths.DataDir(), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	logf, err := os.OpenFile(paths.LogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: open log:", err)
		return 1
	}
	defer logf.Close()
	log.SetOutput(logf)

	// Fatal errors go to both: the log file for later, stderr for launchd's
	// StandardErrorPath or whoever ran it in a terminal.
	fail := func(what string, err error) int {
		log.Printf("cliptui serve: %s: %v", what, err)
		fmt.Fprintf(os.Stderr, "cliptui serve: %s: %v\n", what, err)
		return 1
	}

	cfg, err := config.Load()
	if err != nil {
		// Actions don't matter to the daemon; only retention does.
		log.Printf("cliptui serve: config: %v", err)
	}
	keep, err := cfg.Retention()
	if err != nil {
		keep, _ = config.Config{}.Retention()
		log.Printf("cliptui serve: %v (using defaults)", err)
	}

	st, err := store.Open(paths.DBPath())
	if err != nil {
		return fail("open store", err)
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("cliptui serve: watching clipboard (db %s; keep text %s, images %s, max %d)",
		paths.DBPath(), keep.Text, keep.Images, keep.Max)
	d := clipd.New(st, paths.ImagesDir(), keep)
	d.PauseFile = securecopy.PauseFile(paths.DataDir())
	d.Rules = liveRules()
	if err := d.Run(ctx); err != nil && ctx.Err() == nil {
		return fail("daemon", err)
	}
	log.Printf("cliptui serve: stopped")
	return 0
}

// importAlfred copies the newest Alfred clipboard items (text and images;
// Alfred's file-list copies have no cliptui equivalent) into the store,
// keeping their original copy times. Safe to rerun: clips already in
// cliptui are skipped. Alfred's own db is only ever read.
func importAlfred(args []string) int {
	cfg, cfgErr := config.Load()
	if cfgErr != nil {
		fmt.Fprintln(os.Stderr, "warning: config:", cfgErr, "(using defaults)")
	}

	fs := flag.NewFlagSet("import-alfred", flag.ExitOnError)
	limit := fs.Int("limit", cfg.HistoryKeep, "import at most this many of Alfred's newest items (default: history_keep; 0 = no limit)")
	noMirror := fs.Bool("no-mirror", false, "don't copy imported clips to the iCloud Drive mirror")
	dbPath := fs.String("db", alfred.DBPath(), "Alfred clipboard db")
	fs.Parse(args)

	if err := os.MkdirAll(paths.DataDir(), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	st, err := store.Open(paths.DBPath())
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: open store:", err)
		return 1
	}
	defer st.Close()

	var onAdd func(id string)
	if !*noMirror && mirror.Available() {
		onAdd = func(id string) {
			if c, err := st.Get(id); err == nil {
				if err := mirror.Write(c); err != nil {
					fmt.Fprintln(os.Stderr, "warning: mirror:", err)
				}
			}
		}
	}

	// Only what the daemon would keep: it would expire the rest anyway.
	keep, err := cfg.Retention()
	if err != nil {
		keep, _ = config.Config{}.Retention()
	}
	now := time.Now()
	keeps := func(k store.Kind, t time.Time) bool {
		if k == store.KindImage {
			return keep.Images.Keeps(t, now)
		}
		return keep.Text.Keeps(t, now)
	}

	res, err := alfred.Import(st, *dbPath, paths.ImagesDir(), *limit, keeps, onAdd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	fmt.Printf("imported %d clips from Alfred (%d already in cliptui", res.Added, res.Duplicates)
	if res.SkippedOld > 0 {
		fmt.Printf(", %d older items skipped (past keep_text / keep_images, or -limit)", res.SkippedOld)
	}
	if res.SkippedFiles > 0 {
		fmt.Printf(", %d file copies skipped", res.SkippedFiles)
	}
	if res.Failed > 0 {
		fmt.Printf(", %d images unreadable", res.Failed)
	}
	fmt.Println(")")
	return 0
}

// liveRules returns the rules from actions.toml, read again whenever the
// file changes, so editing an on_copy needs no daemon restart.
func liveRules() func() *rules.Set {
	var (
		mod time.Time
		set *rules.Set
	)
	return func() *rules.Set {
		fi, err := os.Stat(config.Path())
		if set != nil && (err != nil || fi.ModTime().Equal(mod)) {
			return set
		}
		if err == nil {
			mod = fi.ModTime()
		}
		cfg, err := config.Load()
		if err != nil {
			log.Printf("cliptui serve: config: %v", err)
		}
		set, err = rules.New(cfg.Rules, cfg.UseBuiltinRules())
		if err != nil {
			log.Printf("cliptui serve: %v", err)
		}
		return set
	}
}

// secureCopy copies, marked as concealed so neither cliptui nor other
// clipboard managers keep it: text piped in, or else the front app's
// selection (it presses ⌘C). With -clear it leaves a detached process
// behind that empties the clipboard later, unless something else was
// copied meanwhile.
func secureCopy(args []string) int {
	fs := flag.NewFlagSet("secure-copy", flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), `usage: cliptui secure-copy [-clear DURATION] [-wait DURATION] [-]
  cmd | cliptui secure-copy     copy cmd's output (one trailing newline dropped)
  cliptui secure-copy           copy the front app's selection (presses ⌘C)
  cmd | cliptui secure-copy -   wait for cmd however long it takes
`)
		fs.PrintDefaults()
	}
	clearIn := fs.Duration("clear", 0, "empty the clipboard after this long, if it still holds the secret (e.g. 30s; 0 = never)")
	wait := fs.Duration("wait", time.Second, "how long to wait for the front app to copy")
	fs.Parse(args)
	forceStdin := fs.Arg(0) == "-"
	if fs.NArg() > 1 || (fs.NArg() == 1 && !forceStdin) {
		fs.Usage()
		return 2
	}

	pause := securecopy.PauseFile(paths.DataDir())
	var n int
	text, piped, err := pipedInput(forceStdin)
	switch {
	case err != nil:
		err = fmt.Errorf("read stdin: %w", err)
	case piped && len(text) == 0:
		err = errors.New("nothing on stdin")
	case piped:
		n, err = securecopy.CopyText(pause, text)
	default:
		n, err = securecopy.Copy(securecopy.Options{PauseFile: pause, Wait: *wait})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "cliptui secure-copy:", err)
		return 1
	}
	if *clearIn > 0 {
		exe, err := os.Executable()
		if err == nil {
			cmd := exec.Command(exe, "_clear-after", strconv.Itoa(n), clearIn.String())
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			err = cmd.Start()
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "cliptui secure-copy: can't schedule the clear:", err)
			return 1
		}
	}
	return 0
}

// pipedGrace is how long a piped stdin may stay silent before it's taken
// for a hotkey tool's idle pipe (Hammerspoon's hs.task opens one and never
// writes to it) rather than input.
const pipedGrace = 200 * time.Millisecond

// pipedInput reads stdin when it's a pipe, a socket (libuv, so Neovim's
// vim.system, hands stdin over as one) or a file, minus one trailing
// newline. piped is false for a terminal, /dev/null, or a pipe that stays
// silent past pipedGrace, unless force says to wait for it.
func pipedInput(force bool) (text []byte, piped bool, err error) {
	fi, err := os.Stdin.Stat()
	if err != nil {
		return nil, false, nil
	}
	if !force && fi.Mode()&(os.ModeNamedPipe|os.ModeSocket) == 0 && !fi.Mode().IsRegular() {
		return nil, false, nil // a terminal or /dev/null: copy the selection
	}
	type result struct {
		b   []byte
		err error
	}
	first := make(chan result, 1)
	go func() {
		buf := make([]byte, 64<<10)
		n, err := os.Stdin.Read(buf)
		first <- result{buf[:n], err}
	}()
	var r result
	if force || hasTTY() {
		// Run from a shell pipeline: the command before us may take its
		// time (mix, a password CLI), so wait for it. Hotkey tools have
		// no controlling terminal, so their idle pipe still times out.
		r = <-first
	} else {
		select {
		case r = <-first:
		case <-time.After(pipedGrace):
			return nil, false, nil
		}
	}
	text = r.b
	if r.err == nil {
		rest, err := io.ReadAll(os.Stdin)
		if err != nil {
			return nil, true, err
		}
		text = append(text, rest...)
	} else if r.err != io.EOF {
		return nil, true, r.err
	}
	text = bytes.TrimSuffix(text, []byte("\n"))
	text = bytes.TrimSuffix(text, []byte("\r"))
	return text, true, nil
}

// hasTTY reports whether the process has a controlling terminal, as it
// does in a shell pipeline and doesn't when skhd or Hammerspoon runs it.
func hasTTY() bool {
	f, err := os.Open("/dev/tty")
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// clearAfter is secure-copy's detached helper: _clear-after COUNT DURATION.
func clearAfter(args []string) int {
	if len(args) != 2 {
		return 2
	}
	n, err1 := strconv.Atoi(args[0])
	d, err2 := time.ParseDuration(args[1])
	if err1 != nil || err2 != nil {
		return 2
	}
	time.Sleep(d)
	securecopy.ClearIf(n)
	return 0
}
