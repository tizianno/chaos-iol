# AGENTS.md: chaos-iol

`chaos-iol` is a financial chaos-engineering engine and hedge ("antidote") generator in Go. It takes a portfolio, stress-tests it with macro scenarios for Argentina and the US, measures false diversification (several tickers that depend on one risk factor), and proposes the smallest trade that improves the worst scenario without hurting the others.

It runs next to InvertirOnline's (IOL) official MCP server. We deploy `chaos-iol` as a remote MCP server and the user adds it to claude.ai as a custom connector, next to IOL's own connector. The AI assistant reads the portfolio from IOL's MCP and passes it to `chaos-iol`. Only after the user confirms does the assistant place an order through IOL's MCP. `chaos-iol` itself never moves money.

## 0. How to use this file

* **If the user says "I am Dev 1", "I am Dev 2", or "I am Dev 3"**, read section 6 for that developer. Say which developer you are and which directories you own, work only in those directories, and start at the first unfinished task.
* **The skeleton and the data files already exist.** Every package has its types and signatures, and the bodies return `errors.New("not implemented")`. Replace the stubs and keep the signatures. The shared types in `internal/domain` are the contract between the three tracks.
* **Never invent a formula, threshold, or behavior.** If something is not here or in the code, ask the user. The detailed math belongs to Dev 1 (section 6), and the other two review it in the PR against the tests.

## 1. The demo and the scope (8 hours, 11:00 to 19:00)

**Demo (3 minutes), in claude.ai with two custom connectors: IOL's (`https://mcp.invertironline.com`) and ours (the deployed HTTPS URL).** The assistant reads a real portfolio from IOL's MCP, calls `run_chaos_attack` (worst scenario and the false-diversification alert), calls `find_antidote` (Before vs After table), and calls `generate_chaos_report` (HTML report). It asks the user to confirm before any order. A synthetic offline fixture is the fallback if the live path fails.

**Build:** `domain`, `catalog`, `engine`, `antidote` (`CASH_INJECTION` and `ZERO_CASH_SWAP` with a Side-Effect Guard), `report` (terminal and HTML, no JavaScript), fixtures, an MCP server with four tools (`list_chaos_scenarios`, `run_chaos_attack`, `find_antidote`, `generate_chaos_report`) over Streamable HTTP for the deployment and over `stdio` for development and tests, the CLI (`serve [--http ADDR]`, `attack --fixture NAME`, `scenarios`, `version`), and a `Dockerfile` for the deployment.

**Do not build:** `base_currency` other than `USD`, an `overrides` field, a `LIQUIDITY` factor, the legacy HTTP+SSE transport, an OAuth server, MCP Apps, `attack --file` or `--stdin`, a `report` subcommand, property tests, fuzzing, golden files, and a catalog beyond about 30 tickers. `derive_fx_rate_ccl` is built only if the live recon finds no CCL rate in IOL's MCP (section 6, Dev 3).

**If behind, cut in this order:** catalog growth, `--force` overwrite in the report writer, whole-unit rounding (return `quantity_requires_quote: true`), HTML polish. **Never cut:** the FX math, the Side-Effect Guard, input validation, position-source swaps, or the offline fixture path.

## 2. Hard rules (never break)

* **The engine never moves money.** No code path places, modifies, or cancels an order. No IOL credentials. No "execute" flag or tool. Output says "proposal", never "order".
* **The LLM never does financial math.** Every number shown to the user comes from deterministic Go code with units and currency. This includes `fx_rate_ccl`, which comes from IOL's MCP, from `derive_fx_rate_ccl`, or from the user, never from the assistant's estimate or a web page.
* **Fail closed.** Ambiguous or invalid input returns a typed error. Never guess or silently default. "No hedge needed" and "no viable antidote" are valid results, not errors, and a weak proposal is never invented to fill the list.
* **No outbound network.** All data arrives in the request. The HTTP server only listens: no HTTP client, no `http.DefaultClient`, no `http.Get`/`Post`, no `net.Dial*`, and no `http.DefaultServeMux`. `net/http` is allowed only in `mcpserver` and `cmd`.
* **Never log or commit portfolio data.** Log counts, durations, scenario IDs, and error kinds, never symbols, quantities, balances, request bodies, headers, or the token. Fixtures and tests use synthetic data only. In the deployed server the portfolio travels over the network and the host operator can see the traffic: a public demo uses fixtures, and a real portfolio is used only with a deployment you control.
* **Money is `decimal.Decimal`, ratios are `float64`.** Every amount carries its currency, and ARS and USD are never added. Convert through one function using `fx_rate_ccl`. Bound every external decimal before arithmetic: check `Exponent()` in `[-12, 15]` before `Abs().Cmp(1e15)`.
* **No NaN, no Inf.** Validate once at the boundary. Inner packages trust validated types and do not re-validate.
* **Deterministic output.** Never range over a map to build output: sort the keys. Every output slice has a total order with a tie-breaker, and serialized slices are non-nil. Concurrency never changes results.
* **stdout belongs to JSON-RPC in `serve`.** Logs go to stderr through `log/slog`. No `fmt.Print*`, `log.Print*`, `print`, or `os.Stdout` inside `internal/`.
* **Honest output.** Betas and shocks are assumptions, not predictions. Show fallback-classified assets as warnings and never propose them as antidotes. This is a stress test, not investment advice. Never promise returns or call a hedge "safe".

