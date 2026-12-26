# AGENTS.md: chaos-iol

Guide for anyone who writes code in this repository, human or AI. It holds the idea, the rules, and the conventions. User-facing usage is in `README.md`, and planned work is in `docs/roadmap.md`. Everything in the repo is in English except the README.

## 1. What this is

`chaos-iol` is a financial chaos-engineering engine and hedge ("antidote") generator in Go. It takes a portfolio, stress-tests it with macro scenarios for Argentina and the US, measures false diversification (several tickers that depend on one risk factor), and proposes the smallest trade that improves the worst scenario without hurting the others.

It runs next to InvertirOnline's (IOL) official MCP server. An AI assistant reads the portfolio from IOL's MCP and passes it to `chaos-iol`. Only after the user confirms does the assistant place an order through IOL's MCP. `chaos-iol` itself never moves money.

Two ways to run it: over `stdio` for a local MCP host, and over Streamable HTTP for a remote host such as claude.ai (deployed with the `Dockerfile`). The CLI (`attack` and `antidote` with `--fixture`, `--file` or `--stdin`, `scenarios`, `version`) works offline.

## 2. Hard rules (never break)

* **The engine never moves money.** No code path places, modifies, or cancels an order. No IOL credentials. No "execute" flag or tool. Output says "proposal", never "order".
* **The LLM never does financial math.** Every number shown to the user comes from deterministic Go code with units and currency. This includes `fx_rate_ccl`, which comes from IOL's MCP or from the user, never from the assistant's estimate or a web page.
* **Fail closed.** Ambiguous or invalid input returns a typed error. Never guess or silently default. "No hedge needed" and "no viable antidote" are valid results, not errors, and a weak proposal is never invented to fill the list.
* **No outbound network.** All data arrives in the request. The HTTP server only listens: no HTTP client, no `http.DefaultClient`, no `http.Get`/`Post`, no `net.Dial*`, and no `http.DefaultServeMux`. `net/http` is allowed only in `mcpserver` and `cmd`. An AST test enforces it. The tools in `tools/` are development programs, not part of the binary, and the server never imports them. They may reach the network when a person runs them, and the AST test does not scan them.
* **Never log or commit portfolio data.** Log counts, durations, scenario IDs, and error kinds, never symbols, quantities, balances, request bodies, headers, or the token. Fixtures and tests use synthetic data only. On a deployed server the portfolio travels over the network and the host can see it, so public demos use fixtures.
* **Money is `decimal.Decimal`, ratios are `float64`.** Every amount carries its currency, and ARS and USD are never added. Convert through one function using `fx_rate_ccl`. Bound every external decimal before arithmetic: check `Exponent()` in `[-12, 15]` before `Abs().Cmp(1e15)`.
* **No NaN, no Inf.** Validate once at the boundary. Inner packages trust validated types and do not re-validate.
* **Deterministic output.** Never range over a map to build output: sort the keys. Every output slice has a total order with a tie-breaker, and serialized slices are non-nil. Concurrency never changes results.
* **stdout belongs to JSON-RPC in `serve`.** Logs go to stderr through `log/slog`. No `fmt.Print*`, `log.Print*`, `print`, or `os.Stdout` inside `internal/`.
* **Honest output.** Betas and shocks are assumptions, not predictions. Show assets the catalog does not know as warnings and never propose them as antidotes. This is a stress test, not investment advice. Never promise returns or call a hedge "safe".
* **Never invent a formula, threshold, or behavior.** If something is not in the code, the tests, or this file, ask.

## 3. Architecture

| Package | Does | Imports |
| ----- | ----- | ----- |
| `internal/domain` | types, enums, typed errors, validation, `NewPortfolio`, `Convert`, `ImpliedCCL` | nothing in the project |
| `internal/engine` | valuation, shocks, scenario runner, concentration (HHI/FDI) | `domain` |
| `internal/antidote` | optimizer, Side-Effect Guard, ranking | `engine`, `domain` |
| `internal/catalog` | embedded data, validation, 3-level resolver | `domain` |
| `internal/report` | terminal and HTML rendering, confined file writer | `domain` |
| `internal/adapters/fixtures` | synthetic portfolios | `domain` |
| `internal/mcpserver` | MCP tools, schemas, error mapping, HTTP transport | `domain` only |
| `cmd/chaos-iol` | wiring, config, flags, signals | everything |
| `tools/calibrate` | offline calibration of betas from historical data, report mode only | `domain`, `engine`, `catalog` |

