# chaos-iol

A stress-testing tool for investment portfolios. It runs next to InvertirOnline's (IOL) official MCP server.

An AI assistant reads your portfolio from IOL's MCP and passes it to `chaos-iol`. The tool shocks the portfolio with macro scenarios for Argentina and the US, and checks whether your tickers really diversify or all depend on one factor (for example US tech or the CCL dollar). If the worst scenario is too bad, it proposes the smallest trade that improves it without hurting the other scenarios.

`chaos-iol` never places orders and holds no IOL credentials. Only after you confirm a proposal does the assistant place an order through IOL's MCP.

> **Disclaimer.** This is a stress-testing tool, not investment advice. Betas and shocks are calibrated assumptions, not predictions. Fees, taxes, and bid-ask spreads are not modeled. No hedge is safe or guaranteed.

## Status

Work in progress (hackathon build). These parts run and are tested:

- `chaos-iol version`, `scenarios`, and `attack --fixture NAME` (offline, synthetic data).
- `chaos-iol serve` over stdio and over Streamable HTTP, with the four MCP tools.

`find_antidote` and `generate_chaos_report` depend on the hedge optimizer, which is not merged yet, so they are not usable end to end. The claude.ai connector and the Docker image are not tested yet.

## Build

Requires Go 1.25 or newer.

```
make build        # writes bin/chaos-iol
make test         # go test -race ./...
make tools        # installs pinned staticcheck, goimports, shadow
make lint         # format, vet, shadow, staticcheck
```

## Usage

```
chaos-iol serve                           # MCP server over stdio
chaos-iol serve --http ADDR               # MCP server over Streamable HTTP (needs CHAOS_HTTP_TOKEN)
chaos-iol attack --fixture tech-heavy     # offline run on a synthetic portfolio
chaos-iol attack --fixture tech-heavy --json
chaos-iol scenarios                       # list the stress scenarios
chaos-iol version
```

Fixtures: `tech-heavy`, `ars-heavy`, `balanced`, `unknown-ticker`. `attack --fixture tech-heavy` prints the worst scenario (`us_tech_crash`) and the false-diversification alert.

Exit codes: `0` success, `1` runtime error, `2` usage or invalid input.

Flags for `serve` and `attack`, each with an environment variable (the flag wins): `--timeout` (`CHAOS_TIMEOUT`, default `5s`), `--report-dir` (`CHAOS_REPORT_DIR`, default `<tmp>/chaos-iol`), `--log-level` (`CHAOS_LOG_LEVEL`, default `info`), and `--workers`. Logs go to stderr and never contain portfolio data.

### MCP tools

`list_chaos_scenarios`, `run_chaos_attack`, `find_antidote`, and `generate_chaos_report`. The input is flat: the portfolio fields are at the top level, with no `portfolio` object.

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

- Amounts, quantities, prices, and `fx_rate_ccl` are decimal **strings**. `fx_rate_ccl` is ARS per USD and is required.
- Ratios and shocks are fractions: `-0.08` means -8%.
- `run_chaos_attack` also takes the optional `scenario_ids` (default all) and `base_currency` (only `USD`).
- `find_antidote` and `generate_chaos_report` also require `mode` (`CASH_INJECTION` or `ZERO_CASH_SWAP`) and take the optional `target_max_drawdown`, `max_budget_usd`, and `quotes` (`price` is per one unit).
- `generate_chaos_report` over stdio needs `output_path` and writes the HTML inside the report directory. Over HTTP it returns the HTML inline and rejects `output_path` and `force`.
- A rejected input comes back as a tool error with `kind`, `field`, and `message`.

### HTTP mode

```
export CHAOS_HTTP_TOKEN=<at least 32 characters>
chaos-iol serve --http 127.0.0.1:8080     # or set PORT=8080 and run: chaos-iol serve
```

- `--http ADDR` wins over `PORT`, which means `:PORT`. With neither, `serve` uses stdio.
- `CHAOS_HTTP_TOKEN` is read from the environment only and must have at least 32 characters. Without it, `serve --http` exits with code 2. `--http-no-auth` skips the token for a local test and logs a warning.
- `POST /mcp` needs `Authorization: Bearer <token>`. A missing or wrong token gets `401` with `WWW-Authenticate: Bearer`. The check runs before the in-flight limit, so a caller without the token never takes one of the 16 slots (more requests get `503` with `Retry-After: 1`).
- `GET /healthz` returns `200` and `ok`, with no token.
- Bodies over 1 MiB get `413`. On `SIGINT` or `SIGTERM` the server drains for up to 10 seconds.
- The binary serves plain HTTP. TLS must be terminated by the host or a tunnel.

Checked by hand on a local run: `/healthz` returned `200`, `POST /mcp` without a token returned `401`, and `tools/list` with the token returned the four tools.