## 3. Architecture and ownership

| Package | Does | Imports | Owner |
| ----- | ----- | ----- | ----- |
| `internal/domain` | types, enums, typed errors, validation, `NewPortfolio`, `Convert`, `ImpliedCCL` | nothing in the project | Dev 1 |
| `internal/engine` | valuation, shocks, scenario runner, concentration (HHI/FDI) | `domain` | Dev 1 |
| `internal/antidote` | optimizer, Side-Effect Guard, ranking | `engine`, `domain` | Dev 1 |
| `internal/catalog` | embedded data, validation, 3-level resolver | `domain` | Dev 2 |
| `internal/report` | terminal and HTML rendering, confined file writer | `domain` | Dev 2 |
| `internal/adapters/fixtures` | synthetic portfolios | `domain` | Dev 2 |
| `internal/mcpserver` | MCP tools, schemas, error mapping, HTTP transport | `domain` only | Dev 3 |
| `cmd/chaos-iol` | wiring, config, flags, signals | everything | Dev 3 |
| `Dockerfile`, deploy config | static build and hosting | none | Dev 2 |

* **Pure core.** `domain`, `engine`, `antidote`, and `catalog` do no I/O and never import `os`, `net/http`, or MCP types.
* **Consumer-owned interfaces.** Define small interfaces where they are used and return concrete structs. `engine` owns `ProfileResolver`. `mcpserver` defines its own interfaces over the engine, optimizer, scenarios, and report writer, and `cmd` wires the concrete types. `mcpserver` never imports `engine`, `antidote`, `catalog`, or `report`.
* **Thin handlers.** `mcpserver` and `cmd` decode, validate, call one function, and map the result. No financial logic there.
* **Types that cross packages live in `domain`** with JSON tags (snake_case). MCP output and `--json` use the same structs.
* **Load once.** Config and catalog load in `main`. No `init()`, no package-level logger, no global config reads.
* **Dependencies.** Go 1.25. `shopspring/decimal`, `golang.org/x/sync/errgroup`, `go-sdk` (MCP), and `jsonschema-go`. The pinned versions in `go.mod` must not be upgraded (`x/sync` v0.23 and later need Go 1.26). Nothing else without a written reason.

## 4. The contract (inputs, outputs, errors)

