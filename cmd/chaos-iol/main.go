// Command chaos-iol stress-tests a portfolio and proposes hedges. It runs as
// an MCP server over stdio (serve) or as an offline CLI.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

// version is set at build time with -ldflags.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run is the whole CLI, testable without os.Exit. Exit codes: 0 success,
// 1 runtime error, 2 usage or invalid input.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: chaos-iol serve|attack|scenarios|version")
		return 2
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(stdout, version)
		return 0
	case "serve", "attack", "scenarios":
		fmt.Fprintf(stderr, "chaos-iol %s: not implemented\n", args[0])
		return 1
	default:
		fmt.Fprintf(stderr, "chaos-iol: unknown subcommand %q\n", args[0])
		return 2
	}
}
