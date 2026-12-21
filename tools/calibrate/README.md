# calibrate

A development tool that proposes new betas for the catalog from historical data. It is outside the `chaos-iol` binary, which stays free of network code.

It **only proposes**. It writes a report and a JSON file to a directory you choose, and never changes `internal/catalog/data`. It refuses an output directory inside the catalog, also through a link. Adopting a proposal is a separate change that you review.

## What you need

- A Tiingo API key in the environment: `TIINGO_API_KEY`. The tool never prints it, and never puts it in a URL, a cache file, or an error.
- Three durations, in years. They have no defaults, because the report states every number it used:
  - `--rates-factor-years`: the duration of the instrument behind `ARS_RATES`.
  - `--money-market-years`: the duration of a peso money market fund.
  - `--sovereign-duration-years`: the modified duration that turns a change in country risk into the return of `AR_SOVEREIGN`.

## Run

Check the flags and the plan first. This makes no request and needs no key:

```sh
go run ./tools/calibrate --dry-run \
  --rates-factor-years 0.25 --money-market-years 0.1 --sovereign-duration-years 3
```

The three durations above are only an example of the format. Choose your own.

Then run it:

```sh
export TIINGO_API_KEY=...
go run ./tools/calibrate --out-dir calibration-out --end 2026-12-12 \
  --rates-factor-years 0.25 --money-market-years 0.1 --sovereign-duration-years 3
```

It writes `calibration-<end date>.md` (the report) and `calibration-<end date>.json` (the proposal) to `--out-dir`, with mode `0600`. A second run for the same date fails instead of overwriting, unless you pass `--force`. `/calibration-out/` is ignored by git.

Give `--end` explicitly to get a result you can reproduce: without it the end date is today.

## Run again without the network

Every download is kept in a cache outside the repo (the user cache directory, or `--cache-dir`). To run again on the same data, for example after changing a duration:

```sh
go run ./tools/calibrate --offline --out-dir calibration-out --end 2026-12-12 --force \
  --rates-factor-years 0.25 --money-market-years 0.1 --sovereign-duration-years 3
```

`--offline` needs no key and cannot reach the network: a series that is not in the cache is an error. It needs the same `--end` as the run that filled the cache, because the cache is keyed by the dates asked for, and it asks for that explicitly.

## Flags

| Flag | Meaning |
| --- | --- |
| `--catalog-dir` | Directory with `assets_byma.json`, read only. Default `internal/catalog/data`. It must match the catalog built into the tool. |
| `--cache-dir` | Where downloaded series are kept. Default: the user cache directory. |
| `--out-dir` | Where the report and the proposal go. Required, except with `--dry-run`. |
| `--end` | Last day of the data, `YYYY-MM-DD`. Required with `--offline`. |
| `--windows` | Window lengths in years. Default `5,3,2`. The first is the base and gives the proposal. |
| `--rates-factor-years`, `--money-market-years`, `--sovereign-duration-years` | Required, see above. |
| `--min-interval` | Shortest time between two requests. Default `2s`. |
| `--max-retries` | Times a request is repeated after a `429`. Default `3`. |
| `--dry-run` | Validate and list what would be downloaded. |
| `--offline` | Use only the cache. |
| `--force` | Overwrite the output files of the same date. |

Exit codes: `0` on success, `1` when the run fails, `2` for a usage error.

## What the report has

Assumptions, the betas that change against the catalog (flagging a change over 0.30), the fit of each regression with R2 in sample and out of sample, how the betas move between windows, the gold versus commodities question, the effect on the sample portfolios (worst scenario, concentration, the false-diversification alert, the best hedge), and what the factors did in real episodes next to the scenario shocks.

An asset whose series cannot be had keeps its catalog betas, with a warning. A factor series that cannot be had stops the run.

## Sources

- US prices: Tiingo, adjusted close, so returns include dividends and splits.
- CCL dollar and country risk: ArgentinaDatos, a community service that is not official.

Check a result that matters against a second source. Raw prices are licensed data: they stay in the cache outside the repo, and only the derived results are shared or committed.