* **Wire format.** JSON field names are snake_case. Amounts, quantities, prices, `fx_rate_ccl`, and budgets are decimal **strings**, such as `"1250.50"`. Ratios and shocks are numbers and are fractions: `-0.08` means -8%. Decode with `DisallowUnknownFields`.
* **Tool inputs are flat.** The MCP tools take `positions`, `cash_ars`, `cash_usd`, and `fx_rate_ccl` at the top level of their arguments, with no `portfolio` object around them. The tool schemas say so.
* **Portfolio.** `positions` (`symbol`, `quantity`, `market_value`, `currency` as the valuation currency), `cash_ars` and `cash_usd` (optional, default `"0"`), and `fx_rate_ccl` (required, ARS per USD). Requests add `scenario_ids` (default all), `base_currency` (only `USD`), `mode` (`CASH_INJECTION` or `ZERO_CASH_SWAP`), `target_max_drawdown` (default `-0.08`, must be in `(-1, 0)`), `max_budget_usd` (default no cap), and `quotes`.
* **Quotes.** `quotes[].price` is the price of one unit in the same scale as `quantity`. Board prices per 100 nominal value must be divided by 100 by the caller.
* **Reject (typed error, naming field and value):** empty portfolio, `fx_rate_ccl <= 0`, empty or duplicate symbols after normalization, `CASH_ARS` or `CASH_USD` inside `positions`, `quantity <= 0`, `market_value <= 0`, negative cash, a currency other than ARS and USD, an unknown scenario ID, an unknown mode, a negative budget, and counts over `MaxPositions` 200, `MaxScenarios` 32, or `MaxQuotes` 50.
* **Symbols.** `domain.NormalizeSymbol` trims, uppercases, and strips at most one settlement suffix (`-CI`, `-24H`, `-48H`, `.BA`). It keeps the `D` and `C` suffixes, which are currency species and not settlement. After normalizing, a symbol may contain only letters, digits, `.`, `-`, and `_`, up to 20 characters. `NewPortfolio` and the quote validation reject anything else, so markup, spaces, and control characters never reach a report or a log. If IOL's MCP returns a symbol with another character, widen the set in `domain/symbol.go` only, and tell the team.
* **Error kinds in MCP:** `invalid_input`, `limit_exceeded`, `timeout`, `internal`, returned as `isError: true` with `{"kind", "field", "message"}`. Domain errors are `ErrEmptyPortfolio`, `ErrInvalidFX`, `ErrUnknownScenario`, `ErrLimitExceeded`, `ErrTimeout`, and `*FieldError`. Match them with `errors.Is` and `errors.As`.
* **`generate_chaos_report` has two delivery modes.** Over `stdio` and in the CLI it writes the HTML to a file inside the report directory and returns `path`. Over HTTP it writes no file: it returns the executive summary and the complete HTML as text in the tool result. The HTML is never truncated: above 60,000 bytes it returns the summary only, with `delivery: omitted_too_large`. `output_path` and `force` are rejected in HTTP mode.
* **Outputs.** Include `schema_version`, amounts as decimal strings with currency, and USD and ARS values. Hedge results have `status`: `PROPOSALS`, `NO_HEDGE_NEEDED`, or `NO_VIABLE_ANTIDOTE`.
* **`fx_rate_ccl` sources, in order:** a CCL rate that IOL's MCP exposes; otherwise `derive_fx_rate_ccl`; only if neither works, the assistant asks the user.

## 5. Go rules

* **Simple and explicit.** Boring, linear code. No clever abstractions, reflection, or generics unless they remove real duplication. Return early.
* **Naming.** `MixedCaps`, never underscores. Keep acronym case (`ID`, `FX`, `HHI`, `HTML`). Package names are short, lowercase, singular nouns, never `util`, `common`, or `types`, and have a doc comment starting `Package name ...`. Receivers are one or two letters and the same for every method.
* **Errors.** Lowercase messages without punctuation. Wrap with `fmt.Errorf("context: %w", err)`. Never match on error text. Never discard an error with `_` without a comment. No `panic` for expected conditions.
* **Functions.** No in-band error values (`-1`, `""`): return `(T, ok)` or `(T, error)`. `context.Context` is the first parameter and is never stored in a struct. Type assertions use `v, ok :=`. Do not shadow `err` or `ctx`. Check the `Close()` error on files you write.
* **Interfaces.** Define them where they are used. Never for mocking or before there is a real use. Write fakes by hand in the consumer's `_test.go`.
* **Concurrency.** `errgroup` with a timeout context (default 5s) and `SetLimit`. Each worker writes to its own slot of a pre-sized slice, and every worker recovers panics, logs `debug.Stack()` to stderr, and returns a typed error. A timeout returns `ErrTimeout` and no partial result. Every goroutine ends in the function that started it.
* **Comments.** English, always, in every file type. Short, about why and never what. Every exported identifier has a doc comment starting with its name. A formula in code gets a one-line comment naming it. Never leave commented-out code.
* **Format.** `gofmt -s`, `goimports`, `go vet`, and the `shadow` analyzer clean.

## 6. The three tracks

