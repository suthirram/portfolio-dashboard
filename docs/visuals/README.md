# Visual specs

Design deliverables for planned UI changes: annotated frame sets showing what
a change looks like before it is built.

There is no Figma account wired into this project, so a visual spec here is a
**self-contained HTML page**, authored against
[`frontend/src/styles/tokens.css`](../../frontend/src/styles/tokens.css) and
playing the role a Figma frame set would — labelled artboards, numbered
annotations, edge-state coverage. Keeping the mockup in the repo next to the
PRD/DD/PD means it is reviewed in the same PR as the plan it illustrates, and
a token change that invalidates a frame shows up in a diff.

## Conventions

* One file per plan: `PD-0xx-<slug>.html`. No build step, no external
  requests — open it directly in a browser (`open docs/visuals/<file>.html`).
* **Start every file with `<!doctype html>`, `<meta charset="utf-8">` and a
  viewport meta**, then `<title>`/`<style>` — no `<html>`/`<head>`/`<body>`.
  The Artifact publisher wraps the page in its own skeleton (where the extra
  doctype is a harmless no-op), but a file opened locally gets no wrapper:
  without these lines it renders in quirks mode (broken table/box sizing)
  and may decode `—`/`₹`/`€` as Windows-1252 garbage.
* **Palettes are copied from `tokens.css`, never invented.** A frame that
  drifts from the shipped tokens is worse than no frame. Each page carries a
  switcher for the three shipped themes (dark, light, cyberpunk) so a
  reviewer can check the change holds in all of them.
* Frames are numbered and each carries annotations tied to the PRD/DD section
  it realises, plus a table mapping frames to the plan's task numbers.
* Mockups use **real-looking data** (actual symbol formats, both the INR/EUR
  and the USD case) and are explicitly labelled "not production markup" —
  they are illustrations, not components to copy.
* Reused components are drawn too, marked as reused, so a hand-off ("this
  view navigates, that modal writes") is visible rather than assumed.

## Index

| Plan | Spec | Published link | Covers |
|---|---|---|---|
| [PD-047](../plans/PD-047-all-transactions-view.md) | [`PD-047-all-transactions-view.html`](PD-047-all-transactions-view.html) | [view](https://claude.ai/code/artifact/f9a60fc0-e8c3-4ae9-9549-02af56e6f52c) | Dashboard entry point, `/transactions` default + filtered states, the reused per-holding editor, empty + admin act-as states, column map |
| [PD-048](../plans/PD-048-dividend-history.md) | [`PD-048-dividend-history.html`](PD-048-dividend-history.html) | [view](https://claude.ai/artifact/N1DGvkdmVHjUyVG5gxiUv6) | Dashboard dividend figures, Dividends INR/EUR tabs + analytics, add/edit, import (choose file / confirm share names / preview / result), delete all, History dividends column, dedup examples |
| [PD-049](../plans/PD-049-month-performance.md) | [`PD-049-month-performance.html`](PD-049-month-performance.html) | [view](https://claude.ai/artifact/UFs22YQtmgsJYMcQXCoGkD) | History month performance card: the owner's October 2026 figures above the table, investment delta pill, live / first-month / hidden / opens-from-zero states, charts-on-top placement, phone width, formula table |
| [PD-050](../plans/PD-050-investment-delta-chart.md) | [`PD-050-investment-delta-chart.html`](PD-050-investment-delta-chart.html) | [view](https://claude.ai/artifact/Q4prvDBoa4Woq55Nu4ndM3) | Transactions investment delta panel below the filters: collapsed handle bar, expanded Jan–Dec bar + line chart (Oct 2026 tooltip, today's live row in the current month, reload after a ledger edit), another year / opens-from-zero / loading / empty (baseline-only included) / error / first-year states, no panel in act-as, phone width, series table |
| [PD-051](../plans/PD-051-trade-csv-import.md) | [`PD-051-trade-csv-import.html`](PD-051-trade-csv-import.html) | [view](https://claude.ai/artifact/E9QgoLHTdo5iDUJVkQf9fd) | Trades CSV import, interactive: Import CSV entry, the click-through dialog (choose file / confirm symbols with map-create-leave / preview / result) with opening-balance and re-upload toggles, all 63 rows of the owner's file classified live, a date-reader playground, the four row outcomes, the ACID commit with a failure simulator, phone width |
| [PD-052](../plans/PD-052-investment-delta-from-transactions.md) | [`PD-052-investment-delta-from-transactions.html`](PD-052-investment-delta-from-transactions.html) | [view](https://claude.ai/artifact/PXcEJhW656MgPrhmNDKhUs) | Investment delta from the ledger, interactive: the panel with the per-user switch simulated (ledger vs History, months without rows), a ledger playground (add / remove trades; every month recomputed by a port of the server replay, both versions side by side), the super-admin switch in Admin → Users, the live API response, states (loading / empty / error / gold down) |
| [PD-054](../plans/PD-054-glass-ui.md) | [`PD-054-glass-ui.html`](PD-054-glass-ui.html) | not yet published | Glass UI, interactive on the shipped CSS: the app in the shell (nav, hero, toasts, ⌘K palette) with theme / glass on-off / desktop-phone / reduced transparency / reduced motion / missing-close switches, Admin → Users switch with the self-flip, a palette matching playground, the scoping table |
| [PD-055](../plans/PD-055-stock-xirr.md) | [`PD-055-stock-xirr.html`](PD-055-stock-xirr.html) | not yet published | Stock XIRR: the India group strip with the XIRR stat, the holdings table's XIRR column and TOTAL with starred caveats (under a year, undated opening), edge states (sold out, no flows, dead quote, failed request, act-as, other currency), an interactive timing playground on a port of the backend solver, the flow mapping |
| [PD-059](../plans/PD-059-ui-2.md) | [`PD-059-ui-2.html`](PD-059-ui-2.html) · [review guide](PD-059-ui-2-guide.md) | not yet published | UI_2.0: 14 numbered offline frames with theme/width controls, the original sidebar, Overview/holding dialogs, overall FX/gold edge states, History re-fetch, Transactions/Dividends/Gold, User/Admin/Super admin perspectives, interface picker, Branding fonts and Profile; annotations and slice mapping; [original reference](PD-059-ui-2-reference.html) retained |

| PD-064 | [`PD-064-company-logos.html`](PD-064-company-logos.html) | not yet published | Company logos in UI_2.0 and glass, interactive on one simulated store: Overview tiles, the glass holdings table gaining the same tile (logo / letters, per-viewer Pending, two symbols one logo), the Edit dialog's logo section in every state, Administration → Logos (New / Pending / Decided / Removed with approve, reject, remove, delete, a stale-approve simulator), the API log with DD-020 status codes and the viewer's `GET /api/logos` map, theme + viewer switches |

Published links are private to the repo owner until shared from the page's
share menu; the committed HTML is the source of truth either way.
