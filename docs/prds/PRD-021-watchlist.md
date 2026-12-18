# PRD-021: Watchlist

* **Status**: Draft v1 — owner decisions of 2026-12-18 applied
* **Owner**: project owner
* **Design**: [DD-021](../designs/DD-021-watchlist.md)
* **Rollout plan**: [PD-065](../plans/PD-065-watchlist.md)

## 1. Problem

A user who is interested in a stock but does not hold it has nowhere to keep it. They must add a fake holding (which pollutes totals, snapshots and XIRR) or keep a list outside the app. There is also no place that shows the market context of a symbol (day range, 52-week range, P/E) next to what the user paid for it.

## 2. Goal

A **Watchlist** page where every user keeps a private list of symbols. Each row shows live market data; a symbol the user also holds additionally shows their average cost and unrealised P&L. Symbols a user watches reach the super admin's Logos "New" tab automatically, so a logo can be curated without the user doing anything.

## 3. User stories

1. **As a user**, I add a symbol (ticker typed, validated with the same **Test** button as the holding form) to my watchlist and remove it later.
2. **As a user**, each row shows the current price, today's change, today's high/low, the 52-week high/low and the P/E when Yahoo has one.
3. **As a user**, a symbol I also hold shows my average cost, quantity and unrealised P&L %, so I can compare the market price with what I paid.
4. **As a user**, I filter the list with tabs: **All**, **Holdings** (symbols I hold) and **Nil** (symbols I do not hold).
5. **As a user**, adding a symbol I already watch is refused with a clear message, and a list is capped at 50 symbols.
6. **As the super admin**, a symbol any user watches appears in the Logos **New** tab (until decided) without anyone suggesting a logo.
7. **As a user**, I see how a watched symbol has moved since I added it, and a price history for it, from day one: the past year is loaded when a symbol is first watched.

## 4. Rules

1. **Private.** A watchlist belongs to one user. No admin or super admin act-as view of it; no endpoint reads another user's list.
2. **No portfolio effect.** A watchlist entry is not a holding: it never appears in `/summary`, `/prices`, snapshots, history, XIRR or any ledger.
3. **Cap.** At most **50** symbols per user, a hard limit (owner decision 2026-12-18): there is no override and no paid tier. The 51st add is refused with "Watchlist is full (50). Remove a symbol to add another." The user makes room by removing an existing symbol, which frees its place at once; nothing is evicted automatically, and the app never removes a symbol on its own to admit a new one.
4. **Symbols** use the app's symbol format (`TCS.NS`, `RELIANCE.BO`, `AAPL`). They are normalised (trim, upper-case); `TCS.NS` and `tcs.ns` are the same entry. A symbol Yahoo cannot price is refused at add time.
5. **Held means quantity > 0.** A symbol fully sold down is **Nil**, not Holdings: there is no live position to compare against.
6. **Tabs** are a view over one list: `All` = every row, `Holdings` = rows with `held`, `Nil` = rows without. Each tab shows its count. The active tab lives in the URL (`?tab=holdings`).
7. **Missing data is blank, never zero.** Funds, ETFs and gold ETFs have no P/E; a quote without a 52-week range shows `—`. A row whose price lookup fails still lists, with `—` for market fields.
8. **Held figures** use the holding's own currency and the existing holding-quote rule (a USD quote on a EUR holding converts at the live rate), so numbers match the dashboard. Market figures (price, ranges, P/E) stay in the listing's own currency, and held figures (average cost, P&L) are in the holding's currency; each is labelled. A position with zero average cost shows quantity and a blank P&L. "Change since added" compares the symbol's price now with its price when added, both in the listing currency, and does not depend on whether the symbol is held.
9. **Logos.** Rows show the viewer's logo map entry for the symbol, else the letter tile — the same `StockIcon` as everywhere. Adding a symbol creates no logo state by itself; the symbol is only *listed* for the super admin.

10. **Symbol history is shared, not per user.** Daily prices of watched symbols are stored once per (symbol, trading day) in their own collection, whoever watches them. User snapshots (`portfolio_snapshots`), `healSnapshots` and `RecomputeFrom` are **not changed**: a held symbol's history stays where it is today. Held-only symbols (not watched) get no row in the new store.
11. **Kept forever.** No expiry. The first time any user watches a symbol, the past year of daily prices is loaded once; later watchers reuse it. After that the daily `snapshot` job appends one row per watched symbol per trading day.
12. **52-week range from our own data when we have it.** When our stored history covers the trailing year (enough daily rows and a recent last row), the 52-week high/low is computed from it plus today's live range; otherwise Yahoo's figure is used. A symbol nobody watched for a while has a gap: the next watch or daily run repairs it from Yahoo. If a repair fails, the symbol stays marked as needing repair until one succeeds (new daily rows never hide the gap), and meanwhile Yahoo's figure is shown, never a partial local one.

## 5. Out of scope

* Search-as-you-type symbol lookup (owner: no; the **Test** button is the validation).
* Alerts, target prices, notes, folders, sorting beyond the table's column sort.
* A user suggesting a logo for a symbol they only watch (suggestion still requires holding it; unchanged from PRD-020).
* Admin act-as and any cross-user watchlist reporting.
* Changing, deduplicating or migrating existing user snapshots, and snapshotting held-only symbols into the shared store.
* Live price and P/E still come from Yahoo; only history and the 52-week range move to stored data.

## 6. Success

* A user can add, list and remove symbols; the cap and duplicate rules hold.
* Held rows match the dashboard's average cost and P&L for the same holding.
* A watched, logo-less symbol shows in the Logos New tab and drops out when the last watcher removes it (and nobody holds it).
* Two users watching the same symbol produce one history row per day, not two; re-running the snapshot job the same day adds nothing.
* A newly watched symbol has about a year of history immediately; existing user snapshots are byte-identical before and after.