**Shared rules.** Work only in your own directories, and if a task needs a change in someone else's, stop and tell the user. `internal/domain/` and `go.mod` are frozen once Dev 1 announces the real `domain` code is done (target 12:15). After that, a change to a shared type or signature is agreed with the whole team first. No new flags, tools, fields, or dependencies. **Branches and PRs.** The default branch is `master` and it stays green. Dev 2 and Dev 3 work on a branch (`dev2/<topic>`, `dev3/<topic>`) and open a pull request to `master` for each finished package as soon as its tests pass and the gate (section 7) is clean. Dev 1 reviews and merges those PRs. Dev 1 pushes `domain`, `engine`, and `antidote` to `master` directly. Keep PRs small, one package or one feature each. When you finish early, read another track's code and comment on it, but do not edit its directories. Never put balances, held tickers, or account identifiers in the repo, a chat, or a note.

### Dev 1: core (`domain`, `engine`, `antidote`)

Dev 1 works from the lead's full specification (formulas, scenario math, and the optimizer algorithm), which is not in this repo. This is the heaviest track.

1. **Real `domain` code, by about 12:15.** `NormalizeSymbol`, the decimal bounds, `NewPortfolio` (every rejection in section 4), `Convert`, `ToFloat`, and `ImpliedCCL`. Then announce "domain frozen".
2. **`engine.Run`.** Valuation, return translation with FX, aggregation, worst scenario, loss attribution, concentration and the false-diversification alert, a bounded runner with timeout, and panic recovery. Test it with a small fake `ProfileResolver` until the catalog lands. Remove the placeholder `workerGroup` alias when the real runner uses `errgroup`.
3. **`antidote.Find`.** `CASH_INJECTION`, `ZERO_CASH_SWAP` (idle cash first, then the top 2 losing positions), rounding with quotes, the guard on the final executed portfolio, ranking, and the two non-error statuses. The residual of a swap is credited to `CASH_USD`, or to the source cash line when funded from cash.
4. **Check against the real data** when `catalog.Load` works: `tech-heavy` triggers the alert, its worst scenario is `us_tech_crash`, and `find_antidote` returns `PROPOSALS` with GLD among them. In `CASH_INJECTION` mode, peso instruments such as `S29E7` and `FCI_MM_ARS` are rejected by the guard, because at the size the formula needs they break `fx_jump_25`. In `ZERO_CASH_SWAP` mode the 50% cap keeps the size small, so they can appear as partial proposals with a side effect listed.

**Done when:** the mandatory tests pass and `chaos-iol attack --fixture tech-heavy` shows the alert and the worst scenario.

### Dev 2: data and reports (`catalog`, `report`, `fixtures`)

1. **`catalog.Load` and `Resolve`, first.** The three data files are in `internal/catalog/data/` (calibration assumptions, not facts). Strict-decode them and validate at startup: known factors only (`FX_CCL`, `AR_SOVEREIGN`, `US_TECH`, `US_BROAD`, `ARS_RATES`, `COMMODITIES`), betas finite and in `[-5, 5]`, no duplicate symbols, unique scenario IDs, every shock finite and `> -1`, every antidote present in the assets file with `is_antidote: true` and not class `CASH`, and `FX_CCL` at `0` for every USD-native asset. Invalid data is a returned error, and `main` exits with code 1.
2. **Resolver, three levels.** (1) Exact match in the catalog. (2) Heuristics, first match wins: a LECAP symbol matching `^S\d{2}[A-Z]\d$` is `LECAP_ARS`; a trailing `D` or `C` on a symbol whose base is in the catalog copies the base, sets the native currency to USD, and sets `FX_CCL` to `0`; an `FCI` prefix is `MONEY_MARKET_ARS`. (3) Fallback: class `UNKNOWN` and a neutral profile. It never fails, records which level resolved each asset, and warns on heuristic and fallback. Table-test the heuristics with near-miss tickers (`S31M`, `AL30X`).
3. **Tests.** One test loads the real embedded files with the startup validation. Check by hand that `GLD` returns `+0.0225` in `us_tech_crash` and `+0.101` in `global_stagflation`. Update `reviewed_on` in the three files, and tell Dev 1 when `Load` passes (about 12:30).
4. **Fixtures.** `tech-heavy` (6 tech CEDEARs, about 95% of the value, the rest idle `CASH_USD`), `ars-heavy`, `balanced`, and `unknown-ticker` if time allows. Use a synthetic `fx_rate_ccl` of `"1762.00"`. Each must pass `NewPortfolio`, and `tech-heavy` must trigger the alert.
5. **Reports.** Terminal: worst to best, readable at 80 columns, text labels (`CRITICAL`, `WARN`, `OK`), no reliance on color alone. HTML: one self-contained file, no JavaScript, no external assets, `html/template` only (never `template.HTML`, `JS`, `URL`, or `CSS` on input-derived text), SVG built from numbers and escaped labels, deterministic, about 30 KB. The page has the headline, the false-diversification block, current vs hedged bars per scenario, a scenarios table, the proposed trade, warnings, assumptions, and the stress-test notice. No heat map. Every chart has a `<title>`, `<desc>`, and a table equivalent.

   **Report rules (each one needs a test):**
   * **The chart must be readable.** In each scenario row, the before bar and the after bar are on separate lines and never overlap. A label and a value never overlap, even with the longest scenario name. Scale the bars so a -20% drawdown is clearly visible.
   * **A proposal never hides its limits.** Always show `partial` (say that it does not reach the target, and the drawdown it does reach), `quantity_requires_quote` (write "needs a quote", never `0`), `quote_price_used`, and `residual_amount`.
   * **Colors follow the data.** A delta below zero is red and one above zero is green. The status `PROPOSALS` and `NO_HEDGE_NEEDED` use the ok style, and `NO_VIABLE_ANTIDOTE` uses the warn style. A `heuristic` or `fallback` resolution uses the warn style. The text label always carries the meaning too.
   * **Numbering starts at 1** in both outputs (`Proposal #1`).
   * **Money.** The sign goes before the symbol (`-$2,265.03`), USD amounts use `$`, and ARS amounts are written `ARS 3,990,982.86`, so the two are never confused.
   * **HTML structure.** A `<header>`, a `<main>`, one `<h1>` and an `<h2>` per section, and `<th scope="col">` in every table.
   * **Terminal width.** No line longer than 80 columns: wrap the warnings and the assumptions.
   * **Tests assert values, not words.** Check the drawdowns, the impacts, and the order of the scenarios. Check that a hostile symbol, scenario name, and warning (for example `<script>alert(1)</script>`) come out escaped in the HTML. The terminal report has nothing to escape, because `domain` already rejects symbols with control characters. Check that a partial proposal and a proposal with no quote show their notices.