* **Pure core.** `domain`, `engine`, `antidote`, and `catalog` do no I/O and never import `os`, `net/http`, or MCP types.
* **Consumer-owned interfaces.** Define small interfaces where they are used and return concrete structs. `engine` owns `ProfileResolver`. `mcpserver` defines its own interfaces over the engine, optimizer, scenarios, and report writer, and `cmd` wires the concrete types. `mcpserver` never imports `engine`, `antidote`, `catalog`, or `report`.
* **Thin handlers.** `mcpserver` and `cmd` decode, validate, call one function, and map the result. No financial logic there.
* **Types that cross packages live in `domain`** with JSON tags (snake_case). MCP output and `--json` use the same structs. Changing one is a contract change: update every consumer and test in the same PR.
* **Load once.** Config and catalog load in `main`. No `init()`, no package-level logger, no global config reads.
* **Dependencies.** Go 1.25. `shopspring/decimal`, `golang.org/x/sync/errgroup`, `go-sdk` (MCP), and `jsonschema-go`. Do not upgrade pinned versions without checking they build with Go 1.25 (`x/sync` v0.23 and later need Go 1.26). A new dependency needs a written reason in the commit.

## 4. The contract (inputs, outputs, errors)

* **Wire format.** JSON field names are snake_case. Amounts, quantities, prices, `fx_rate_ccl`, and budgets are decimal **strings**, such as `"1250.50"`. Ratios and shocks are numbers and are fractions: `-0.08` means -8%. Decode with `DisallowUnknownFields`.
* **Tool inputs are flat.** The MCP tools take `positions`, `cash_ars`, `cash_usd`, and `fx_rate_ccl` at the top level of their arguments, with no `portfolio` object around them.
* **Portfolio.** `positions` (`symbol`, `quantity`, `market_value`, `currency` as the valuation currency), `cash_ars` and `cash_usd` (optional, default `"0"`), and `fx_rate_ccl` (required, ARS per USD). Requests add `scenario_ids` (default all), `base_currency` (only `USD`), `mode` (`CASH_INJECTION` or `ZERO_CASH_SWAP`), `target_max_drawdown` (default `-0.08`, must be in `(-1, 0)`), `max_budget_usd` (default no cap; `0` is a real cap), and `quotes`.
* **Quotes.** `quotes[].price` is the price of one unit in the same scale as `quantity`. Board prices per 100 nominal value must be divided by 100 by the caller. Without a quote a proposal sets `quantity_requires_quote` and never invents a quantity.
* **Reject (typed error, naming field and value):** empty portfolio, `fx_rate_ccl <= 0`, empty or duplicate symbols after normalization, `CASH_ARS` or `CASH_USD` inside `positions`, `quantity <= 0`, `market_value <= 0`, negative cash, a currency other than ARS and USD, an unknown scenario ID, an unknown mode, a negative budget, and counts over `MaxPositions` 200, `MaxScenarios` 32, or `MaxQuotes` 50.
* **Symbols.** `domain.NormalizeSymbol` trims, uppercases, and strips at most one settlement suffix (`-CI`, `-24H`, `-48H`, `.BA`). It keeps the `D` and `C` suffixes, which are currency species and not settlement. After normalizing, a symbol may contain only letters, digits, `.`, `-`, and `_`, up to 20 characters, so markup, spaces, and control characters never reach a report or a log. Widen that set only in `domain/symbol.go`, with a test.
* **Error kinds in MCP:** `invalid_input`, `limit_exceeded`, `timeout`, `internal`, returned as `isError: true` with `{"kind", "field", "message"}`. Domain errors are `ErrEmptyPortfolio`, `ErrInvalidFX`, `ErrUnknownScenario`, `ErrLimitExceeded`, `ErrTimeout`, and `*FieldError`. Match them with `errors.Is` and `errors.As`.
* **`generate_chaos_report` has two delivery modes.** Over `stdio` and in the CLI it writes the HTML to a file inside the report directory and returns `path`. Over HTTP it writes no file: it returns the executive summary and the complete HTML as text in the tool result. The HTML is never truncated: above 60,000 bytes it returns the summary only, with `delivery: omitted_too_large`. `output_path` and `force` are rejected in HTTP mode.
* **Outputs.** Include `schema_version`, amounts as decimal strings with currency, and USD and ARS values. Hedge results have `status`: `PROPOSALS`, `NO_HEDGE_NEEDED`, or `NO_VIABLE_ANTIDOTE`.
* **`fx_rate_ccl` comes from IOL's MCP.** If it is missing, the assistant asks the user. `domain.ImpliedCCL` derives a rate from two bond quotes, but no tool exposes it.
* **Tool descriptions and server instructions are product copy.** They state units, the order of calls, that `find_antidote` never executes orders, that the assistant shows the Before vs After table and orders only after explicit confirmation, and that the assistant talks about scenarios by name and never by code. Review changes to them like code.

