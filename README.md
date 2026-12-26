# chaos-iol

A deterministic financial *stress testing* engine and minimal-hedge generator in Go, designed to run as a CLI or an MCP server next to InvertirOnline's (IOL) official MCP server.

> **Disclaimer:** this is not financial advice. Betas, shocks, and liquidity scores are calibrated assumptions, not predictions. Fees, taxes, and bid-ask spreads are not modeled.

## What it does

* **Macro stress test:** evaluates a portfolio against 6 calibrated Argentina and US scenarios (CCL jump, carry trap, tech sell-off, country risk, global stagflation, and an oil/commodities slump).
* **False diversification detection:** computes concentration by ticker (`HHI_ticker`), by risk factor (`HHI_factor`), and a false diversification index (`FDI`).
* **Minimal antidote with a Side-Effect Guard:** proposes the smallest trade (`CASH_INJECTION` or `ZERO_CASH_SWAP`) that improves the worst scenario without pushing the rest below the safety floor.
* **Zero order execution:** all the math runs in deterministic Go (the LLM never calculates), and `chaos-iol` has no credentials or tools to trade. Any order is confirmed with the user and executed from IOL's official MCP.

---

## Quick start

Requires **Go 1.25+**.

```bash
git clone https://github.com/tizianno/chaos-iol.git
cd chaos-iol
make build   # builds bin/chaos-iol
make test    # runs go test -race ./...
```

### 1. Try it in the terminal (no AI, no IOL account)

Runs a full diagnosis on the synthetic `tech-heavy` portfolio (6 tech CEDEARs + US$ 500 in cash):

```bash
./bin/chaos-iol attack --fixture tech-heavy
./bin/chaos-iol scenarios
```

To analyze your own portfolio, give it as JSON in the format of [`examples/tech-heavy.json`](examples/tech-heavy.json), from a file or from the standard input. It is read on your machine and the binary makes no network calls:

```bash
./bin/chaos-iol attack --file my-portfolio.json
cat my-portfolio.json | ./bin/chaos-iol attack --stdin
```

To see the hedges for a portfolio, use `antidote`. It prints proposals only: nothing is bought or sold, and any order is confirmed with you and placed through IOL's MCP.

```bash
./bin/chaos-iol antidote --file my-portfolio.json --mode CASH_INJECTION
./bin/chaos-iol antidote --file my-portfolio.json --mode ZERO_CASH_SWAP --target -0.10 --budget 2000 --quote GLD=185.50:USD
```

`--mode` is required (`CASH_INJECTION` adds new money, `ZERO_CASH_SWAP` moves value you already hold). `--target` is the loss the worst scenario must reach, a fraction between -1 and 0 (default -0.08). `--budget` is the most to spend in USD: without it there is no cap, and `--budget 0` is a cap of zero. `--quote SYMBOL=PRICE:CURRENCY` gives the price of one unit, in ARS or USD, so that the proposal can round to whole units; repeat the flag or separate quotes with commas. `--json` prints the same result as the `find_antidote` tool. A portfolio that needs no hedge, or has no viable one, is an answer and exits with `0`.

Other options of `attack`: `--scenarios us_tech_crash,fx_jump_25` runs only those scenarios (the ids come from `chaos-iol scenarios`, and `scenarios --json` prints them with their shocks), and `--json` prints the result as JSON. The terminal report draws a bar next to each scenario and each position: a block for a loss and a lighter block for a gain, with the signed number beside it. Color turns on by itself on a terminal. `--no-color`, a `NO_COLOR` variable, or `TERM=dumb` turn it off. The bars use `#` and `+` with `--ascii`, with `TERM=dumb`, or when the locale is not UTF-8.

### 2. Run it as a local MCP server (`stdio`): recommended for real portfolios

The binary runs locally, without exposing ports or sending data over the network. Register `bin/chaos-iol` in your MCP client (Claude Desktop, Kiro, OpenCode, etc.):

```json
{
  "mcpServers": {
    "chaos-iol": {
      "command": "/absolute/path/to/chaos-iol/bin/chaos-iol",
      "args": ["serve"]
    }
  }
}
```

Then, in a new chat:

* **Without an IOL account:** paste the contents of [`examples/tech-heavy.json`](examples/tech-heavy.json) and ask the assistant:
  > *"Use chaos-iol to analyze how diversified this portfolio is and what I should do to hedge."*
* **With a real IOL account:** also connect IOL's official MCP (`https://mcp.invertironline.com`, in *Read-only* or *Confirm orders* mode) and ask the same thing without pasting any JSON; the assistant will read your portfolio directly from IOL.

The HTML report is saved in `/tmp/chaos-iol/` (configurable with `--report-dir`) and opens directly in the browser.

### 3. Deploy it remotely over HTTP (Docker / claude.ai)

`claude.ai` requires a public HTTPS URL (Streamable HTTP). Generate your own token of at least 32 characters and start the container:

```bash
export CHAOS_HTTP_TOKEN=$(openssl rand -hex 32)
docker build -t chaos-iol .
docker run --rm -p 8080:8080 \
  -e PORT=8080 \
  -e CHAOS_HTTP_TOKEN="$CHAOS_HTTP_TOKEN" \
  chaos-iol
```

In **claude.ai** (*Customize → Connectors → Add custom connector*):
1. **URL:** `https://<your-domain>/mcp`
2. **Authentication:** *No sign-in*, and add the header `Authorization: Bearer <CHAOS_HTTP_TOKEN>`.
3. In a new chat, enable the connector from the **+** button and run the prompt above.

