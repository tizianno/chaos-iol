package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/antidote"
	"github.com/tizianno/chaos-iol/internal/catalog"
	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
)

func antidoteRun(t *testing.T, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = antidoteCommand(t.Context(), args, strings.NewReader(stdin), &out, &errOut, false)
	return out.String(), errOut.String(), code
}

// hedgeJSON runs the command on the example portfolio with --json and decodes
// the result strictly, as a client of find_antidote would.
func hedgeJSON(t *testing.T, args ...string) domain.AntidoteResult {
	t.Helper()
	all := append([]string{"--file", examplePath, "--json"}, args...)
	stdout, stderr, code := antidoteRun(t, "", all...)
	if code != exitOK {
		t.Fatalf("antidote %v = %d; stderr = %s", all, code, stderr)
	}
	var res domain.AntidoteResult
	dec := json.NewDecoder(strings.NewReader(stdout))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&res); err != nil {
		t.Fatalf("decode antidote --json: %v\n%s", err, stdout)
	}
	return res
}

func targetAfter(t *testing.T, p domain.Proposal) float64 {
	t.Helper()
	for _, row := range p.Matrix {
		if row.ScenarioID == p.TargetScenarioID {
			return row.DrawdownAfter
		}
	}
	t.Fatalf("proposal %s has no matrix row for %s", p.Antidote, p.TargetScenarioID)
	return 0
}

func amount(p domain.Proposal) float64 {
	v, _ := p.AmountUSD.Float64()
	return v
}

// The numbers of the README, now from the command line. In us_tech_crash the six
// tickers lose 1900.26 of 10000 and GLD returns +0.0015, so with new money:
// (-1900.26 + 0.0015 C) / (10000 + C) = -0.08 gives C = 1100.26 / 0.0815 = 13500.1227.
// Selling 1000 of NVDA (return -0.2835) into GLD gains 1000 * 0.2850 = 285, so
// the loss goes to 1615.26: -0.161526, and the swap is partial.
func TestAntidoteMatchesTheReadme(t *testing.T) {
	t.Parallel()
	injection := hedgeJSON(t, "--mode", "CASH_INJECTION")
	if injection.Status != domain.StatusProposals || len(injection.Proposals) == 0 {
		t.Fatalf("injection = %s with %d proposals; want PROPOSALS", injection.Status, len(injection.Proposals))
	}
	first := injection.Proposals[0]
	if first.Antidote != "GLD" || first.Partial || math.Abs(amount(first)-13500.1227) > 0.01 || math.Abs(targetAfter(t, first)+0.08) > 1e-6 {
		t.Errorf("injection first = %s %s partial %v after %v; want a complete GLD hedge of 13500.12 reaching -0.08", first.Antidote, first.AmountUSD, first.Partial, targetAfter(t, first))
	}

	swap := hedgeJSON(t, "--mode", "ZERO_CASH_SWAP")
	if len(swap.Proposals) == 0 {
		t.Fatal("swap has no proposals")
	}
	s := swap.Proposals[0]
	if s.Antidote != "GLD" || s.SourceSymbol != "NVDA" || !s.Partial || !s.SellQuantity.Equal(decimal.NewFromInt(5)) || math.Abs(targetAfter(t, s)+0.161526) > 1e-6 {
		t.Errorf("swap first = %s from %s partial %v sells %s after %v; want a partial swap of 5 NVDA into GLD to -0.161526", s.Antidote, s.SourceSymbol, s.Partial, s.SellQuantity, targetAfter(t, s))
	}
}