## 5. How the model works

* **Factors.** Six risk factors: `FX_CCL`, `AR_SOVEREIGN`, `US_TECH`, `US_BROAD`, `ARS_RATES`, `COMMODITIES`. Each asset has a beta per factor. A scenario is a shock per factor (a fraction, always above -1).
* **Returns.** The native return leaves out the FX factor and is clamped to `[-0.95, +3.0]`. The translation between pesos and dollars is applied once, separately, so FX is never counted twice. Cash in pesos loses 20% in USD when the CCL rises 25%; cash in dollars does not move.
* **Concentration.** HHI by ticker (non-cash holdings) and HHI by factor (cash included, on a USD basis). `FDI` is the gap between them. The false-diversification alert needs at least 4 tickers, ticker HHI below 0.30, factor HHI above 0.55, and at least 2 tickers whose largest exposure is the dominant factor (the last rule keeps peso cash from raising the alert on its own).
* **Resolution levels.** `catalog` (exact match), `heuristic` (a naming rule: LECAP pattern, a `D` or `C` species of a catalog base, an `FCI` prefix), and `fallback` (unknown, treated as no exposure). Every non-catalog asset produces a warning. When more than 20% of the invested value (cash excluded) is `fallback`, a coverage notice comes first in the warnings and in a `NO_HEDGE_NEEDED` reason.
* **Hedges.** `CASH_INJECTION` sizes new money to bring the worst scenario to the target. `ZERO_CASH_SWAP` moves value from idle cash (up to 100%) or from the two positions that lose most (up to 50% each), in 1% steps; if the cap stops it short, the proposal is `partial`. Only curated antidotes that are liquid and do not lose through the dominant loss factor are candidates.
* **Rounding.** Money is computed in full precision and rounded at the edge. With a quote, the trade is floored to whole units and everything is simulated on the executed trade.
* **Side-Effect Guard.** Runs on the final, floored, post-trade portfolio. It rejects a hedge that does not improve the worst scenario, that pushes another scenario below `min(tau, DD_before) - 0.005`, or that creates a new worst scenario. Scenarios that get worse within the floor are listed as side effects, by scenario name.
* **Ranking.** Hedges that reach the target come first. Among them: idle cash before a position, less capital, bigger improvement, bigger drop in factor HHI. Among partial ones: bigger improvement, bigger drop in factor HHI, idle cash before a position, less capital. Ties go by antidote symbol, then source symbol. At most 3 proposals.

## 6. Data

* The three files in `internal/catalog/data/` (assets, antidotes, scenarios) are calibration assumptions, not facts. Each has a `version` and `reviewed_on`. Changing a number needs a reason in the commit.
* They are embedded with `go:embed` and validated at startup: known factors only, betas finite and in `[-5, 5]`, no duplicate symbols, unique scenario IDs, shocks finite and above -1, every antidote present in the assets file with `is_antidote: true` and not class `CASH`, and `FX_CCL` at `0` for every USD-native asset. Invalid data is a returned error and `main` exits with code 1.
* IOL names a dollar species by the BYMA code plus `D` or `C`, and the BYMA code can differ from the US ticker (`GOGLD` has base `GOGL`, not `GOOGL`). When a species falls to `fallback`, add its base to the assets file and a resolver test.
* Do not name a Go file `coverage.*`: `.gitignore` excludes it.

