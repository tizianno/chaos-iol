# Roadmap

Improvements we plan to add, in priority order. Each one has a short note on how to build it.

## How to track an item

- Every item has a checkbox and a PR line.
- The PR that resolves an item marks it `[x]` and replaces `_pending_` with a link to itself, for example `[#12](https://github.com/tizianno/chaos-iol/pull/12)`. Open the PR first to get its number, then add the link in a follow-up commit on the same PR.
- If a PR is closed without merging, the box stays empty.
- A new idea goes at the end of the right section with an empty box and `_pending_`.

## First: more trust in the results

### 1. Property tests and fuzzing

- [x] Resolved. PR: [#15](https://github.com/tizianno/chaos-iol/pull/15)

- Properties that must hold for any valid input: weights sum to 1, HHI values stay in range, no number is `NaN` or `Inf`, every proposal improves the worst scenario and passes the guard, the amount never exceeds the budget or the position sold, and the result is identical for any input order and worker count.
- Properties run on generated cases from `math/rand/v2` with a fixed seed. A failure message carries the case number, so the case can be rebuilt.
- Fuzz targets (`testing.F`) cover the symbol check, portfolio and request validation, the symbol resolver, and the tool-argument decoder: they must never panic.
- Add a `make fuzz` target and a short fuzz run in CI.
- Golden files for the HTML and terminal reports, with an `-update` flag.

### 2. Calibrate betas and shocks with historical data

- [ ] Resolved. PR: _pending_

- An offline script in `tools/` (outside the binary, which stays network-free) downloads historical series for each catalog asset and for one representative asset per factor, and estimates the betas by regression.
- Scenario shocks come from documented real episodes (for example a devaluation or a tech sell-off), with the source and period written in the data file.
- The result is stored in the catalog JSON files with the window used and the review date. They stay versioned data that is validated at startup.
- With the new calibration, the false-diversification alert thresholds are reviewed too.

### 3. Cover every IOL asset

- [ ] Resolved. PR: _pending_

- An offline script generates catalog entries from IOL's instrument listing, classified by type: local equities, CEDEARs, bonds, LECAPs, and funds.
- CEDEARs inherit the profile of the asset they replicate. Bonds are calibrated by duration and type (peso, dollar, indexed). Funds are assigned by category.
- An alias table maps IOL codes that differ from the original ticker (for example `GOGL` versus `GOOGL`).
- Every new entry goes through startup validation and a resolution test. A test checks that no `D` or `C` species from the listing falls to unknown.

### 4. Reports in several languages

- [ ] Resolved. PR: _pending_

- Texts move to an embedded message catalog per language (Spanish, English, Portuguese).
- The engine and the optimizer stop returning English sentences. They return codes with parameters (warnings, side effects, reasons), and the report translates them.
- Scenario names and descriptions are stored per language in the data file.
- An optional `language` input selects the language. A test checks that every key exists in every language and that no internal code leaks into the output.

## Next: access, security, and usage

### 5. OAuth 2.1 with PKCE (resource server)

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

### 6. Per-user rate limits

- [ ] Resolved. PR: _pending_

- With OAuth on, a per-user request limit with an in-memory sliding window that answers `429` with `Retry-After`.
- A global per-process cap for `token` mode.

### 7. CLI and terminal

- [ ] Resolved. PR: _pending_

- `NO_COLOR`, terminal detection, and a `--no-color` option.
- Proportional bars in the terminal report, with an ASCII fallback.
- `attack --scenarios a,b`, `scenarios --json`, and `attack --file` or `--stdin` to analyze your own portfolio without an assistant.

### 8. Release

- [ ] Resolved. PR: _pending_

- `LICENSE` and `CHANGELOG.md`.
- `govulncheck` and `staticcheck` in CI, with `make vuln` and `make lint` targets.
- Releases with binaries for Linux, macOS, and Windows, built with `-trimpath`, with checksums.

## Later: extend the model

### 9. Base currency in pesos

- [ ] Resolved. PR: _pending_

Accept `base_currency: ARS`. The engine already computes drawdowns in both currencies, so the work is choosing which one ranks the scenarios and sets the target. Hedge sizing happens in the chosen currency, with the same conversion as today. Tested with hand-computed values.

### 10. Liquidity factor

- [ ] Resolved. PR: _pending_

Add a `LIQUIDITY` factor (with shocks between -1 and 0) and a liquidity-crunch scenario. The haircut depends on each asset's `liquidity_score`. It is validated at startup with the rest of the data. The antidote liquidity filter stays.

### 11. Per-request overrides

- [ ] Resolved. PR: _pending_

An `overrides` field that lets a user correct an asset's profile for a single request. It is validated like catalog data, applies to that call only, and the report marks it as user-supplied.

### 12. Multi-trade rebalancing

- [ ] Resolved. PR: _pending_

Today each proposal is one purchase from one source. The extension allows several sales and one or more purchases. It is built greedily: at each step, pick the trade with the best improvement per unit moved, until the target or a total-turnover cap is reached. The guard always runs on the final, rounded portfolio.
