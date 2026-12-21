# Calibration proposal

Data up to 2026-12-12. This is a proposal for review: nothing in `internal/catalog/data` was changed. Betas are assumptions estimated from past data, not predictions.

## Assumptions

- QQQ is the proxy of US_TECH.
- Argentine shares use the CCL pass-through 1 + gamma.

## Summary

| Method | Assets |
| --- | --- |
| regression | 3 |
| definition | 1 |
| analytical | 1 |
| keep | 1 |

Kept with their catalog betas: ALUA.

Betas that change by more than 0.30: 3, in 3 assets.

## Changes against the catalog

| Asset | Method | Factor | Catalog | Proposed | Change | Over 0.30 |
| --- | --- | --- | --- | --- | --- | --- |
| GLD | regression | COMMODITIES | 0.90 | 0.40 | -0.50 | **yes** |
| GLD | regression | US_BROAD | 0.00 | 0.10 | +0.10 |  |
| NVDA | regression | US_BROAD | 0.25 | 0.26 | +0.01 |  |
| NVDA | regression | US_TECH | 1.45 | 1.46 | +0.01 |  |
| S29E7 | analytical | ARS_RATES | 0.85 | 0.08 | -0.77 | **yes** |
| WILD | regression | US_BROAD | 0.00 | 0.20 | +0.20 |  |
| WILD | regression | US_TECH | 0.00 | 5.00 | +5.00 | **yes** |

WILD: a beta was cut to the catalog limit of 5 on US_TECH.

## Regression fit

R2 out of sample is measured on the last 30% of the weeks, which the choice of the penalty never used. A negative value means the fit does worse than the mean.

| Asset | Series | Window (years) | Weeks | Penalty | R2 in sample | R2 out of sample | Note |
| --- | --- | --- | --- | --- | --- | --- | --- |
| GLD | GLD | 5 | 260 | 0.1 | 0.300 | -0.100 | worse than the mean out of sample |
| NVDA | NVDA | 5 | 260 | 0.1 | 0.812 | 0.550 |  |
| WILD | NVDA | 5 | 260 | 0.1 | 0.500 | 0.300 |  |

## Window sensitivity

A beta that moves by more than 0.30 between windows is not stable, and the proposal for it should be read with care.

| Asset | Factor | 5y | 3y | 2y | Spread | Over 0.30 |
| --- | --- | --- | --- | --- | --- | --- |
| GLD | COMMODITIES | 0.40 | 0.60 | 0.10 | 0.50 | **yes** |
| GLD | US_BROAD | 0.10 | 0.10 | 0.10 | 0.00 |  |
| NVDA | US_BROAD | 0.26 | 0.31 | n/a | 0.05 |  |
| NVDA | US_TECH | 1.46 | 1.20 | n/a | 0.26 |  |
| WILD | US_BROAD | 0.20 | n/a | n/a | 0.00 |  |
| WILD | US_TECH | 5.00 | n/a | n/a | 0.00 |  |

Windows that could not be calibrated:

- NVDA, 2 years: too few weeks to calibrate

## Gold versus commodities

GLD is regressed with COMMODITIES, which is the return of a broad commodity fund. Its COMMODITIES beta is 0.90 in the catalog and 0.40 in the proposal. By window: 5y 0.40, 3y 0.60, 2y 0.10.

A large gap means gold does not move with that basket. The choice is between keeping GLD on COMMODITIES with a documented override, or adding a separate gold factor in a later version. It is not decided here.

## Impact on the sample portfolios

Each portfolio is stress-tested with the catalog betas and with the proposed ones. The hedge is the best proposal in CASH_INJECTION mode with the default target.

### tech-heavy

**Changed:** the false-diversification alert goes from yes to no; the worst scenario changes from us_tech_crash to ars_devaluation; the best antidote or the hedge status changes.

|  | Catalog betas | Proposed betas |
| --- | --- | --- |
| Worst scenario | us_tech_crash (-18.8%) | ars_devaluation (0.0%) |
| Dominant factor | US_TECH | US_BROAD |
| HHI by factor | 0.9000 | 0.5000 |
| FDI | 0.7300 | 0.3300 |
| False-diversification alert | yes | no |
| Hedge status | PROPOSALS | NO_HEDGE_NEEDED |
| Antidotes, best first | GLD, SPY | none |
| Best hedge amount (USD) | 1714.29 | none |

| Scenario | Catalog betas | Proposed betas |
| --- | --- | --- |
| ars_devaluation | 0.0% | 0.0% |
| us_tech_crash | -18.8% | -5.0% |

## Historical episodes

What each factor did in a real episode, next to the shock the catalog scenario applies. The scenario shocks stay as round numbers; this is the evidence for them.

| Episode | Factor | Period | Realized | Scenario | Scenario shock | Source |
| --- | --- | --- | --- | --- | --- | --- |
| 2020 oil | COMMODITIES | 2020-01-06 to 2020-04-20 | -28.0% | commodity_crash | -25.0% | Tiingo DBC |
| 2022 tech | US_TECH | 2022-01-03 to 2022-12-30 | -33.0% | us_tech_crash | -18.0% | Tiingo QQQ |

## Warnings

- ALUA: no ADR \| no series second line