6. **Report writer.** Open the report directory (default `os.TempDir()/chaos-iol`) with `os.OpenRoot` and do every file operation through it. Create files with `O_EXCL` and `0600`, so a path escape or an existing file is an error. `--force` writes a temp file and swaps it with `root.Rename`, and it is the first thing to cut. Test that a symlink inside the report directory that points outside is never followed (without `--force` it fails, and with `--force` the outside file stays untouched), because rejecting names with `/` or `..` does not exercise `os.Root`.

7. **Dockerfile and deploy.** After the report writer. A multi-stage `Dockerfile` that builds a static binary (`CGO_ENABLED=0`, `-trimpath`) into a minimal image, runs as a non-root user, and starts `chaos-iol serve --http` using the `PORT` the platform provides. Pick a hosting platform that gives a public HTTPS URL and terminates TLS, or use a tunnel such as `cloudflared` for the demo. Set `CHAOS_HTTP_TOKEN` as a platform secret, never in the image, the repo, or the logs. Check `/healthz` once it is up, and write the steps in the README together with Dev 3. Add a `.dockerignore` (`.git`, `.env*`, `local/`, `*.private.json`, `bin/`) so secrets and history never enter the build context, and inject the version with `-ldflags "-X main.version=..."` from a build argument so the image does not report `dev`.

Rename the placeholder `FCI_MM_ARS` in `assets_byma.json` and `antidotes.json` when Dev 3 reports the real code of an ARS money-market fund. Catalog growth only if everything else is green.

**Done when:** the data test passes, the fixtures load, an HTML file for `tech-heavy` opens offline, and the container builds and answers `/healthz`.

### Dev 3: MCP, CLI and live IOL (`mcpserver`, `cmd`, `README.md`)

