package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/antidote"
	"github.com/tizianno/chaos-iol/internal/catalog"
	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
	"github.com/tizianno/chaos-iol/internal/report"
)

// runAntidote searches for hedges for a portfolio and prints them.
func runAntidote(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	file, isFile := stdout.(*os.File)
	return antidoteCommand(ctx, args, os.Stdin, stdout, stderr, isFile && isTerminal(file))
}

// antidoteCommand is runAntidote with the standard input and the terminal check
// given by the caller, as in attack.
//
// The result is a proposal and never an order: nothing here buys or sells, and
// the report says so. A portfolio that needs no hedge, or that has no viable
// hedge, is a valid result and exits with 0.
func antidoteCommand(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, isTTY bool) int {
	cfg, cfgErr := defaultConfig(os.Getenv)
	if cfgErr != nil {
		fmt.Fprintf(stderr, "chaos-iol antidote: %v\n", cfgErr)
		return exitUsage
	}
	fs := flag.NewFlagSet("chaos-iol antidote", flag.ContinueOnError)
	fs.SetOutput(stderr)
	registerConfig(fs, &cfg)
	source := registerPortfolioFlags(fs)
	out := registerOutputFlags(fs, "print the hedge result as JSON, the same as find_antidote")
	mode := fs.String("mode", "", "CASH_INJECTION (new money) or ZERO_CASH_SWAP (move existing value); required")
	target := fs.Float64("target", domain.DefaultTargetMaxDrawdown, "loss the worst scenario must reach, as a fraction between -1 and 0")
	budget := fs.String("budget", "", "most to spend, in USD (default: no cap; 0 is a cap of zero)")
	var quotes quoteFlag
	fs.Var(&quotes, "quote", "price of one unit as SYMBOL=PRICE:CURRENCY, such as GLD=185.50:USD; repeat it or separate with commas")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if err := validateConfig(cfg); err != nil {
		fmt.Fprintf(stderr, "chaos-iol antidote: %v\n", err)
		return exitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "chaos-iol antidote: unexpected argument %q\n", fs.Arg(0))
		return exitUsage
	}
	hedgeReq, err := hedgeRequest(fs, *mode, *target, *budget, quotes.quotes)
	if err != nil {
		fmt.Fprintf(stderr, "chaos-iol antidote: %v\n", err)
		return exitUsage
	}
	p, err := source.load(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "chaos-iol antidote: %v\n", err)
		return exitUsage
	}
	attackReq, err := domain.NewAttackRequest(domain.AttackRequest{})
	if err != nil {
		fmt.Fprintf(stderr, "chaos-iol antidote: %v\n", err)
		return exitUsage
	}

	logger := newLogger(stderr, cfg.LogLevel)
	cat, err := catalog.Load()
	if err != nil {
		logger.Error("load catalog", "error", err)
		return exitRuntime
	}
	eng := engine.New(cat.Scenarios(), cat, cfg.Timeout, cfg.Workers, logger)
	attackRes, err := eng.Run(ctx, p, attackReq)
	if err != nil {
		logger.Error("run attack", "error", err)
		return exitRuntime
	}
	result, err := antidote.New(eng, cat, cat.Antidotes(), logger).Find(ctx, p, hedgeReq)
	if err != nil {
		logger.Error("find antidote", "error", err)
		return exitRuntime
	}

	if *out.json {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err = enc.Encode(result); err != nil {
			logger.Error("encode result", "error", err)
			return exitRuntime
		}
		return exitOK
	}
	text, err := report.RenderTerminal(domain.ReportData{Attack: attackRes, Antidote: &result}, out.terminal(isTTY, os.Getenv))
	if err != nil {
		logger.Error("render terminal report", "error", err)
		return exitRuntime
	}
	if _, err := fmt.Fprint(stdout, text); err != nil {
		logger.Error("write report", "error", err)
		return exitRuntime
	}
	return exitOK
}

// hedgeRequest builds the validated request from the flags. Two things the
// domain would let through are refused here, because on a command line they are
// almost surely mistakes: a target of exactly 0, which the domain reads as "use
// the default", and an empty --budget, which is not a number.
func hedgeRequest(fs *flag.FlagSet, mode string, target float64, budget string, quotes []domain.Quote) (domain.AntidoteRequest, error) {
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if set["target"] && target == 0 {
		return domain.AntidoteRequest{}, fmt.Errorf("--target 0 is not a loss to aim for; use a fraction between -1 and 0, such as %v", domain.DefaultTargetMaxDrawdown)
	}
	req := domain.AntidoteRequest{Mode: domain.Mode(mode), TargetMaxDrawdown: target, Quotes: quotes}
	if set["budget"] {
		amount, err := decimal.NewFromString(strings.TrimSpace(budget))
		if err != nil {
			return domain.AntidoteRequest{}, fmt.Errorf("--budget %q is not a number", budget)
		}
		req.MaxBudgetUSD = &amount
	}
	return domain.NewAntidoteRequest(req)
}

// quoteFlag collects the --quote values: each one is SYMBOL=PRICE:CURRENCY, and
// a single value may hold several separated by commas.
type quoteFlag struct {
	quotes []domain.Quote
}

func (q *quoteFlag) String() string {
	if q == nil {
		return ""
	}
	parts := make([]string, len(q.quotes))
	for i, quote := range q.quotes {
		parts[i] = fmt.Sprintf("%s=%s:%s", quote.Symbol, quote.Price, quote.Currency)
	}
	return strings.Join(parts, ",")
}

func (q *quoteFlag) Set(value string) error {
	for _, part := range strings.Split(value, ",") {
		quote, err := parseQuote(strings.TrimSpace(part))
		if err != nil {
			return err
		}
		q.quotes = append(q.quotes, quote)
	}
	return nil
}

// parseQuote reads SYMBOL=PRICE:CURRENCY. The currency has no default, because
// an asset such as a CEDEAR is quoted in both pesos and dollars. It only checks
// the shape: the symbol, the limits of the price, and duplicates are validated by
// domain.NewAntidoteRequest.
func parseQuote(s string) (domain.Quote, error) {
	const want = "want SYMBOL=PRICE:CURRENCY, such as GLD=185.50:USD"
	symbol, rest, ok := strings.Cut(s, "=")
	price, currency, _ := strings.Cut(rest, ":")
	if !ok || strings.TrimSpace(symbol) == "" || strings.TrimSpace(price) == "" || strings.TrimSpace(currency) == "" {
		return domain.Quote{}, fmt.Errorf("quote %q: %s", s, want)
	}
	amount, err := decimal.NewFromString(strings.TrimSpace(price))
	if err != nil {
		return domain.Quote{}, fmt.Errorf("quote %q: the price is not a number; %s", s, want)
	}
	cur := domain.Currency(strings.ToUpper(strings.TrimSpace(currency)))
	if cur != domain.ARS && cur != domain.USD {
		return domain.Quote{}, fmt.Errorf("quote %q: the currency must be ARS or USD", s)
	}
	return domain.Quote{Symbol: strings.TrimSpace(symbol), Price: amount, Currency: cur}, nil
}
