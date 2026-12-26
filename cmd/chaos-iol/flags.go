package main

import (
	"flag"
	"io"

	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/report"
)

// portfolioFlags are the flags that say where a portfolio comes from. The
// commands that analyze a portfolio share them, so they accept the same sources
// and reject the same mistakes.
type portfolioFlags struct {
	fixture *string
	file    *string
	stdin   *bool
}

func registerPortfolioFlags(fs *flag.FlagSet) portfolioFlags {
	return portfolioFlags{
		fixture: fs.String("fixture", "", "synthetic portfolio name"),
		file:    fs.String("file", "", "path of a portfolio in JSON (the format of examples/tech-heavy.json)"),
		stdin:   fs.Bool("stdin", false, "read a portfolio in JSON from the standard input"),
	}
}

// load reads and validates the portfolio from the one source that was named.
func (p portfolioFlags) load(stdin io.Reader) (domain.Portfolio, error) {
	raw, err := loadPortfolio(*p.fixture, *p.file, *p.stdin, stdin)
	if err != nil {
		return domain.Portfolio{}, err
	}
	return domain.NewPortfolio(raw)
}

// outputFlags are the flags that choose how a result is printed.
type outputFlags struct {
	json    *bool
	noColor *bool
	ascii   *bool
}

// registerOutputFlags adds --json, --no-color and --ascii. jsonHelp says what
// --json prints for the command.
func registerOutputFlags(fs *flag.FlagSet, jsonHelp string) outputFlags {
	return outputFlags{
		json:    fs.Bool("json", false, jsonHelp),
		noColor: fs.Bool("no-color", false, "never use color (also off when NO_COLOR is set, TERM is dumb, or the output is not a terminal)"),
		ascii:   fs.Bool("ascii", false, "draw the bars with # and + (automatic when TERM is dumb or the locale is not UTF-8)"),
	}
}

// terminal decides how the terminal report is drawn, from the terminal and the
// environment.
func (o outputFlags) terminal(isTTY bool, getenv func(string) string) report.TerminalOptions {
	return terminalOptions(isTTY, getenv, *o.noColor, *o.ascii)
}