0. **Live IOL recon, from minute 0.** It does not depend on the engine. IOL's MCP is remote (`https://mcp.invertironline.com`, OAuth with 2FA). In claude.ai, add it with Settings, Connectors, Add custom connector. Use IOL's "read-only" or "confirm orders" access mode, never "automatic". Our server is added the same way later, and both are custom connectors, so check that the Claude plan allows two of them (one unofficial source says the free plan allows only one; not verified). Find out and write down, outside the repo and without balances or tickers: how `get_portfolio` and `get_balance` map to `positions`, `cash_ars`, and `cash_usd`; whether symbols come bare or with a settlement suffix; whether bond and LECAP prices come per 100 nominal value; whether IOL exposes a CCL rate anywhere; whether `AL30C` quotes; and the real code of an ARS money-market fund. At 12:15 decide whether `derive_fx_rate_ccl` is needed.
1. **MCP server with fakes.** The four tools over `stdio`. Decimal fields must advertise `"type": "string"` in the schemas (`schemaFor` already exists and is tested). Wrap every handler in a `recover` that logs the stack to stderr and returns `internal`. Log one start and one end line per call with a request ID, tool name, duration, and result kind, and never portfolio data. Build against fakes of your own interfaces until the real packages land.
2. **Tool descriptions are product copy.** They state that values are fractions (`-0.08` is -8%), the currency of each amount, that `quotes[].price` is per 1 unit, to call `run_chaos_attack` first, that `find_antidote` never executes orders, that the assistant shows the Before vs After table and executes through the IOL MCP only after explicit user confirmation, the `fx_rate_ccl` rule, and how the IOL payload maps to our input once the recon knows it.
3. **`cmd`.** Parse config once in `main` (`Timeout` default 5s, `Workers`, `ReportDir`, `LogLevel`, from flags and then `CHAOS_TIMEOUT`, `CHAOS_REPORT_DIR`, `CHAOS_LOG_LEVEL`), load the catalog, build the engine, optimizer, and report writer, and wire them into `mcpserver`. `serve` handles `SIGINT` and `SIGTERM`, and over stdio it exits quietly when stdin closes. `attack --fixture NAME` prints the terminal report, with an optional `--json`. Exit codes: `0` success, `1` runtime error, `2` usage or invalid input.
4. **`generate_chaos_report`.** Recomputes everything from the portfolio and never trusts caller-supplied results. Over stdio it writes the HTML file through a report-writer interface that `cmd` wires to Dev 2's `report` and returns `path` and `executive_summary`. Over HTTP it opens no file and returns the summary and the HTML inline, as described in section 4. `cmd` picks the mode when it builds the server.
5. **HTTP transport, needed for claude.ai.** Claude connects from Anthropic's cloud, so the server must be reachable at a public HTTPS URL. `serve --http ADDR`, or the `PORT` environment variable meaning `:PORT`, serves the same four tools and schemas over Streamable HTTP with `mcp.NewStreamableHTTPHandler(getServer, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, Logger: logger})`. Without either, `serve` stays on stdio. The binary serves plain HTTP: TLS is terminated by the hosting platform or a tunnel.
   * Use your own `http.NewServeMux()` with `/mcp` and `GET /healthz` (`200`, body `ok`, no token needed).
   * Auth: when `CHAOS_HTTP_TOKEN` is set (environment only, at least 32 characters), `/mcp` requires `Authorization: Bearer <token>`, compared with `subtle.ConstantTimeCompare`. A missing or wrong token gets `401` with `WWW-Authenticate: Bearer` and never reaches a tool. Claude's custom connector sends a static credential as a header, entered once by whoever adds it. Starting with `--http` and no token is a usage error (exit 2) unless `--http-no-auth` is given, which prints a warning.
   * Limits: `ReadHeaderTimeout` 5s, `ReadTimeout` 15s, `WriteTimeout` 30s, `IdleTimeout` 60s, `MaxHeaderBytes` 16 KiB, a 1 MiB body cap with `http.MaxBytesReader`, and at most 16 requests in flight (more get `503` with `Retry-After: 1`).
   * Shutdown: on `SIGINT` or `SIGTERM` call `srv.Shutdown` with a 10s grace period. In HTTP mode stdin is never read.
   * Logging: one line per request with request ID, method, path, status, and duration, and never bodies, headers, query strings, remote addresses, or the token.
