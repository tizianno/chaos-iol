package main

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"testing"
	"time"
)

// A wrong exit code breaks the Makefile and any script that runs the CLI.
func TestRunExitCodes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
		want int
	}{
		{name: "no subcommand", args: nil, want: exitUsage},
		{name: "unknown subcommand", args: []string{"attak"}, want: exitUsage},
		{name: "version", args: []string{"version"}, want: exitOK},
		{name: "attack needs a fixture", args: []string{"attack"}, want: exitUsage},
		{name: "attack rejects an unknown fixture", args: []string{"attack", "--fixture", "nope"}, want: exitUsage},
		{name: "attack rejects an unknown flag", args: []string{"attack", "--nope"}, want: exitUsage},
		{name: "scenarios rejects extra args", args: []string{"scenarios", "extra"}, want: exitUsage},
		{name: "serve rejects a non-positive timeout", args: []string{"serve", "--timeout", "0s"}, want: exitUsage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			if got := run(t.Context(), tt.args, &stdout, &stderr); got != tt.want {
				t.Fatalf("run(%v) = %d; want %d; stderr = %s", tt.args, got, tt.want, stderr.String())
			}
		})
	}
}

// Version output is what CI and the demo print, so it must reach stdout.
func TestVersionWritesToStdout(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	if got := run(t.Context(), []string{"version"}, &stdout, &stderr); got != exitOK {
		t.Fatalf("run(version) = %d; want %d", got, exitOK)
	}
	if stdout.String() != version+"\n" {
		t.Errorf("stdout = %q; want %q", stdout.String(), version+"\n")
	}
}

// An HTTP server with no token would expose portfolios to anyone with the URL.
func TestHTTPSettings(t *testing.T) {
	t.Parallel()

	const goodToken = "0123456789abcdef0123456789abcdef"
	tests := []struct {
		name    string
		flag    string
		noAuth  bool
		env     map[string]string
		want    string
		token   string
		wantErr bool
	}{
		{name: "stdio by default", want: ""},
		{name: "PORT enables http", env: map[string]string{"PORT": "8080", "CHAOS_HTTP_TOKEN": goodToken}, want: ":8080", token: goodToken},
		{name: "flag wins over PORT", flag: ":9000", env: map[string]string{"PORT": "8080", "CHAOS_HTTP_TOKEN": goodToken}, want: ":9000", token: goodToken},
		{name: "token required", flag: ":9000", wantErr: true},
		{name: "token too short", flag: ":9000", env: map[string]string{"CHAOS_HTTP_TOKEN": "short"}, wantErr: true},
		{name: "no auth is explicit", flag: ":9000", noAuth: true, want: ":9000"},
		{name: "no auth with a token is ambiguous", flag: ":9000", noAuth: true, env: map[string]string{"CHAOS_HTTP_TOKEN": goodToken}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			getenv := func(k string) string { return tt.env[k] }
			addr, token, err := httpSettings(tt.flag, tt.noAuth, getenv)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("httpSettings() error = nil; want an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("httpSettings() error = %v; want nil", err)
			}
			if addr != tt.want {
				t.Errorf("addr = %q; want %q", addr, tt.want)
			}
			if token != tt.token {
				t.Errorf("token = %q; want %q", token, tt.token)
			}
		})
	}
}

// A bad environment value must fail closed instead of silently using a default.
func TestDefaultConfigReadsTheEnvironment(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		env       map[string]string
		want      config
		wantErr   bool
		wantLevel string
	}{
		{name: "empty uses defaults", want: config{Timeout: 5 * time.Second}},
		{name: "timeout", env: map[string]string{"CHAOS_TIMEOUT": "12s"}, want: config{Timeout: 12 * time.Second}},
		{name: "bad timeout", env: map[string]string{"CHAOS_TIMEOUT": "soon"}, wantErr: true},
		{name: "report dir", env: map[string]string{"CHAOS_REPORT_DIR": "/tmp/reports"}, want: config{Timeout: 5 * time.Second, ReportDir: "/tmp/reports"}},
		{name: "log level", env: map[string]string{"CHAOS_LOG_LEVEL": "debug"}, wantLevel: "DEBUG"},
		{name: "bad log level", env: map[string]string{"CHAOS_LOG_LEVEL": "loud"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			getenv := func(k string) string { return tt.env[k] }
			cfg, err := defaultConfig(getenv)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("defaultConfig() error = nil; want an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("defaultConfig() error = %v; want nil", err)
			}
			if tt.want.Timeout != 0 && cfg.Timeout != tt.want.Timeout {
				t.Errorf("Timeout = %s; want %s", cfg.Timeout, tt.want.Timeout)
			}
			if tt.want.ReportDir != "" && cfg.ReportDir != tt.want.ReportDir {
				t.Errorf("ReportDir = %q; want %q", cfg.ReportDir, tt.want.ReportDir)
			}
			if tt.wantLevel != "" && cfg.LogLevel.String() != tt.wantLevel {
				t.Errorf("LogLevel = %s; want %s", cfg.LogLevel, tt.wantLevel)
			}
			if cfg.Workers <= 0 {
				t.Errorf("Workers = %d; want positive", cfg.Workers)
			}
		})
	}
}

// The hosted server returns the report inline, so HTTP mode must start even
// when the report directory cannot be opened; touching that directory would
// also break the rule that the HTTP tool writes no file.
func TestHTTPModeDoesNotOpenTheReportDirectory(t *testing.T) {
	t.Parallel()

	cfg := config{
		Timeout:   5 * time.Second,
		Workers:   1,
		ReportDir: filepath.Join(t.TempDir(), "never-created"),
		LogLevel:  slog.LevelInfo,
	}
	srv, err := newMCPServer(cfg, slog.New(slog.DiscardHandler), true)
	if err != nil {
		t.Fatalf("newMCPServer(http) error = %v; want nil", err)
	}
	if srv == nil {
		t.Fatal("newMCPServer(http) = nil; want a server")
	}
}
