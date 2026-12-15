# PRD-018: Year in Review — Investment Recap

* **Status**: Draft v1
* **Owner**: project owner

## Problem

The owner has no way to see how their portfolio performed across a full calendar year as a cohesive story. The History page shows raw monthly rows; the dashboard shows current state. Neither surfaces "what happened this year" in a meaningful, shareable form.

## Goal

A `/recap/:year` page that presents the owner's investment year as a card-by-card cinematic reveal — inspired by Spotify Wrapped — covering capital deployed, portfolio growth, dividends received, realized gains, best/worst performers, and XIRR. The page is accessible to the authenticated user only; it loads its data once on open (no live price polling).

## User stories

1. **As the owner**, I open `/recap/2025` and see an animated sequence of stat cards that tells the story of my year.
2. **As the owner**, I can share the link with anyone who is logged in (admin can view any user's recap; user sees their own).
3. **As the owner**, I can navigate forward/backward through cards with keyboard arrows or tap on mobile.
4. **As a super admin**, I can view `/recap/:year?userId=<id>` for any user (act-as parity).

## In scope

* Backend: `GET /api/recap/:year` — single JSON response with all aggregated stats for the year
* Frontend: animated reveal page with ~8 stat cards (see §Cards)
* Accessible from the History page ("View year recap" button per year row)
* Glass and ui2 shells both supported (same route, same data)

## Out of scope

* Multi-year comparison
* PDF export (future)
* Push notification / email summary
* Gold performance breakdown (data present but excluded from v1 to keep scope tight)

## Cards (v1)

| # | Title | Stat |
|---|---|---|
| 1 | **Opening act** | Portfolio value on Jan 1 vs Dec 31 (or first/last snapshot of the year) |
| 2 | **You invested** | Total capital deployed (sum of `buy` amounts in the year) |
| 3 | **Trades made** | Count of buy + sell events; new holdings added |
| 4 | **Dividends** | Total dividend income for the year, per currency |
| 5 | **Realized gains** | Net realized P&L from sell events during the year |
| 6 | **Star performer** | Holding with highest % gain (close vs avg cost at year-end) |
| 7 | **One to watch** | Holding with lowest % gain (or biggest loss) |
| 8 | **Your XIRR** | Annualized return for the year across all holdings |

## Success criteria

* Page loads in < 2 s on a portfolio with 50 holdings and 5 years of history
* All cards render correctly with zero transactions in the year (graceful empty states)
* No new dependency introduced on either side
* Passes the three PR gates: no regression, adds value alone, ships a failing test