## Use it from claude.ai

Claude connects to a custom connector from Anthropic's cloud, so `chaos-iol` runs as a remote server at a public HTTPS URL ([Claude's connector guide](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp)). Two connectors work side by side:

1. **IOL's official MCP server** (`https://mcp.invertironline.com`). You sign in with your IOL user and 2FA through OAuth, so `chaos-iol` never sees your credentials. See IOL's [connection guide](https://invertironline1.zendesk.com/hc/es-ar/articles/55920386353691--C%C3%B3mo-conectar-y-operar-tu-Cuenta-de-Inversi%C3%B3n-con-IA-mediante-el-Protocolo-MCP). Choose IOL's read-only or confirm-orders access mode for any test, never automatic.
2. **`chaos-iol`**, deployed by the team. In claude.ai open Settings, Connectors, Add custom connector, and enter the server URL (`https://<host>/mcp`). Claude can send a static bearer token as a header, which the person who adds the connector enters once ([authentication options](https://claude.com/docs/connectors/building/authentication)).

Then ask, for example: "Stress-test my IOL portfolio with chaos-iol and propose a hedge." The assistant reads the portfolio from IOL, calls `run_chaos_attack` and `find_antidote`, and shows the Before vs After table. It places an order only after you confirm.

Two things to check: your Claude plan must allow two custom connectors, and the deployment must be set up (steps below, filled in once the deployment exists). Neither is tested against `chaos-iol` in claude.ai yet; only the local HTTP checks above were run.

**Privacy.** On the deployed server your portfolio travels over the network, and whoever hosts it can see the traffic. `chaos-iol` stores nothing and logs no portfolio data. Use the synthetic fixtures for public demos.

## Use it from OpenCode

[OpenCode](https://opencode.ai/docs/mcp-servers/) can use both servers too. A remote server uses OAuth by default.

1. **IOL's MCP server.** Add it and sign in with your IOL user and 2FA:

   ```
   opencode mcp add iol --url https://mcp.invertironline.com
   opencode mcp list
   ```

   If `iol` shows `needs authentication`, open OpenCode, run `/mcps`, select `iol`, and sign in. The command line form is `opencode mcp auth iol`. Choose IOL's read-only or confirm-orders access mode for any test, never automatic.

2. **`chaos-iol`, deployed.** It is a remote server that expects a bearer token, so turn OAuth off for it and send the token as a header. Set `CHAOS_HTTP_TOKEN` in your environment first. In `opencode.jsonc`:

   ```jsonc
   {
     "$schema": "https://opencode.ai/config.json",
     "mcp": {
       "servers": {
         "iol": { "type": "remote", "url": "https://mcp.invertironline.com" },
         "chaos-iol": {
           "type": "remote",
           "url": "https://<host>/mcp",
           "oauth": false,
           "headers": { "Authorization": "Bearer {env:CHAOS_HTTP_TOKEN}" }
         }
       }
     }
   }
   ```

3. **`chaos-iol`, local (development).** OpenCode starts the binary over stdio:

   ```
   opencode mcp add chaos-iol -- /absolute/path/to/bin/chaos-iol serve
   ```

OpenCode's documentation describes the `mcp.servers` layout for its current version. An older version puts the server names directly under `mcp`, so check yours with `opencode mcp list`. None of these OpenCode steps is tested against `chaos-iol` yet.

## Run it locally (stdio)

For development, `chaos-iol serve` speaks MCP over stdio, the way a local host such as Claude Desktop starts a server:

```json
{
  "mcpServers": {
    "chaos-iol": {
      "command": "/absolute/path/to/bin/chaos-iol",
      "args": ["serve"]
    }
  }
}
```

This shape is the usual one. The stdio server itself is tested with the real binary (initialize, `tools/list`, one `run_chaos_attack` call, stdout carries only JSON-RPC), but it is not tested against a specific host.

## Deploy

The `Dockerfile` builds a static binary (`--build-arg VERSION=...` sets the version) and starts `chaos-iol serve`, which listens on the `PORT` the platform provides (the image sets `PORT=8080`). The image and the hosting are not tested yet. TLS is terminated by the hosting platform or a tunnel. Set `CHAOS_HTTP_TOKEN` (at least 32 characters) as a platform secret.

## Notes

- All data arrives in the request. The binary makes no outbound network calls.
- `fx_rate_ccl` (ARS per USD) comes from IOL's MCP if it exposes one. If not, `chaos-iol` can derive it from two bond quotes read from IOL (peso and dollar-settled species, for example `AL30` and `AL30C`), and as a last resort the assistant asks you. The assistant never estimates it or takes it from the web.
- Never commit a real portfolio. Fixtures and tests use synthetic data only.
- The working rules, ownership, and scope are in `AGENTS.md`.