6. **`derive_fx_rate_ccl`, only if the recon says it is needed.** Input: `ars_quote` and `usd_quote`. The formula is `fx_rate_ccl = ars_price / usd_price`, rounded to 4 decimals. The USD symbol must be the ARS symbol plus `C` (`AL30` with `AL30C`); the `D` suffix is MEP and is rejected. Both prices are the raw board prices in the same scale, so the assistant never divides either by 100. The output includes both quotes, the formula, and a warning that this is an implied rate from two bond quotes and not an official rate.
7. **Tests.** An AST test over `internal/` (resolve import aliases first) that fails on `fmt.Print*`, `log.Print*`, `print`, `os.Stdout`, `net.Dial*`, `http.DefaultClient`, `http.Client`, `http.Get`, `Head`, `Post`, `PostForm`, `http.NewRequest*`, `http.DefaultServeMux`, `http.Handle`, `HandleFunc`, and `http.ListenAndServe*`, and that allows a `net/http` import only inside `internal/mcpserver`. An in-memory MCP flow (`run_chaos_attack` then `find_antidote`, plus one bad input rejected with a clear message). `httptest` checks that `tools/list` returns the four tools with decimal fields as strings, that a missing or wrong token gets `401` while `/healthz` needs none, that a body over 1 MiB is rejected, and that `generate_chaos_report` writes no file. The schema test that already exists stays.
8. **README.** Update it with the real, tested host configuration.

**Done when:** the deployed server (or a tunnel to it) is added to claude.ai as a custom connector, the demo runs end to end next to IOL's connector, and the offline fixture path works without IOL.

## 7. Tests, gate, and PR review

Test what costs money or breaks the protocol, and nothing else. Name the bug a test catches before writing it. Do not test the standard library, getters, constants, struct tags, or a rule already tested in the layer that owns it. Use table-driven tests with a `name` field, hand-written fakes, `t.TempDir()`, and failure messages like `Convert(%v) = %v; want %v`. Compare floats with `Epsilon = 1e-9`. Always run with `-race`.

**Mandatory hand-computed tests.**
* With a CCL jump of +25%, Cash ARS and a LECAP return `-0.20` in USD, and Cash USD returns `0`.
* With `r_native = -0.95`, an FX beta of `0.8`, and a CCL change of `-0.12`, the ARS return is clamped to `-0.95` and flagged.
* `CASH_INJECTION` with `V0 = 1000`, `dV = -200`, `tau = -0.08`, and an antidote return of `0.05` gives `C = 923.08`.
* `ZERO_CASH_SWAP`, partial: the same case with a 500 source position at `-0.30` and a cap of 50% gives `-0.1125` at `x = 0.50`.
* The guard rejects a hedge that fixes the worst scenario but pushes another one below `min(tau, DD_before) - 0.005`.
* The alert fires on `tech-heavy` and not with 3 assets.
* `ImpliedCCL`: `AL30` at `75000` ARS and `AL30C` at `60` USD give `1250.0000`, `AL30D` is rejected, and a price of zero is rejected.
* The same input gives the same output twice and across worker counts, a timeout returns an error and no result, the real embedded data validates, and nothing but JSON-RPC reaches stdout.

**Gate before every merge:** `gofmt -s -w . && go vet ./... && go test -race ./...`. CI runs build, vet, and tests with `-race` on every push, and `make lint` adds `staticcheck` and `shadow` locally. `master` stays green.

**PR review (Dev 1 reviews the PRs of Dev 2 and Dev 3).** Review against this file and the tests, and ask for changes if a hard rule or the contract is broken. For any change that touches money math or the hedge logic, check: the hand-computed tests above pass; FX is applied once; no float is used for an amount; ARS and USD are never mixed; output is sorted and does not depend on map order; and the guard runs on the final, floored, post-trade portfolio. For every PR, check the hard rules in section 2 and the contract in section 4.

## 8. Schedule

| Time | Goal |
| ----- | ----- |
| 11:00 to 12:15 | Dev 1: real `domain` code, then announce the freeze. Dev 2: `catalog.Load` and `Resolve` with the data test. Dev 3: live IOL recon and the MCP server with fakes. |
| 12:15 | Domain frozen. Decide on `derive_fx_rate_ccl`. |
| 12:15 to 14:30 | Build in parallel. Open a PR for each package when its tests pass. |
| About 14:00 | Dev 3: the HTTP transport serves the four tools locally. Dev 2: the `Dockerfile` builds. |
| About 14:30 | First offline end to end: `chaos-iol attack --fixture tech-heavy` shows the alert and the worst scenario. |
| 15:00 | Checkpoint: decide what to cut. |
| About 15:00 | Deployed at a public HTTPS URL with a token. Add it to claude.ai as a custom connector next to IOL's. |
| 15:00 to 17:00 | Integrate with the real IOL MCP. Run live. Fix gaps in symbols and payload mapping. |
| 17:30 | Feature freeze. Rehearse the demo. Keep the offline fixture ready. |
| 18:00 to 19:00 | Buffer. No new features. |