## 7. HTTP server and deployment

* `serve --http ADDR` (or `PORT`) serves the same tools over Streamable HTTP, stateless, with JSON responses. TLS is terminated by the platform or a tunnel.
* Auth: `/mcp` requires `Authorization: Bearer <token>`, where the token is `CHAOS_HTTP_TOKEN` (environment only, at least 32 characters), compared in constant time. Without a token the server refuses to start unless `--http-no-auth` is given. A missing or wrong token gets `401` with `WWW-Authenticate: Bearer` before any tool runs, and before the in-flight limit.
* `GET /healthz` needs no token. Limits: `ReadHeaderTimeout` 5s, `ReadTimeout` 15s, `WriteTimeout` 30s, `IdleTimeout` 60s, `MaxHeaderBytes` 16 KiB, a 1 MiB body cap, and 16 requests in flight (more get `503` with `Retry-After: 1`). Shutdown drains for 10s.
* The SDK rejects a loopback connection whose `Host` is not loopback. Behind a proxy that is every call, so the protection is switched off when a token is set (the token already stops a rebinding page) and stays on with `--http-no-auth`.
* Logging: one line per request with request ID, method, path, status, and duration, and never bodies, headers, query strings, remote addresses, or the token.
* The `Dockerfile` builds a static binary (`CGO_ENABLED=0`, `-trimpath`, version from `--build-arg VERSION`) and runs as a non-root user. `.dockerignore` keeps secrets and history out of the build.

## 8. Go rules

* **Simple and explicit.** Boring, linear code. No clever abstractions, reflection, or generics unless they remove real duplication. Return early.
* **Naming.** `MixedCaps`, never underscores. Keep acronym case (`ID`, `FX`, `HHI`, `HTML`). Package names are short, lowercase, singular nouns, never `util`, `common`, or `types`, and have a doc comment starting `Package name ...`. Receivers are one or two letters and the same for every method.
* **Errors.** Lowercase messages without punctuation. Wrap with `fmt.Errorf("context: %w", err)`. Never match on error text. Never discard an error with `_` without a comment. No `panic` for expected conditions.
* **Functions.** No in-band error values (`-1`, `""`): return `(T, ok)` or `(T, error)`. `context.Context` is the first parameter and is never stored in a struct. Type assertions use `v, ok :=`. Do not shadow `err` or `ctx`. Check the `Close()` error on files you write.
* **Interfaces.** Define them where they are used. Never for mocking or before there is a real use. Write fakes by hand in the consumer's `_test.go`.
* **Concurrency.** `errgroup` with a timeout context (default 5s) and `SetLimit`. Each worker writes to its own slot of a pre-sized slice, and every worker recovers panics, logs `debug.Stack()` to stderr, and returns a typed error. A timeout returns `ErrTimeout` and no partial result. Every goroutine ends in the function that started it.
* **Comments.** English, always, in every file type. Short, about why and never what. Every exported identifier has a doc comment starting with its name. A formula in code gets a one-line comment naming it. Never leave commented-out code.
* **Format.** `gofmt -s`, `goimports`, `go vet`, and the `shadow` analyzer clean.

## 9. Reports

The HTML report is read by people with no finance background. It is one self-contained file: no JavaScript, no external assets, `html/template` only (never `template.HTML`, `JS`, `URL`, or `CSS` on input-derived text), SVG built from numbers and escaped labels, and deterministic output.

