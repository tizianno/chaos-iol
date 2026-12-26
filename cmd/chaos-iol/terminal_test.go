package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(pairs ...string) func(string) string {
	m := map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[pairs[i]] = pairs[i+1]
	}
	return func(k string) string { return m[k] }
}

// Bug it catches: color in a pipe or a log, color for a user who asked for none,
// and block characters on a terminal that cannot draw them.
func TestTerminalOptions(t *testing.T) {
	t.Parallel()
	utf8 := []string{"LANG", "en_US.UTF-8"}
	tests := []struct {
		name      string
		isTTY     bool
		env       []string
		noColor   bool
		ascii     bool
		wantColor bool
		wantASCII bool
	}{
		{name: "a terminal with UTF-8 gets color and block bars", isTTY: true, env: utf8, wantColor: true},
		{name: "a pipe gets no color", isTTY: false, env: utf8},
		{name: "NO_COLOR set to a value turns color off", isTTY: true, env: append([]string{"NO_COLOR", "1"}, utf8...)},
		{name: "NO_COLOR set but empty does not count", isTTY: true, env: append([]string{"NO_COLOR", ""}, utf8...), wantColor: true},
		{name: "--no-color turns color off", isTTY: true, env: utf8, noColor: true},
		{name: "a dumb terminal gets neither color nor block bars", isTTY: true, env: []string{"TERM", "dumb", "LANG", "en_US.UTF-8"}, wantASCII: true},
		{name: "--ascii forces ASCII bars and keeps the color", isTTY: true, env: utf8, ascii: true, wantColor: true, wantASCII: true},
		{name: "no locale set means ASCII", isTTY: true, wantColor: true, wantASCII: true},
		{name: "LANG=C means ASCII", isTTY: true, env: []string{"LANG", "C"}, wantColor: true, wantASCII: true},
		{name: "LANG=POSIX means ASCII", isTTY: true, env: []string{"LANG", "POSIX"}, wantColor: true, wantASCII: true},
		{name: "utf8 without the hyphen is UTF-8", isTTY: true, env: []string{"LANG", "en_US.utf8"}, wantColor: true},
		{name: "the check is case-insensitive", isTTY: true, env: []string{"LANG", "C.Utf-8"}, wantColor: true},
		{name: "LC_ALL beats LANG", isTTY: true, env: []string{"LC_ALL", "C", "LANG", "en_US.UTF-8"}, wantColor: true, wantASCII: true},
		{name: "LC_ALL beats LANG the other way", isTTY: true, env: []string{"LC_ALL", "en_US.UTF-8", "LANG", "C"}, wantColor: true},
		{name: "LC_CTYPE beats LANG", isTTY: true, env: []string{"LC_CTYPE", "en_US.UTF-8", "LANG", "C"}, wantColor: true},
		{name: "LC_ALL beats LC_CTYPE", isTTY: true, env: []string{"LC_ALL", "C", "LC_CTYPE", "en_US.UTF-8"}, wantColor: true, wantASCII: true},
		{name: "an empty LC_ALL is skipped", isTTY: true, env: []string{"LC_ALL", "", "LANG", "en_US.UTF-8"}, wantColor: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := terminalOptions(tt.isTTY, env(tt.env...), tt.noColor, tt.ascii)
			if got.Color != tt.wantColor || got.ASCII != tt.wantASCII {
				t.Errorf("terminalOptions() = color %v, ascii %v; want color %v, ascii %v", got.Color, got.ASCII, tt.wantColor, tt.wantASCII)
			}
		})
	}
}

func TestIsTerminal(t *testing.T) {
	t.Parallel()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() error = %v; want nil", err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	if isTerminal(w) {
		t.Error("isTerminal(pipe) = true; want false")
	}
	file, err := os.Create(filepath.Join(t.TempDir(), "out.txt"))
	if err != nil {
		t.Fatalf("os.Create() error = %v; want nil", err)
	}
	t.Cleanup(func() { _ = file.Close() })
	if isTerminal(file) {
		t.Error("isTerminal(regular file) = true; want false")
	}
}

// The whole path from the environment to the text: a locale decides the bars, a
// flag overrides it, and a buffer is never a terminal, so there is no color.
func TestAttackBarsFollowTheLocaleAndFlags(t *testing.T) {
	tests := []struct {
		name      string
		lcAll     string
		args      []string
		wantBlock bool
	}{
		{name: "UTF-8 locale draws blocks", lcAll: "C.UTF-8", wantBlock: true},
		{name: "C locale falls back to ASCII", lcAll: "C"},
		{name: "--ascii wins over a UTF-8 locale", lcAll: "C.UTF-8", args: []string{"--ascii"}},
		{name: "--no-color keeps the blocks", lcAll: "C.UTF-8", args: []string{"--no-color"}, wantBlock: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LC_ALL", tt.lcAll)
			t.Setenv("TERM", "xterm")
			t.Setenv("NO_COLOR", "")
			var stdout, stderr bytes.Buffer
			args := append([]string{"attack", "--fixture", "tech-heavy"}, tt.args...)
			if got := run(t.Context(), args, &stdout, &stderr); got != exitOK {
				t.Fatalf("run(%v) = %d; want %d; stderr = %s", args, got, exitOK, stderr.String())
			}
			out := stdout.String()
			if strings.Contains(out, "\x1b") {
				t.Error("the output has color although stdout is a buffer")
			}
			if hasBlock := strings.Contains(out, "\u2588"); hasBlock != tt.wantBlock {
				t.Errorf("output has block bars = %v; want %v", hasBlock, tt.wantBlock)
			}
			if !tt.wantBlock && !strings.Contains(out, "############") {
				t.Errorf("output has no ASCII bar:\n%s", out)
			}
		})
	}
}

// On a terminal the color comes on by itself and goes off for the reasons the
// user can give: --no-color, NO_COLOR, or a dumb terminal. The severity labels
// stay in the text in every case.
func TestAttackColorOnATerminal(t *testing.T) {
	tests := []struct {
		name      string
		term      string
		noColor   string
		args      []string
		wantColor bool
	}{
		{name: "a terminal gets color", term: "xterm", wantColor: true},
		{name: "--no-color turns it off", term: "xterm", args: []string{"--no-color"}},
		{name: "NO_COLOR turns it off", term: "xterm", noColor: "1"},
		{name: "a dumb terminal gets none", term: "dumb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LC_ALL", "C.UTF-8")
			t.Setenv("TERM", tt.term)
			t.Setenv("NO_COLOR", tt.noColor)
			var stdout, stderr bytes.Buffer
			args := append([]string{"--fixture", "tech-heavy"}, tt.args...)
			if got := attack(t.Context(), args, strings.NewReader(""), &stdout, &stderr, true); got != exitOK {
				t.Fatalf("attack(%v) = %d; want %d; stderr = %s", args, got, exitOK, stderr.String())
			}
			out := stdout.String()
			if hasColor := strings.Contains(out, "\x1b["); hasColor != tt.wantColor {
				t.Errorf("output has color = %v; want %v", hasColor, tt.wantColor)
			}
			if !strings.Contains(out, "[CRITICAL]") {
				t.Error("the output has no [CRITICAL] label; the level must be in the text, not only in the color")
			}
		})
	}
}