// Bug it catches: a command that maps the flags to the request differently from
// the MCP tool. The optimizer is run directly with the same request, and its
// JSON must be the command's JSON, byte for byte.
func TestAntidoteJSONIsWhatFindAntidoteReturns(t *testing.T) {
	t.Parallel()
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load() error = %v; want nil", err)
	}
	cases := []struct {
		name string
		args []string
		req  domain.AntidoteRequest
	}{
		{"injection", []string{"--mode", "CASH_INJECTION"}, domain.AntidoteRequest{Mode: domain.ModeCashInjection}},
		{"swap with a target and a budget", []string{"--mode", "ZERO_CASH_SWAP", "--target", "-0.1", "--budget", "300"},
			domain.AntidoteRequest{Mode: domain.ModeZeroCashSwap, TargetMaxDrawdown: -0.1, MaxBudgetUSD: ptr(decimal.NewFromInt(300))}},
	}
	raw, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatalf("read the example: %v", err)
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, code := antidoteRun(t, "", append([]string{"--file", examplePath, "--json"}, tt.args...)...)
			if code != exitOK {
				t.Fatalf("antidote = %d; stderr = %s", code, stderr)
			}
			rp, err := readPortfolio(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("readPortfolio: %v", err)
			}
			p, err := domain.NewPortfolio(rp)
			if err != nil {
				t.Fatalf("NewPortfolio: %v", err)
			}
			req, err := domain.NewAntidoteRequest(tt.req)
			if err != nil {
				t.Fatalf("NewAntidoteRequest: %v", err)
			}
			eng := engine.New(cat.Scenarios(), cat, 5*time.Second, 4, nil)
			want, err := antidote.New(eng, cat, cat.Antidotes(), nil).Find(t.Context(), p, req)
			if err != nil {
				t.Fatalf("Find: %v", err)
			}
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetIndent("", "  ")
			if err := enc.Encode(want); err != nil {
				t.Fatalf("encode: %v", err)
			}
			if stdout != buf.String() {
				t.Errorf("antidote --json differs from the result of Find with the same request")
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestAntidoteSourcesGiveTheSameResult(t *testing.T) {
	t.Parallel()
	example, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatalf("read the example: %v", err)
	}
	fromFixture, stderr, code := antidoteRun(t, "", "--fixture", "tech-heavy", "--mode", "CASH_INJECTION", "--json")
	if code != exitOK {
		t.Fatalf("--fixture = %d; stderr = %s", code, stderr)
	}
	fromFile, stderr, code := antidoteRun(t, "", "--file", examplePath, "--mode", "CASH_INJECTION", "--json")
	if code != exitOK {
		t.Fatalf("--file = %d; stderr = %s", code, stderr)
	}
	fromStdin, stderr, code := antidoteRun(t, string(example), "--stdin", "--mode", "CASH_INJECTION", "--json")
	if code != exitOK {
		t.Fatalf("--stdin = %d; stderr = %s", code, stderr)
	}
	if fromFile != fromFixture || fromStdin != fromFixture {
		t.Error("--file, --stdin and --fixture gave different hedges for the same portfolio")
	}
}

// Bug it catches: a budget of zero read as "no budget". A zero cap leaves
// nothing to spend; no flag means no cap. A cap of 5000 makes the hedge partial:
// (-1900.26 + 0.0015 * 5000) / (10000 + 5000) = -0.126184.
func TestAntidoteBudget(t *testing.T) {
	t.Parallel()
	if res := hedgeJSON(t, "--mode", "CASH_INJECTION"); res.Status != domain.StatusProposals {
		t.Fatalf("no --budget = %s; want PROPOSALS, because no flag is no cap", res.Status)
	}
	zero := hedgeJSON(t, "--mode", "CASH_INJECTION", "--budget", "0")
	if zero.Status != domain.StatusNoViableAntidote || !strings.Contains(zero.Reason, "the budget leaves nothing to spend") || len(zero.Proposals) != 0 {
		t.Errorf("--budget 0 = %s %q with %d proposals; want NO_VIABLE_ANTIDOTE for a budget of zero", zero.Status, zero.Reason, len(zero.Proposals))
	}
	capped := hedgeJSON(t, "--mode", "CASH_INJECTION", "--budget", "5000")
	if len(capped.Proposals) == 0 {
		t.Fatal("--budget 5000 has no proposals")
	}
	for _, p := range capped.Proposals {
		if !p.Partial || amount(p) > 5000 {
			t.Errorf("%s: partial %v, amount %s; want a partial hedge within 5000", p.Antidote, p.Partial, p.AmountUSD)
		}
	}
	if first := capped.Proposals[0]; first.Antidote != "GLD" || math.Abs(targetAfter(t, first)+0.126184) > 1e-6 {
		t.Errorf("--budget 5000 first = %s after %v; want GLD at -0.126184", first.Antidote, targetAfter(t, first))
	}
}

