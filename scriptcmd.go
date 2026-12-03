package main

// `cliptui script [NAME [ARGS...]]`: run one of the scripts bundled in the
// binary (internal/scripts), so actions and on_copy hooks can use them
// without a copy in ~/.config/cliptui:
//
//	cmd = "~/.local/bin/cliptui script upload-s3"
//
// The script gets cliptui's stdin, stdout, stderr and environment (so the
// clip and $CLIPTUI_* pass straight through), plus the [env] table from
// actions.toml for its settings. With no NAME it lists the scripts.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"

	"cliptui/internal/config"
	"cliptui/internal/scripts"
)

func runScript(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println("usage: cliptui script NAME [ARGS...]\n\nbundled scripts:")
		for _, name := range scripts.Names() {
			src, _ := scripts.Source(name)
			fmt.Printf("  %-20s %s\n", name, scripts.Summary(src))
		}
		return 0
	}

	name := args[0]
	src, ok := scripts.Source(name)
	if !ok {
		fmt.Fprintf(os.Stderr, "cliptui script: no bundled script %q (cliptui script lists them)\n", name)
		return 2
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "cliptui script:", err)
		return 1
	}

	// sh -c SRC $0 ARGS...: $0 names the script in sh's own error messages
	cmd := exec.Command("sh", append([]string{"-c", src, "cliptui-" + name}, args[1:]...)...)
	cmd.Env = scriptEnv(os.Environ(), cfg.Env)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "cliptui script:", err)
		return 1
	}
	return 0
}

// scriptEnv adds the [env] settings to environ. They only fill in what
// isn't set already, so a one-off `VAR=x cliptui script ...` still wins.
func scriptEnv(environ []string, settings map[string]string) []string {
	set := make(map[string]bool, len(environ))
	for _, kv := range environ {
		for i := 0; i < len(kv); i++ {
			if kv[i] == '=' {
				set[kv[:i]] = true
				break
			}
		}
	}
	keys := make([]string, 0, len(settings))
	for k := range settings {
		keys = append(keys, k)
	}
	sort.Strings(keys) // stable order, for tests and readable `env` output
	out := append([]string(nil), environ...)
	for _, k := range keys {
		if !set[k] {
			out = append(out, k+"="+settings[k])
		}
	}
	return out
}
