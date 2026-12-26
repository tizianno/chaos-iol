# Roadmap

Improvements we plan to add, in priority order. Each one has a short note on how to build it.

## How to track an item

- Every item has a checkbox and a PR line.
- The PR that resolves an item marks it `[x]` and replaces `_pending_` with a link to itself, for example `[#12](https://github.com/tizianno/chaos-iol/pull/12)`. Open the PR first to get its number, then add the link in a follow-up commit on the same PR.
- If a PR is closed without merging, the box stays empty.
- A new idea goes where its priority says, with an empty box and `_pending_`. When the order changes, items are renumbered, so look an item up by its title.

## First: more trust in the results

### 1. Property tests and fuzzing

- [x] Resolved. PR: [#15](https://github.com/tizianno/chaos-iol/pull/15)

- Properties that must hold for any valid input: weights sum to 1, HHI values stay in range, no number is `NaN` or `Inf`, every proposal improves the worst scenario and passes the guard, the amount never exceeds the budget or the position sold, and the result is identical for any input order and worker count.
- Properties run on generated cases from `math/rand/v2` with a fixed seed. A failure message carries the case number, so the case can be rebuilt.
- Fuzz targets (`testing.F`) cover the symbol check, portfolio and request validation, the symbol resolver, and the tool-argument decoder: they must never panic.
- Add a `make fuzz` target and a short fuzz run in CI.
- Golden files for the HTML and terminal reports, with an `-update` flag.

### 2. Calibrate betas and shocks with historical data

- [x] Resolved. PR: [#16](https://github.com/tizianno/chaos-iol/pull/16)

- An offline command in `tools/calibrate` (outside the binary, which stays network-free) downloads historical series and estimates the betas by regression. It splits each window 70/30 in time, shows how stable each beta is across windows, and writes a report and a JSON proposal. It never edits the catalog: adopting a proposal is a reviewed change.
- The first run is recorded in `docs/calibration/2026-12-21.md`: what was adopted (QQQ and YPFD), what stayed as it was, and why. The catalog files carry the review date and point to that record.
- Scenario shocks stay as round numbers. For four of the six scenarios the rationale names the real episode it is based on, with the source and the period, and says that it is a scenario based on a historical episode: a move of the factors run through the betas, not a replay of the portfolio on past prices.

### 3. Calibration follow-ups

- [x] Resolved. PR: [#17](https://github.com/tizianno/chaos-iol/pull/17)

What the first calibration left open. The decisions and their numbers are in `docs/calibration/2026-12-21.md`.

What was done:

- CEDEARs: the regression cannot separate `US_TECH` from `US_BROAD`, so the catalog adopts their total market beta, split in the proportion it already had. Seven CEDEARs pass the checks (stability across windows and R2 out of sample); NVDA, AAPL, BRKB, KO, XLP, and XLE keep their values.
- Gold: GLD has a documented override of its `COMMODITIES` beta (0.20), because the factors do not explain it.
- Alert thresholds: unchanged. A sensitivity analysis on four portfolio archetypes found two narrow margins, which are written down in the record.
- The Argentine shares other than YPFD keep their catalog betas, as a recorded decision: their `AR_SOVEREIGN` betas are unstable between windows.
- The tool reproduces the adopted YPFD row. It regresses Argentine shares on `AR_SOVEREIGN` (and `COMMODITIES` for YPFD) with `FX_CCL` fixed at 1, and a run on the first run's data gives the catalog row exactly.

### 4. CLI and terminal

- [x] Resolved. PR: [#18](https://github.com/tizianno/chaos-iol/pull/18)

- Color on a terminal by itself, with `NO_COLOR`, `TERM=dumb`, and a `--no-color` option to turn it off.
- Proportional bars next to each scenario and each position in the terminal report, with an ASCII fallback (`--ascii`, `TERM=dumb`, or a locale that is not UTF-8). A loss and a gain differ by character and by the signed number, not only by color.
- `attack --scenarios a,b`, `scenarios --json`, and `attack --file` or `--stdin` to analyze your own portfolio without an assistant.

### 5. Hedge search from the CLI

- [x] Resolved. PR: [#19](https://github.com/tizianno/chaos-iol/pull/19)

- An `antidote` subcommand that reads a portfolio the way `attack` does (`--file` or `--stdin`) and prints the hedge proposals. The mode, the target drawdown, the budget, and the quotes are options. It reuses the portfolio loader of `attack`.
- It says "proposal" and never "order", and it reminds the user that any order is confirmed and placed through IOL's MCP.

### 6. Round hedges up to whole units when quotes are given

- [ ] Resolved. PR: _pending_

With a quote, the optimizer rounds the trade down to whole units and simulates the executed trade. The smallest amount that reaches the target, `C*`, is almost never a whole number of units, so rounding down leaves almost every quoted candidate a hair short of the target. It becomes a partial hedge and loses to candidates that have no price, so giving a price makes the proposal worse. For example, on the `tech-heavy` sample GLD needs 13,500.12; at a quote of 185.50, 72 units bring the worst scenario to -8.05% and not -8.00%, and GLD drops out of the first three. This affects every run with quotes, over MCP and from the command line.

- Try `ceil(C* / P)`, the fewest whole units that reach the target (`P` is the price of one unit in USD), when the resulting amount is within the budget and within what can be sold, and the Side-Effect Guard passes on the final, rounded portfolio.
- If the rounded-up trade is over the budget or the sell cap, or the Guard rejects it, fall back to rounding down, which gives a partial hedge as today.
- `ZERO_CASH_SWAP` is covered explicitly when one or both legs have a quote: the sale never goes over the sell cap and the cash never goes negative.
- Verified with tests computed by hand, and with the existing property tests: the amounts stay within the budget and within the position sold, and the Guard runs on the rounded portfolio.

### 7. Compare portfolios (what-if)

- [ ] Resolved. PR: _pending_

- A tool that compares the current portfolio with up to 3 variants side by side, for example "what if I put USD 2,000 of new money in one asset or another". Each variant shows the worst scenario, the loss in each scenario, and the concentration index and alert, next to the current portfolio.
- It reuses the engine's evaluation of hypothetical trades, so it needs little new code.
- Money is never moved. The text says "simulation" and never "order". The limit of variants is a named constant, checked at the boundary with a typed error.

## Then: coverage, access, and release

### 8. Cover every IOL asset

- [ ] Resolved. PR: _pending_

- An offline script generates catalog entries from IOL's instrument listing, classified by type: local equities, CEDEARs, bonds, LECAPs, and funds. It classifies by type, currency, and duration, so the catalog does not depend on a list of codes that expires.
- CEDEARs inherit the profile of the asset they replicate. Bonds are calibrated by duration and type (peso, dollar, indexed). Funds are assigned by category.
- The duration of a LECAP or a bond comes from its code, measured from the date the catalog is generated. The script reuses the calibration tool's `plan.LecapMaturity` and `plan.RatesBeta`.
- An `as_of` date in each request is a separate decision. The engine does not read the clock, so it would change the contract, the schemas, and the CLI. Take it only if real portfolios show a visible distortion from the constant beta.
- An alias table maps IOL codes that differ from the original ticker (for example `GOGL` versus `GOOGL`).
- Every new entry goes through startup validation and a resolution test. A test checks that no `D` or `C` species from the listing falls to unknown.

### 9. OAuth 2.1 with PKCE (resource server)

- [ ] Resolved. PR: _pending_

`chaos-iol` validates tokens issued by an external provider (Auth0, Keycloak, Clerk, Cloudflare Access, or another). It has no login page and no user database. PKCE happens between the client (Claude) and the provider.

- **Provider:** it must issue JWT access tokens whose audience is our server URL, and support the client registration Claude uses (dynamic registration or a client ID metadata URL). Check this with a real test before writing code, because some providers issue opaque tokens or use a different field for the audience.
- **Metadata:** publish the protected resource metadata (RFC 9728) at `/.well-known/oauth-protected-resource` and at the variant with the `/mcp` path, using the SDK helper. A request without a token gets `401` with `WWW-Authenticate: Bearer resource_metadata="..."` and no error code, as RFC 6750 asks.
- **Verifier:** use the SDK's `auth.RequireBearerToken` with our own verifier. It accepts only `RS256`, `ES256`, and `EdDSA`, and requires an exact issuer, an audience equal to our URL, `exp` and `nbf` with up to 30 s of skew, and the `chaos:read` scope. Use `golang-jwt/jwt/v5`, which is already in the dependency graph.
- **Provider keys:** discovered once at startup (if that fails, the server does not start) and cached with an expiry. An unknown key triggers a refresh with a rate limit. If the provider is down, serve from the cache for a bounded time, then return `503` on `/mcp` while `/healthz` stays `200`.
- **Outbound network:** this is the only network call the program makes. It lives in its own package (`internal/oauth`), uses HTTPS only, talks only to the configured issuer, with a 5 s timeout, a response size cap, and no redirects to another host. The AST test and the rule in `AGENTS.md` are updated to allow that exception in that package and nowhere else. `stdio` and the CLI do not import that package, and a test checks it.
- **Explicit configuration:** `--auth-mode` (`oauth`, `token`, or `none`) with no automatic selection, plus `CHAOS_OAUTH_ISSUER`, `CHAOS_OAUTH_RESOURCE`, `CHAOS_OAUTH_JWKS_URL` (optional), and `CHAOS_OAUTH_SCOPES`. A partial or ambiguous configuration fails at startup with exit code `2`. `token` mode stays for local use and tests.
- **Sessions:** the transport is stateless, so there is no session to bind to a user. The user identifier (`sub`) is used only for per-user limits and is never logged.
- **Tests:** a fake provider with `httptest` and ephemeral keys, with no real network. Cases: missing token, malformed token, `alg: none`, bad signature, unknown key, expired token, wrong issuer or audience, missing scope, key rotation, provider down, and that the token never appears in any log.
- **Delivery in three PRs:** (a) configuration and mode selection, (b) metadata, (c) verifier, keys, and security tests. When done, remove the demo token from the README and document how to add the connector in claude.ai.

### 10. Per-user rate limits

- [ ] Resolved. PR: _pending_

- With OAuth on, a per-user request limit with an in-memory sliding window that answers `429` with `Retry-After`.
- A global per-process cap for `token` mode.

### 11. Release

- [ ] Resolved. PR: _pending_

- `LICENSE` and `CHANGELOG.md`.
- `govulncheck` and `staticcheck` in CI, with `make vuln` and `make lint` targets.
- Releases with binaries for Linux, macOS, and Windows, built with `-trimpath`, with checksums.

## Later: extend the model

### 12. Multi-trade rebalancing

- [ ] Resolved. PR: _pending_

Today each proposal is one purchase from one source. The extension allows several sales and one or more purchases. It is built greedily: at each step, pick the trade with the best improvement per unit moved, until the target, a total-turnover cap, or a maximum number of trades is reached.

- A tie between trades with the same improvement per unit moved is broken by a fixed total order (for example antidote symbol, then source symbol), so the result never depends on iteration or worker order.
- `max_trades` caps the number of legs, so the optimizer does not suggest many small rotations.
- Trading cost is an optional explicit input (for example `fee_bps`). It has no default: when it is not given the cost is 0, and the report says that no fees were applied. When it is given, it is applied to every leg before the guard runs.
- The guard always runs on the final, rounded portfolio.
- Hand-computed tests for each rule, and property tests that the result is the same for any input order and worker count.

### 13. Base currency in pesos

- [ ] Resolved. PR: _pending_

Accept `base_currency: ARS`. The engine already computes drawdowns in both currencies, so the work is choosing which one ranks the scenarios and sets the target. Hedge sizing happens in the chosen currency, with the same conversion as today. Tested with hand-computed values.

### 14. Liquidity factor

- [ ] Resolved. PR: _pending_

Add a `LIQUIDITY` factor (with shocks between -1 and 0) and a liquidity-crunch scenario. The haircut depends on each asset's `liquidity_score`. It is validated at startup with the rest of the data. The antidote liquidity filter stays.

### 15. Per-request overrides

- [ ] Resolved. PR: _pending_

An `overrides` field that lets a user correct an asset's profile for a single request. It is validated like catalog data, applies to that call only, and the report marks it as user-supplied.

### 16. Separate gold factor

- [ ] Resolved. PR: _pending_

In the first calibration GLD was barely explained by the six factors (R2 of about 0), so it has a documented override of its `COMMODITIES` beta. A gold factor would let the scenarios say what gold does, for example in a flight to safety, instead of leaving it to a commodity beta.

- It changes the factor list, the scenarios, the startup validation, the tests, and the contract that clients see, so it waits until the override proves too limited.
- It needs its own measured episodes, with source and period, like the other scenarios.
