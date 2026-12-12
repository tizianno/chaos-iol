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

## Use it from claude.ai

Claude connects to a custom connector from Anthropic's cloud, so `chaos-iol` runs as a remote server at a public HTTPS URL ([Claude's connector guide](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp)). Two connectors work side by side:

1. **IOL's official MCP server** (`https://mcp.invertironline.com`). You sign in with your IOL user and 2FA through OAuth, so `chaos-iol` never sees your credentials. See IOL's [connection guide](https://invertironline1.zendesk.com/hc/es-ar/articles/55920386353691--C%C3%B3mo-conectar-y-operar-tu-Cuenta-de-Inversi%C3%B3n-con-IA-mediante-el-Protocolo-MCP). Choose IOL's read-only or confirm-orders access mode for any test, never automatic.
2. **`chaos-iol`**, deployed by the team. In claude.ai open Settings, Connectors, Add custom connector, and enter the server URL (`https://<host>/mcp`). Claude can send a static bearer token as a header, which the person who adds the connector enters once ([authentication options](https://claude.com/docs/connectors/building/authentication)).

Then ask, for example: "Stress-test my IOL portfolio with chaos-iol and propose a hedge." The assistant reads the portfolio from IOL, calls `run_chaos_attack` and `find_antidote`, and shows the Before vs After table. It places an order only after you confirm.

Two things to check: your Claude plan must allow two custom connectors, and the deployment must be set up (steps below, filled in once the deployment exists). Neither is tested against `chaos-iol` yet, because the HTTP transport is not implemented.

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

OpenCode's documentation describes the `mcp.servers` layout for its current version. An older version puts the server names directly under `mcp`, so check yours with `opencode mcp list`. None of these steps is tested against `chaos-iol` yet, because `serve` and the HTTP transport are not implemented.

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

This shape is the usual one and is not tested against a specific host yet.

## Deploy

Set up by the team during the hackathon: a `Dockerfile` builds a static binary, and `chaos-iol serve --http` listens on the `PORT` the platform provides. TLS is terminated by the hosting platform or a tunnel. Set `CHAOS_HTTP_TOKEN` (at least 32 characters) as a platform secret.

## Notes

- All data arrives in the request. The binary makes no outbound network calls.
- `fx_rate_ccl` (ARS per USD) comes from IOL's MCP if it exposes one. If not, `chaos-iol` can derive it from two bond quotes read from IOL (peso and dollar-settled species, for example `AL30` and `AL30C`), and as a last resort the assistant asks you. The assistant never estimates it or takes it from the web.
- Never commit a real portfolio. Fixtures and tests use synthetic data only.
- The working rules, ownership, and scope are in `AGENTS.md`.
