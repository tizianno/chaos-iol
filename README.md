# chaos-iol

A stress-testing tool for investment portfolios. It runs next to InvertirOnline's (IOL) official MCP server.

An AI assistant reads your portfolio from IOL's MCP and passes it to `chaos-iol`. The tool shocks the portfolio with macro scenarios for Argentina and the US, and checks whether your tickers really diversify or all depend on one factor (for example US tech or the CCL dollar). If the worst scenario is too bad, it proposes the smallest trade that improves it without hurting the other scenarios.

`chaos-iol` never places orders and holds no IOL credentials. Only after you confirm a proposal does the assistant place an order through IOL's MCP.

> **Disclaimer.** This is a stress-testing tool, not investment advice. Betas and shocks are calibrated assumptions, not predictions. Fees, taxes, and bid-ask spreads are not modeled. No hedge is safe or guaranteed.

## Status

Work in progress (hackathon build). Only the package skeleton exists. `chaos-iol version` works; `serve`, `attack`, and `scenarios` print "not implemented" and exit with code 1.

## Build

Requires Go 1.25 or newer.

```
make build        # writes bin/chaos-iol
make test         # go test -race ./...
make tools        # installs pinned staticcheck, goimports, shadow
make lint         # format, vet, shadow, staticcheck
```

## Usage (planned)

```
chaos-iol serve                           # MCP server over stdio
chaos-iol attack --fixture tech-heavy     # offline run on a synthetic portfolio
chaos-iol scenarios                       # list the stress scenarios
chaos-iol version
```

The MCP server offers four tools: `list_chaos_scenarios`, `run_chaos_attack`, `find_antidote`, and `generate_chaos_report`.

## Configure an AI host

Two servers run side by side in the same AI host:

1. **IOL's official MCP server** is remote (`https://mcp.invertironline.com`). It reads your account and can place orders. You sign in with your IOL user and 2FA code through OAuth, so `chaos-iol` never sees your credentials.
2. **`chaos-iol`** is local and runs over stdio. It receives the portfolio from the assistant and returns the stress test.

The host must support both a remote connector and a local stdio server. Per [IOL's connection guide](https://invertironline1.zendesk.com/hc/es-ar/articles/55920386353691--C%C3%B3mo-conectar-y-operar-tu-Cuenta-de-Inversi%C3%B3n-con-IA-mediante-el-Protocolo-MCP), IOL works with ChatGPT, Claude, Grok, and OpenCode, and Gemini is not supported. Of those, Claude Desktop and OpenCode can also run a local server, so use one of them.

**Step 1: connect IOL.** In Claude, open Connectors, choose Add custom connector, name it `IOL invertironline`, use the URL `https://mcp.invertironline.com`, and sign in with your IOL credentials and 2FA. IOL's [technical documentation](https://mcp.invertironline.com/documentacion-tecnica) describes three access modes: automatic, confirm orders, and read-only. Use read-only or confirm-orders for any test, never automatic.

**Step 2: add `chaos-iol`.** Build the binary (`make build`) and add it as a local stdio server. The file and keys depend on your host. This is the usual shape, and it is not tested against a specific host yet:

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

**With OpenCode instead of Claude.** Per [OpenCode's MCP documentation](https://opencode.ai/docs/mcp-servers/), a remote server uses OAuth by default and a local server is a command started over stdio. From the project folder:

```
opencode mcp add iol --url https://mcp.invertironline.com
opencode mcp add chaos-iol -- /absolute/path/to/bin/chaos-iol serve
opencode mcp list
```

If `iol` shows `needs authentication`, open OpenCode, run `/mcps`, select `iol`, and sign in with your IOL user and 2FA (the CLI form is `opencode mcp auth iol`). The same setup by hand, in `opencode.jsonc`:

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "iol": { "type": "remote", "url": "https://mcp.invertironline.com" },
      "chaos-iol": { "type": "local", "command": ["/absolute/path/to/bin/chaos-iol", "serve"] }
    }
  }
}
```

OpenCode's docs describe this layout (`mcp.servers`) for its current version. An older version puts the server names directly under `mcp`, so check yours with `opencode mcp list`. Neither setup is tested against `chaos-iol` yet, because `serve` is not implemented.

**Step 3: ask.** For example: "Stress-test my IOL portfolio with chaos-iol and propose a hedge." The assistant reads the portfolio from IOL, calls `run_chaos_attack` and `find_antidote`, and shows the Before vs After table. It places an order only after you confirm.

## Notes

- All data arrives in the request. The binary makes no network calls and runs offline.
- `fx_rate_ccl` (ARS per USD) comes from IOL's MCP if it exposes one. If not, `chaos-iol` can derive it from two bond quotes read from IOL (peso and dollar-settled species, for example `AL30` and `AL30C`), and as a last resort the assistant asks you. The assistant never estimates it or takes it from the web.
- Never commit a real portfolio. Fixtures and tests use synthetic data only.
- The working rules, ownership, and scope are in `AGENTS.md`.