// With a target of -0.15: (-1900.26 + 0.0015 C) / (10000 + C) = -0.15 gives
// C = 400.26 / 0.1515 = 2641.98.
func TestAntidoteTarget(t *testing.T) {
	t.Parallel()
	res := hedgeJSON(t, "--mode", "CASH_INJECTION", "--target", "-0.15")
	if len(res.Proposals) == 0 || res.Proposals[0].Antidote != "GLD" || math.Abs(amount(res.Proposals[0])-2641.98) > 0.01 {
		t.Errorf("--target -0.15 = %+v; want GLD for 2641.98", res.Proposals)
	}
	// A target the portfolio already meets needs no hedge, and exits with 0.
	if res := hedgeJSON(t, "--mode", "CASH_INJECTION", "--target", "-0.5"); res.Status != domain.StatusNoHedgeNeeded {
		t.Errorf("--target -0.5 = %s; want NO_HEDGE_NEEDED", res.Status)
	}
}

func TestAntidoteWithQuotes(t *testing.T) {
	t.Parallel()
	// A swap of 1000 into GLD. At 0.01 USD that is 100000 units, and a quote in
	// pesos at the rate of 1762 (17.62 ARS) is the same price.
	for _, quote := range []string{"GLD=0.01:USD", "GLD=17.62:ARS", "gld=0.01:usd"} {
		first := hedgeJSON(t, "--mode", "ZERO_CASH_SWAP", "--quote", quote).Proposals[0]
		if first.QuantityRequiresQuote || !first.EstimatedQuantity.Equal(decimal.NewFromInt(100000)) || !first.QuotePriceUsed.Equal(decimal.RequireFromString("0.01")) {
			t.Errorf("--quote %s: quantity %s, quote used %s, requires quote %v; want 100000 units at 0.01", quote, first.EstimatedQuantity, first.QuotePriceUsed, first.QuantityRequiresQuote)
		}
	}
	// At 150 USD only 6 whole units fit in 1000: 900 is spent, 100 stays as cash,
	// and the loss goes to 1900.26 - 1000 * 0.2835 - 900 * 0.0015 = 1615.41.
	first := hedgeJSON(t, "--mode", "ZERO_CASH_SWAP", "--quote", "GLD=150:USD").Proposals[0]
	if !first.EstimatedQuantity.Equal(decimal.NewFromInt(6)) || !first.ResidualAmount.Equal(decimal.NewFromInt(100)) || math.Abs(targetAfter(t, first)+0.161541) > 1e-6 {
		t.Errorf("--quote GLD=150:USD = %s units, %s left, after %v; want 6 units, 100 left, -0.161541", first.EstimatedQuantity, first.ResidualAmount, targetAfter(t, first))
	}
	// Without a quote the quantity is not invented.
	if first := hedgeJSON(t, "--mode", "ZERO_CASH_SWAP").Proposals[0]; !first.QuantityRequiresQuote || !first.EstimatedQuantity.IsZero() {
		t.Errorf("without a quote: quantity %s, requires quote %v; want 0 and true", first.EstimatedQuantity, first.QuantityRequiresQuote)
	}
	// Several quotes, repeated and separated by commas, are the same as one list.
	a := hedgeJSON(t, "--mode", "ZERO_CASH_SWAP", "--quote", "GLD=150:USD", "--quote", "KO=60:USD")
	b := hedgeJSON(t, "--mode", "ZERO_CASH_SWAP", "--quote", "GLD=150:USD,KO=60:USD")
	if !slices.EqualFunc(a.Proposals, b.Proposals, func(x, y domain.Proposal) bool { return x.Antidote == y.Antidote && x.AmountUSD.Equal(y.AmountUSD) }) {
		t.Error("repeating --quote and separating with commas gave different results")
	}
}

