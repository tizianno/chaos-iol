package antidote

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/tizianno/chaos-iol/internal/catalog"
	"github.com/tizianno/chaos-iol/internal/domain"
	"github.com/tizianno/chaos-iol/internal/engine"
)

// The cases come from a fixed seed, so a failure can be replayed: the message
// carries the case number, and the case is rebuilt from the seed and the number.
const (
	propertySeed  = 20240608
	propertyCases = 120
	propertyEps   = 1e-9
)

// propertyPool leans on tech so that many portfolios need a hedge, and mixes
// in peso assets, bonds, and tickers the catalog does not know.
var propertyPool = []string{
	"NVDA", "AAPL", "MSFT", "AMZN", "GOOGL", "META", "MELI", "SPY", "GGAL", "YPFD",
	"AL30", "AL30D", "S29E7", "GLD", "KO", "XLE", "ZZUNKNOWN1",
}

// propertyQuoted are the antidotes a case may send a quote for, with the
// currency the price is quoted in.
var propertyQuoted = map[string]domain.Currency{
	"GLD": domain.USD, "XLE": domain.USD, "KO": domain.USD, "XLP": domain.USD,
	"SPY": domain.USD, "BRKB": domain.USD, "S29E7": domain.ARS, "PRCPPEB": domain.ARS,
}

func caseRNG(n int) *rand.Rand { return rand.New(rand.NewPCG(propertySeed, uint64(n))) }

func randomAmount(rng *rand.Rand, lo, hi int64) decimal.Decimal {
	return decimal.New(lo*100+rng.Int64N((hi-lo)*100), -2)
}

// randomCase builds a valid portfolio and a valid hedge request.
func randomCase(t *testing.T, rng *rand.Rand) (domain.Portfolio, domain.AntidoteRequest) {
	t.Helper()
	fx := randomAmount(rng, 500, 2000)
	raw := domain.RawPortfolio{FXRateCCL: fx}
	count := 1 + rng.IntN(8)
	for _, i := range rng.Perm(len(propertyPool))[:count] {
		currency := domain.USD
		value := randomAmount(rng, 500, 30000)
		if rng.IntN(4) == 0 {
			currency = domain.ARS
			value = value.Mul(fx).Round(2)
		}
		raw.Positions = append(raw.Positions, domain.Position{Symbol: propertyPool[i], Quantity: randomAmount(rng, 1, 500), MarketValue: value, Currency: currency})
	}
	if rng.IntN(10) < 6 {
		raw.CashUSD = randomAmount(rng, 100, 20000)
	}
	if rng.IntN(10) < 4 {
		raw.CashARS = randomAmount(rng, 100000, 20000000)
	}
	p, err := domain.NewPortfolio(raw)
	if err != nil {
		t.Fatalf("case NewPortfolio() error = %v; want nil for %+v", err, raw)
	}

	req := domain.AntidoteRequest{
		Mode:              domain.ModeCashInjection,
		TargetMaxDrawdown: -math.Round((0.02+rng.Float64()*0.13)*10000) / 10000,
	}
	if rng.IntN(2) == 0 {
		req.Mode = domain.ModeZeroCashSwap
	}
	if rng.IntN(2) == 0 {
		budget := decimal.Zero
		if rng.IntN(5) != 0 {
			budget = randomAmount(rng, 50, 40000)
		}
		req.MaxBudgetUSD = &budget
	}
	symbols := make([]string, 0, len(propertyQuoted))
	for s := range propertyQuoted {
		symbols = append(symbols, s)
	}
	slices.Sort(symbols) // map order is random; the generator must not be
	for _, s := range symbols {
		if rng.IntN(2) == 0 {
			continue
		}
		price := randomAmount(rng, 5, 400)
		if propertyQuoted[s] == domain.ARS {
			price = randomAmount(rng, 50, 2000)
		}
		req.Quotes = append(req.Quotes, domain.Quote{Symbol: s, Price: price, Currency: propertyQuoted[s]})
	}
	req, err = domain.NewAntidoteRequest(req)
	if err != nil {
		t.Fatalf("case NewAntidoteRequest() error = %v; want nil for %+v", err, req)
	}
	return p, req
}

