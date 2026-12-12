package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Made-up values that must never reach stderr.
const (
	leakSymbol = "ZZSECRET1"
	leakAmount = "123456.78"
	leakCash   = "98765.43"
)

// stdioClient drives the built binary line by line.
type stdioClient struct {
	t     *testing.T
	stdin interface{ Write([]byte) (int, error) }
	lines chan string
	raw   []string
}

// send writes one JSON-RPC message followed by a newline.
func (c *stdioClient) send(msg string) {
	c.t.Helper()
	if _, err := c.stdin.Write([]byte(msg + "\n")); err != nil {
		c.t.Fatalf("write to stdin: %v", err)
	}
}

// await returns the response with the given id, recording every line it reads.
func (c *stdioClient) await(id int) map[string]any {
	c.t.Helper()
	timeout := time.After(20 * time.Second)
	for {
		select {
		case line, ok := <-c.lines:
			if !ok {
				c.t.Fatalf("stdout closed before response %d", id)
			}
			c.raw = append(c.raw, line)
			var msg map[string]any
			if err := json.Unmarshal([]byte(line), &msg); err != nil {
				c.t.Fatalf("stdout line is not JSON: %v", err)
			}
			if got, ok := msg["id"].(float64); ok && int(got) == id {
				return msg
			}
		case <-timeout:
			c.t.Fatalf("no response %d within 20s", id)
		}
	}
}

// TestServeStdioWritesOnlyJSONRPC builds the real binary and runs one session
// to catch anything but JSON-RPC on stdout and any portfolio data on stderr.
func TestServeStdioWritesOnlyJSONRPC(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	bin := filepath.Join(t.TempDir(), "chaos-iol")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	cmd := exec.Command(bin, "serve")
	cmd.Env = append(cmd.Environ(),
		"CHAOS_LOG_LEVEL=debug",
		"CHAOS_REPORT_DIR="+t.TempDir(),
		"PORT=",
		"CHAOS_HTTP_TOKEN=",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatalf("start binary: %v", err)
	}
	done := make(chan error, 1)
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			if killErr := cmd.Process.Kill(); killErr != nil {
				t.Logf("kill binary: %v", killErr)
			}
		}
	})

	lines := make(chan string, 64)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	c := &stdioClient{t: t, stdin: stdin, lines: lines}

	c.send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"0"}}}`)
	if msg := c.await(1); msg["error"] != nil {
		t.Fatalf("initialize error = %v; want none", msg["error"])
	}
	c.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	c.send(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	list := c.await(2)
	result, _ := list["result"].(map[string]any)
	tools, _ := result["tools"].([]any)
	if len(tools) != 4 {
		t.Errorf("tools/list returned %d tools; want 4", len(tools))
	}

	call := fmt.Sprintf(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"run_chaos_attack","arguments":{`+
		`"positions":[{"symbol":%q,"quantity":"10","market_value":%q,"currency":"USD"}],`+
		`"cash_usd":%q,"fx_rate_ccl":"1762.00"}}}`, leakSymbol, leakAmount, leakCash)
	c.send(call)
	attack := c.await(3)
	if attack["error"] != nil {
		t.Fatalf("run_chaos_attack protocol error = %v; want none", attack["error"])
	}
	res, _ := attack["result"].(map[string]any)
	if isErr, _ := res["isError"].(bool); isErr {
		t.Fatalf("run_chaos_attack returned a tool error: %v", res["content"])
	}

	if err = stdin.Close(); err != nil {
		t.Fatalf("close stdin: %v", err)
	}
	// Drain stdout to EOF before Wait, which closes the pipe.
	drained := time.After(10 * time.Second)
drain:
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				break drain
			}
			c.raw = append(c.raw, line)
		case <-drained:
			t.Fatal("stdout stayed open 10s after closing stdin")
		}
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			t.Errorf("exit code = %d; want 0", exitErr.ExitCode())
		} else if err != nil {
			t.Errorf("wait: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("binary did not exit within 10s of closing stdin")
	}

	for _, line := range c.raw {
		var msg struct {
			JSONRPC string `json:"jsonrpc"`
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil || msg.JSONRPC != "2.0" {
			t.Errorf("stdout line is not JSON-RPC: %.80q", line)
		}
	}
	if stderr.Len() == 0 {
		t.Error("stderr is empty; want log lines so a leak would be visible")
	}
	for _, secret := range []string{leakSymbol, leakAmount, leakCash} {
		if strings.Contains(stderr.String(), secret) {
			t.Errorf("stderr contains %q from the request", secret)
		}
	}
}