Authentication is a single static bearer token shared by everyone who uses the server, so treat it as a secret and rotate it if it leaks. For a public deployment, consider putting a reverse proxy with *rate limiting* in front of it. Per-user authentication with OAuth 2.1 is on the [roadmap](docs/roadmap.md). The server exposes `GET /healthz` for *health checks*.

---

## Expected result (`examples/tech-heavy.json`)

| Tool | Result |
| :--- | :--- |
| `run_chaos_attack` | Worst scenario: US tech sell-off, **−19.00% (−US$ 1,900.26)**. `FALSE_DIVERSIFICATION_DETECTED` alert |
| `find_antidote` (`CASH_INJECTION`) | #1: buy **GLD** for US$ 13,500.12 → brings the worst scenario to **−8.00%** (`XLE` and `KO` follow) |
| `find_antidote` (`ZERO_CASH_SWAP`) | #1: sell **5 NVDA** (US$ 200 each) and buy **GLD** → partial, improves to **−16.15%** |
| `generate_chaos_report` | Self-contained HTML/SVG report (no JavaScript) |

---

## MCP reference and input

| Tool | Purpose |
| :--- | :--- |
| `list_chaos_scenarios` | Lists the 6 macro scenarios and their shocks |
| `run_chaos_attack` | Runs the stress test, loss attribution, and the SPOF/FDI diagnosis |
| `find_antidote` | Computes up to 3 hedge proposals (`CASH_INJECTION` / `ZERO_CASH_SWAP`) filtered by the Guard |
| `generate_chaos_report` | Recomputes everything in Go and generates the HTML/SVG report |

Minimal portfolio format:

```json
{
  "positions": [
    {"symbol": "SPY", "quantity": "10", "market_value": "5000.00", "currency": "USD"}
  ],
  "cash_ars": "0",
  "cash_usd": "1000.00",
  "fx_rate_ccl": "1762.00"
}
```

* Amounts, quantities, prices, and `fx_rate_ccl` are **decimal strings** (`shopspring/decimal`).
* Ratios, betas, and shocks are **fractions** (`-0.08` means −8%).
* In `quotes`, `price` is always the **per-unit** price (for bonds/LECAPs quoted per 100 nominal, divide by 100 before passing it).

---

## Configuration

Command-line flags take precedence over environment variables.

| Flag | Environment variable | Default | Description |
| :--- | :--- | :--- | :--- |
| `--timeout` | `CHAOS_TIMEOUT` | `5s` | Time limit per run |
| `--workers` | — | CPU cores | Parallel workers per scenario |
| `--report-dir` | `CHAOS_REPORT_DIR` | `<tmp>/chaos-iol` | Confined directory (`os.Root`) for HTML reports |
| `--log-level` | `CHAOS_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error` (always on `stderr`) |
| `--http` | `PORT` | empty (`stdio`) | HTTP address (`:8080`, `127.0.0.1:8080`) |
| — | `CHAOS_HTTP_TOKEN` | — | Bearer token (≥ 32 characters). Required with `--http` |
| `--http-no-auth` | — | `false` | Disables the token over HTTP (local testing only) |
| `--no-color` (`attack`) | `NO_COLOR` | color on a terminal | Turns color off. Any non-empty `NO_COLOR` does the same, as does `TERM=dumb` |
| `--ascii` (`attack`) | `LC_ALL`, `LC_CTYPE`, `LANG` | automatic | Draws the bars with `#` and `+`. Automatic when the locale is not UTF-8 or `TERM=dumb` |

**Exit codes:** `0` success · `1` runtime error · `2` usage or invalid input.

---

## Security guarantees

* **No credentials, no execution:** `chaos-iol` only reads input payloads and proposes trades; it never touches IOL accounts.
* **No outbound network:** the binary runs fully offline and makes no external calls. The calibration tool in `tools/calibrate` is a separate development program that downloads data when you run it, and it is not part of the binary.
* **Log privacy:** the structured logger writes to `stderr` and never records tickers, quantities, or balances.
* **Fail-closed:** on unknown fields, out-of-range decimals, or no viable hedge, it fails with typed errors and never invents results.

---

## Known limits and next steps

* **Assumptions, partly calibrated:** betas and shocks started as sector-calibrated assumptions. A first calibration with historical data adjusted QQQ, YPFD, the total market beta of seven CEDEARs (AMZN, DIA, GOOGL, GOGL, MELI, META, MSFT) and the gold beta of GLD, and cited a measured episode for four of the six scenarios; everything else is still the original assumption. What was adopted and what was left out is in [`docs/calibration/2026-12-21.md`](docs/calibration/2026-12-21.md), and the offline tool is described in [`tools/calibrate/README.md`](tools/calibrate/README.md).
* **Curated catalog (35 instruments):** assets outside the catalog go through heuristics (LECAPs, `D`/`C` suffixes, FCI) or fall to `UNKNOWN` with a warning (if they exceed 20% of the invested value, the notice moves to the top). Options are not modeled because of their non-linear behavior. Some dollar species whose ticker differs from the underlying (such as `GOGLD` vs. `GOOGL`) have to be added to the catalog manually.
* **One trade per proposal and a swap cap:** each recommendation uses a single source asset (at most 50% of a position in `ZERO_CASH_SWAP`); without quotes it returns `quantity_requires_quote: true`. In portfolios heavily concentrated in tech, hedging to −8% with `CASH_INJECTION` can require a lot of capital (using `ZERO_CASH_SWAP` bounds the amount).
* **USD base currency:** totals are reported in USD and ARS, but the ranking and the `tau` target are evaluated in USD.
* **Roadmap:** a what-if comparison of portfolio variants, OAuth 2.1 authentication for multi-user remote deployment, full coverage of the IOL panel, and multi-trade rebalancing. The detail is in [`docs/roadmap.md`](docs/roadmap.md).