func realOptimizerWith(t *testing.T, workers int) *Optimizer {
	t.Helper()
	c, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load() error = %v; want nil", err)
	}
	o := New(engine.New(c.Scenarios(), c, 10*time.Second, 4, nil), c, c.Antidotes(), nil)
	o.workers = workers
	return o
}

func finiteAll(values ...float64) bool {
	for _, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// checkResult verifies what must hold for the answer to any valid request.
func checkResult(t *testing.T, label string, o *Optimizer, p domain.Portfolio, req domain.AntidoteRequest, before engine.Evaluation, got domain.AntidoteResult) {
	t.Helper()
	worst := before.Worst()
	target := before.Scenarios[worst]
	tau := req.TargetMaxDrawdown

	if got.Proposals == nil || len(got.Proposals) > maxProposals {
		t.Errorf("%s: %d proposals (nil %v); want a non-nil list of at most %d", label, len(got.Proposals), got.Proposals == nil, maxProposals)
	}
	wantNoHedge := target.DrawdownUSD >= tau
	switch {
	case got.Status == domain.StatusNoHedgeNeeded != wantNoHedge:
		t.Errorf("%s: status %s with worst drawdown %v and target %v; want NO_HEDGE_NEEDED only when the worst scenario meets the target", label, got.Status, target.DrawdownUSD, tau)
	case got.Status == domain.StatusProposals && len(got.Proposals) == 0:
		t.Errorf("%s: PROPOSALS with no proposals", label)
	case got.Status != domain.StatusProposals && (len(got.Proposals) != 0 || got.Reason == ""):
		t.Errorf("%s: %s with %d proposals and reason %q; want none and a reason", label, got.Status, len(got.Proposals), got.Reason)
	}

	value := make(map[string]decimal.Decimal, len(before.Lines))
	for _, l := range before.Lines {
		value[l.Symbol] = l.ValueUSD
	}
	held := make(map[string]domain.Position, len(p.Positions))
	for _, pos := range p.Positions {
		held[pos.Symbol] = pos
	}
	universe := make(map[string]bool, len(o.universe))
	for _, def := range o.universe {
		universe[def.Symbol] = true
	}
	quotes := make(map[string]domain.Quote, len(req.Quotes))
	for _, q := range req.Quotes {
		quotes[q.Symbol] = q
	}

	for i, pr := range got.Proposals {
		who := label + " proposal " + pr.Antidote + " via " + string(pr.SourceKind) + " " + pr.SourceSymbol

		// Eligible antidotes only.
		profile := o.resolver.Resolve(pr.Antidote)
		if !universe[pr.Antidote] || profile.Resolution == domain.ResolvedFallback || profile.Class == domain.ClassUnknown {
			t.Errorf("%s: antidote is not a curated, known asset (resolution %s)", who, profile.Resolution)
		}

		// The before side is the real baseline, the target is the real worst.
		if pr.TargetScenarioID != target.ID || len(pr.Matrix) != len(before.Scenarios) {
			t.Errorf("%s: target %q with %d rows; want %q with %d rows", who, pr.TargetScenarioID, len(pr.Matrix), target.ID, len(before.Scenarios))
			continue
		}
		baseline := make(map[string]float64, len(before.Scenarios))
		for _, s := range before.Scenarios {
			baseline[s.ID] = s.DrawdownUSD
		}
		lowest, afterTarget := math.Inf(1), 0.0
		for _, row := range pr.Matrix {
			if !finiteAll(row.DrawdownBefore, row.DrawdownAfter) || math.Abs(row.DrawdownBefore-baseline[row.ScenarioID]) > propertyEps {
				t.Errorf("%s: %s before = %v; want the baseline %v", who, row.ScenarioID, row.DrawdownBefore, baseline[row.ScenarioID])
			}
			lowest = math.Min(lowest, row.DrawdownAfter)
			if row.ScenarioID == target.ID {
				afterTarget = row.DrawdownAfter
				continue
			}
			// Side-Effect Guard: no other scenario falls below its floor.
			if floor := math.Min(tau, row.DrawdownBefore) - 0.005; row.DrawdownAfter < floor-propertyEps {
				t.Errorf("%s: %s ends at %v, below its floor %v", who, row.ScenarioID, row.DrawdownAfter, floor)
			}
		}
		if !(afterTarget > target.DrawdownUSD) {
			t.Errorf("%s: the worst scenario goes from %v to %v; want an improvement", who, target.DrawdownUSD, afterTarget)
		}
		if lowest < target.DrawdownUSD-propertyEps {
			t.Errorf("%s: a scenario ends at %v, below the old worst %v", who, lowest, target.DrawdownUSD)
		}
		if pr.Partial != (afterTarget < tau-tauEpsilon) {
			t.Errorf("%s: partial = %v with the worst scenario at %v and target %v", who, pr.Partial, afterTarget, tau)
		}

		// Size and source. The limits are the contract: at most half of a position,
		// all of the idle cash, and a guard floor of 0.005 below min(target, before).
		if pr.AmountUSD.IsNegative() || (req.MaxBudgetUSD != nil && pr.AmountUSD.GreaterThan(*req.MaxBudgetUSD)) {
			t.Errorf("%s: amount %s with budget %v; want it within the budget", who, pr.AmountUSD, req.MaxBudgetUSD)
		}
		switch pr.SourceKind {
		case domain.SourceNewMoney:
			if req.Mode != domain.ModeCashInjection || pr.SourceSymbol != "" || pr.SellQuantity.IsPositive() {
				t.Errorf("%s: new money in mode %s with source %q and sell %s", who, req.Mode, pr.SourceSymbol, pr.SellQuantity)
			}
		case domain.SourceCash:
			limit := value[pr.SourceSymbol].Add(decimal.New(1, -2))
			if req.Mode != domain.ModeZeroCashSwap || (pr.SourceSymbol != domain.SymbolCashUSD && pr.SourceSymbol != domain.SymbolCashARS) || pr.AmountUSD.GreaterThan(limit) {
				t.Errorf("%s: cash source in mode %s, amount %s, available %s", who, req.Mode, pr.AmountUSD, value[pr.SourceSymbol])
			}
		case domain.SourcePosition:
			pos, ok := held[pr.SourceSymbol]
			limit := value[pr.SourceSymbol].Mul(decimal.New(5, -1)).Add(decimal.New(1, -2))
			if req.Mode != domain.ModeZeroCashSwap || !ok || pr.AmountUSD.GreaterThan(limit) {
				t.Errorf("%s: position source in mode %s, held %v, amount %s, limit %s", who, req.Mode, ok, pr.AmountUSD, limit)
			}
			if !pr.SellQuantity.IsInteger() || !pr.SellQuantity.IsPositive() || !pr.SellPriceUsed.IsPositive() || pr.SellQuantity.GreaterThan(pos.Quantity) {
				t.Errorf("%s: sells %s units at %s with %s held; want whole units within the holding", who, pr.SellQuantity, pr.SellPriceUsed, pos.Quantity)
			}
		default:
			t.Errorf("%s: unknown source kind", who)
		}

		// Executed-trade accounting.
		if _, quoted := quotes[pr.Antidote]; quoted {
			cost := pr.EstimatedQuantity.Mul(pr.QuotePriceUsed)
			if pr.QuantityRequiresQuote || !pr.EstimatedQuantity.IsInteger() || !pr.EstimatedQuantity.IsPositive() ||
				cost.Sub(pr.AmountUSD).Abs().GreaterThan(decimal.New(6, -3)) || pr.ResidualAmount.IsNegative() {
				t.Errorf("%s: quoted trade: %s units at %s cost %s, amount %s, residual %s, needs-quote %v", who, pr.EstimatedQuantity, pr.QuotePriceUsed, cost, pr.AmountUSD, pr.ResidualAmount, pr.QuantityRequiresQuote)
			}
		} else if !pr.QuantityRequiresQuote || !pr.EstimatedQuantity.IsZero() {
			t.Errorf("%s: no quote but %s units and needs-quote %v; want the units unknown", who, pr.EstimatedQuantity, pr.QuantityRequiresQuote)
		}

		// Order: hedges that reach the target come first; then the documented keys.
		if i == 0 {
			continue
		}
		prev := got.Proposals[i-1]
		improve := func(x domain.Proposal) float64 {
			for _, row := range x.Matrix {
				if row.ScenarioID == target.ID {
					return row.DrawdownAfter - row.DrawdownBefore
				}
			}
			return math.NaN()
		}
		switch {
		case prev.Partial && !pr.Partial:
			t.Errorf("%s: a partial proposal is ranked before one that reaches the target", who)
		case prev.Partial && pr.Partial && improve(prev) < improve(pr)-propertyEps:
			t.Errorf("%s: partial proposals are not ordered by improvement (%v before %v)", who, improve(prev), improve(pr))
		case !prev.Partial && !pr.Partial && prev.SourceKind != domain.SourceCash && pr.SourceKind == domain.SourceCash:
			t.Errorf("%s: a position is ranked before idle cash among proposals that reach the target", who)
		}
	}
}

// Bug it catches: a proposal that breaks a promise the user relies on, for
// portfolios and requests nobody thought to write a test for. It is checked
// against the real catalog, so a change in the data that breaks a promise shows up.
func TestProperty_EveryAnswerKeepsItsPromises(t *testing.T) {
	t.Parallel()
	o := realOptimizerWith(t, 4)
	statuses := map[domain.Status]int{}
	for n := 0; n < propertyCases; n++ {
		p, req := randomCase(t, caseRNG(n))
		before, err := o.engine.Evaluate(p, nil)
		if err != nil {
			t.Fatalf("case %d: Evaluate() error = %v; want nil", n, err)
		}
		got, err := o.Find(context.Background(), p, req)
		if err != nil {
			t.Fatalf("case %d: Find() error = %v; want nil", n, err)
		}
		statuses[got.Status]++
		checkResult(t, labelCase(n), o, p, req, before, got)
	}
	// A generator that never produces proposals would pass every check above.
	if statuses[domain.StatusProposals] < propertyCases/5 {
		t.Errorf("only %d of %d cases gave proposals (%v); want the generator to exercise them", statuses[domain.StatusProposals], propertyCases, statuses)
	}
}

func labelCase(n int) string { return "case " + decimal.NewFromInt(int64(n)).String() }

// The same request gives the same bytes whatever the order of the positions or
// the number of workers. Bug it catches: a ranking that depends on which
// candidate finished first.
func TestProperty_FindDoesNotDependOnOrderOrWorkers(t *testing.T) {
	t.Parallel()
	one, many := realOptimizerWith(t, 1), realOptimizerWith(t, 8)
	encode := func(t *testing.T, n int, o *Optimizer, p domain.Portfolio, req domain.AntidoteRequest) []byte {
		t.Helper()
		got, err := o.Find(context.Background(), p, req)
		if err != nil {
			t.Fatalf("case %d: Find() error = %v; want nil", n, err)
		}
		b, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("case %d: Marshal() error = %v; want nil", n, err)
		}
		return b
	}
	for n := 0; n < propertyCases/2; n++ {
		rng := caseRNG(n)
		p, req := randomCase(t, rng)
		shuffled := p
		shuffled.Positions = slices.Clone(p.Positions)
		rng.Shuffle(len(shuffled.Positions), func(i, j int) {
			shuffled.Positions[i], shuffled.Positions[j] = shuffled.Positions[j], shuffled.Positions[i]
		})
		want := encode(t, n, one, p, req)
		for name, got := range map[string][]byte{
			"again":              encode(t, n, one, p, req),
			"8 workers":          encode(t, n, many, p, req),
			"shuffled positions": encode(t, n, one, shuffled, req),
		} {
			if !bytes.Equal(want, got) {
				t.Errorf("case %d: answer with %s differs from the base run", n, name)
			}
		}
	}
}