// Bug it catches: a bad flag that gets as far as the optimizer, or an exit code
// a script cannot tell from a failure of the run.
func TestAntidoteRejectsBadFlags(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"no mode", []string{"--file", examplePath}, "mode"},
		{"a lowercase mode", []string{"--file", examplePath, "--mode", "cash_injection"}, "CASH_INJECTION or ZERO_CASH_SWAP"},
		{"an unknown mode", []string{"--file", examplePath, "--mode", "BUY"}, "CASH_INJECTION or ZERO_CASH_SWAP"},
		{"a target of zero", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--target", "0"}, "--target 0"},
		{"a target of -1", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--target", "-1"}, "between -1 and 0"},
		{"a positive target", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--target", "0.1"}, "between -1 and 0"},
		{"a target that is not a number", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--target", "abc"}, "target"},
		{"a negative budget", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--budget", "-1"}, "max_budget_usd"},
		{"a budget that is not a number", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--budget", "lots"}, "--budget"},
		{"an empty budget", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--budget", ""}, "--budget"},
		{"a quote with no currency", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--quote", "GLD=185.5"}, "SYMBOL=PRICE:CURRENCY"},
		{"a quote with no price", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--quote", "GLD=:USD"}, "SYMBOL=PRICE:CURRENCY"},
		{"a quote with no symbol", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--quote", "=1:USD"}, "SYMBOL=PRICE:CURRENCY"},
		{"a quote with a price that is not a number", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--quote", "GLD=cheap:USD"}, "not a number"},
		{"a quote in another currency", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--quote", "GLD=1:EUR"}, "ARS or USD"},
		{"a quote with a price of zero", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--quote", "GLD=0:USD"}, "price"},
		{"a quote with a negative price", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--quote", "GLD=-5:USD"}, "price"},
		{"a quote with a huge exponent", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--quote", "GLD=1e30:USD"}, "price"},
		{"the same symbol quoted twice", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--quote", "GLD=1:USD", "--quote", "gld=2:ARS"}, "duplicate"},
		{"a trailing comma", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--quote", "GLD=1:USD,"}, "SYMBOL=PRICE:CURRENCY"},
		{"no portfolio source", []string{"--mode", "CASH_INJECTION"}, "one of --fixture"},
		{"two portfolio sources", []string{"--fixture", "tech-heavy", "--file", examplePath, "--mode", "CASH_INJECTION"}, "use only one"},
		{"an extra argument", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "extra"}, "unexpected argument"},
		{"an unknown flag", []string{"--file", examplePath, "--mode", "CASH_INJECTION", "--nope"}, "nope"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, code := antidoteRun(t, "", tt.args...)
			if code != exitUsage || !strings.Contains(stderr, tt.wantErr) {
				t.Errorf("antidote %v = %d, stderr %q; want %d and %q", tt.args, code, stderr, exitUsage, tt.wantErr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q; want nothing when the flags are wrong", stdout)
			}
		})
	}
	// More quotes than the limit.
	var quotes []string
	for i := 0; i <= domain.MaxQuotes; i++ {
		quotes = append(quotes, "Q"+strings.Repeat("A", i%5)+string(rune('A'+i/5%26))+string(rune('A'+i%26))+"=1:USD")
	}
	if _, stderr, code := antidoteRun(t, "", "--file", examplePath, "--mode", "CASH_INJECTION", "--quote", strings.Join(quotes, ",")); code != exitUsage || !strings.Contains(stderr, "quotes") {
		t.Errorf("%d quotes = %d, stderr %q; want %d and the limit", len(quotes), code, stderr, exitUsage)
	}
}

// A portfolio that needs no hedge, or has no viable one, is an answer and not a
// failure: a script reads the status, and the exit code stays 0.
func TestAntidoteStatusesExitWithZero(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"CASH_INJECTION", "ZERO_CASH_SWAP"} {
		stdout, stderr, code := antidoteRun(t, "", "--fixture", "balanced", "--mode", mode, "--json")
		var res domain.AntidoteResult
		if code != exitOK || json.Unmarshal([]byte(stdout), &res) != nil || res.Status != domain.StatusNoHedgeNeeded {
			t.Errorf("balanced %s = %d, status %q, stderr %q; want 0 and NO_HEDGE_NEEDED", mode, code, res.Status, stderr)
		}
	}
	if res := hedgeJSON(t, "--mode", "CASH_INJECTION", "--budget", "0"); res.Status != domain.StatusNoViableAntidote {
		t.Errorf("a zero budget = %s; want NO_VIABLE_ANTIDOTE with exit 0", res.Status)
	}
}

// The text report carries the diagnosis and the hedges, says that they are
// proposals, and fits the terminal.
func TestAntidoteTextReport(t *testing.T) {
	t.Parallel()
	stdout, stderr, code := antidoteRun(t, "", "--file", examplePath, "--mode", "CASH_INJECTION", "--ascii")
	if code != exitOK {
		t.Fatalf("antidote = %d; stderr = %s", code, stderr)
	}
	for _, want := range []string{
		"MACRO SCENARIOS STRESS TEST", "HEDGE PROPOSALS (ANTIDOTE)", "Status: PROPOSALS", "Proposal #1: Buy GLD",
		"Before vs After Drawdowns", "Proposals are simulations, not orders and not financial advice", "IOL's MCP",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the report does not contain %q", want)
		}
	}
	for _, line := range strings.Split(stdout, "\n") {
		if n := utf8.RuneCountInString(line); n > 80 {
			t.Errorf("a line has %d columns: %q", n, line)
		}
	}
	if strings.Contains(stdout, "\x1b") {
		t.Error("the report has color although stdout is not a terminal")
	}
}

func TestParseQuote(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in       string
		symbol   string
		price    string
		currency domain.Currency
	}{
		{"GLD=185.50:USD", "GLD", "185.50", domain.USD},
		{"GGAL=7300:ARS", "GGAL", "7300", domain.ARS},
		{"GLD=185.50:usd", "GLD", "185.50", domain.USD},
		{" gld = 185.50 : Usd ", "gld", "185.50", domain.USD},
		{"BRK-B=0.0001:USD", "BRK-B", "0.0001", domain.USD},
	}
	for _, tt := range tests {
		got, err := parseQuote(tt.in)
		if err != nil || got.Symbol != tt.symbol || !got.Price.Equal(decimal.RequireFromString(tt.price)) || got.Currency != tt.currency {
			t.Errorf("parseQuote(%q) = %+v, %v; want %s %s %s", tt.in, got, err, tt.symbol, tt.price, tt.currency)
		}
	}
	for _, in := range []string{"", "GLD", "GLD=", "GLD=1", "GLD=1:", "=1:USD", "GLD=:USD", "GLD=x:USD", "GLD=1:EUR", "GLD=1:USD:ARS"} {
		if q, err := parseQuote(in); err == nil {
			t.Errorf("parseQuote(%q) = %+v; want an error", in, q)
		}
	}
}

// The subcommand has to be reachable from the command line, not only from its
// own function: run is what main calls.
func TestRunDispatchesAntidote(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	args := []string{"antidote", "--fixture", "tech-heavy", "--mode", "CASH_INJECTION", "--json"}
	if got := run(t.Context(), args, &stdout, &stderr); got != exitOK {
		t.Fatalf("run(%v) = %d; want %d; stderr = %s", args, got, exitOK, stderr.String())
	}
	var res domain.AntidoteResult
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil || res.Status != domain.StatusProposals {
		t.Errorf("run(antidote) printed status %q, error %v; want PROPOSALS", res.Status, err)
	}
}

// Spaces around a number are not a reason to refuse it, and a budget with them is
// the same budget.
func TestAntidoteBudgetIgnoresSpaces(t *testing.T) {
	t.Parallel()
	a := hedgeJSON(t, "--mode", "CASH_INJECTION", "--budget", " 5000 ")
	b := hedgeJSON(t, "--mode", "CASH_INJECTION", "--budget", "5000")
	if len(a.Proposals) == 0 || !a.Proposals[0].AmountUSD.Equal(b.Proposals[0].AmountUSD) {
		t.Errorf("--budget ' 5000 ' = %+v; want the same as --budget 5000", a.Proposals)
	}
}