* **Plain words.** Show scenario names, never IDs such as `us_tech_crash`. Show factors and the two cash lines in words, never `US_TECH` or `CASH_USD`. Technical numbers (HHI, FDI) go in a collapsed "Technical details" block.
* **Answer first.** The worst case, in one sentence, then whether the investments are really spread out, then what to do about it.
* **A proposal never hides its limits.** Always show `partial` (and the loss it does reach), `quantity_requires_quote` ("needs a quote", never `0`), the price used, the cash left over, and the trade-offs that get worse. A proposal larger than the whole portfolio says so.
* **Colors follow the data**, and a text label always carries the meaning: a delta below zero is red and above zero is green, and `heuristic` and `fallback` assets use the warn style.
* **Money.** The sign goes before the symbol (`-$2,265.03`), USD uses `$`, and ARS is written `ARS 3,990,982.86`, so the two are never confused. Proposals are numbered from 1.
* **Structure.** A `<header>`, a `<main>`, one `<h1>` and an `<h2>` per section, `<th scope="col">` in every table, and a `<title>`, `<desc>`, and table equivalent for every chart. The terminal report fits 80 columns. Its bars say loss or gain by their character (a block or `#` for a loss, a lighter block or `+` for a gain) with the signed number beside them, so color is never the only signal. The `report` package reads no environment: `cmd` decides color and ASCII from the terminal, `NO_COLOR`, `TERM`, and the locale, and passes them as `TerminalOptions`.
* **Files.** The writer opens the report directory with `os.OpenRoot` and does every operation through it, with `O_EXCL` and `0600`; `--force` writes a temp file and swaps it with `root.Rename`. A symlink out of the directory is never followed.

## 10. Tests and the gate

Test what costs money or breaks the protocol, and nothing else. Name the bug a test catches before writing it. Do not test the standard library, getters, constants, struct tags, or a rule already tested in the layer that owns it. Use table-driven tests with a `name` field, hand-written fakes, `t.TempDir()`, and failure messages like `Convert(%v) = %v; want %v`. Compare floats with `Epsilon = 1e-9`. Tests assert values, not words. Always run with `-race`.

**Hand-computed tests that must keep passing**
* With a CCL jump of +25%, Cash ARS and a LECAP return `-0.20` in USD, and Cash USD returns `0`.
* With `r_native = -0.95`, an FX beta of `0.8`, and a CCL change of `-0.12`, the ARS return is clamped to `-0.95` and flagged.
* `CASH_INJECTION` with `V0 = 1000`, `dV = -200`, `tau = -0.08`, and an antidote return of `0.05` gives `C = 923.08`.
* `ZERO_CASH_SWAP`, partial: the same case with a 500 source position at `-0.30` and a cap of 50% gives `-0.1125` at `x = 0.50`.
* The guard rejects a hedge that fixes the worst scenario but pushes another one below its floor.
* The alert fires on `tech-heavy`, and does not fire with 3 assets or with peso cash alone.
* `ImpliedCCL`: `AL30` at `75000` ARS and `AL30C` at `60` USD give `1250.0000`, `AL30D` is rejected, and a price of zero is rejected.
* The same input gives the same output twice and across worker counts, a timeout returns an error and no result, the real embedded data validates, and nothing but JSON-RPC reaches stdout.

**Other kinds of test.** Property tests run generated cases from a fixed seed (`property_test.go` in `engine` and `antidote`). Fuzz targets (`fuzz_test.go`) run their seed examples in `go test`, and `make fuzz FUZZTIME=30s` fuzzes them for real. A crash found by the fuzzer is saved under `testdata/fuzz/` and committed with its fix. Golden files in `internal/report/testdata/` hold the reports as the reader sees them; after an intended change, run `go test ./internal/report -update` and review the diff.

**Gate before every merge:** `gofmt -s -l .`, `goimports -l .`, `go build ./...`, `go vet ./...`, the `shadow` analyzer, and `go test -race ./...`. CI runs build, vet, and tests with `-race` on every push and pull request, and `make lint` adds `staticcheck` and `shadow` locally.

For a change that touches money math or the hedge logic, also check: FX is applied once, no float holds an amount, ARS and USD are never mixed, output does not depend on map order, and the guard runs on the final, floored, post-trade portfolio. A green build is not enough for those changes: run an attack on a fixture and compare with a hand calculation.

## 11. Workflow

* The default branch is `master` and it stays green. Work on a branch and open a pull request. Keep PRs small, one feature or one fix each.
* Run the gate before asking for review.
* Planned work lives in `docs/roadmap.md`. The PR that resolves an item marks its checkbox `[x]` and links itself on that item's PR line (see the rules at the top of the roadmap).
* Never put balances, held tickers, tokens, or account identifiers in the repo, an issue, or a chat.
