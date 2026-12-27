# PRD-022: Glass type scale and Overview rebuild

* **Status**: Draft v1 — owner decisions of 2026-12-27 applied
* **Owner**: project owner
* **Design**: [DD-022](../designs/DD-022-glass-type-and-overview.md)
* **Rollout plan**: [PD-066](../plans/PD-066-glass-type-and-overview.md)
* **Follows**: #514 (glass lighting and depth, "option A"), #517 (P&L card overlap, Watchlist fit)

## 1. Problem

The glass interface still looks less premium than UI_2.0, and #514's lighting work could not fix the rest:

1. **No type scale.** Sizes are picked one by one in more than 600 inline style objects: 10, 11, 12, 13, 14, 15, 16 and 18 px appear on the Overview alone. The hero figure is big, but the five summary cards, the currency group strips and the tables below it all read at the same weight, so nothing guides the eye after the hero.
2. **Empty headers.** Watchlist, History, the History chart, Dividends, Transactions and Account settings have a full-width glass toolbar that holds only a title (the back link and the theme picker are hidden on desktop). It is mostly empty glass at the top of the page.
3. **Seven copies of one header.** Seven glass pages write the same header block (back link, h1 with an inline 17 px size, theme picker); the Overview's title is 18 px from a class.
4. **Inline styles stop the stylesheet.** Card sheen, rim light and theme tweaks reach elements that carry a class, not inline-painted ones. Every future glass improvement on the Overview has to fight 120+ inline style objects.

## 2. Goal

Give glass one **type and spacing scale** and rebuild the **Overview** on it, in real classes, as the template the other glass pages follow later.

## 3. User stories

1. **As a user** on the glass Overview, my eye goes hero figure → summary figures → currency strips → table, because each level is visibly smaller or lighter than the one above.
2. **As a user** on Watchlist, History, Dividends, Transactions or Account settings, the page opens with its title (and, where the page has one, a one-line description), not an empty glass bar. Gold and the Overview, which have header actions, keep their toolbar.
3. **As a user**, page titles are consistent: every title-only page has the same large title (27 px / 800), and every page whose header holds actions (Overview, Gold) has the same toolbar title (18 px / 700).
4. **As a user** of light, dark or cyber, the rebuilt Overview keeps every figure, label, colour cue, click target and keyboard behaviour it has today.

## 4. Rules

1. **One scale.** Glass text sizes come from seven `--g-text-*` tokens, spacing from four `--g-space-*` tokens (DD-022 §2). New glass CSS uses only these. They are scoped to `data-ui="v2"` and do not exist in UI_2.0.
2. **Hierarchy.** Hero figure > bare page title > card figure > section heading = row amount > body > label/note. Labels are small caps, muted; amounts are tabular. A **toolbar** title (a header with actions) is chrome, not content: it stays 18 px / 700, below the card figure, because on those pages the hero or the actions lead and a 27 px title in a 60 px bar would crowd them.
3. **Headers.** A page header with no visible action is *bare*: no glass bar, the title and description sit on the page. A header with actions (Overview: Refresh, Add holding) keeps its glass toolbar. At ≤ 860 px the theme picker stays in every header (it is the only way to switch theme there, #515).
4. **No behaviour change.** Same data, same numbers and formats, same click and keyboard handling (flip cards, clickable cards, tabs, filters), same tests passing. Only presentation moves from inline styles to classes.
5. **Glass only.** UI_2.0 pages, tokens and components are not touched.
6. **Fits.** At 1280, 768 and 390 px: no sideways page scroll, nothing clipped or overlapping, in all three themes.

## 5. Out of scope

* Pages other than the Overview beyond the shared header (they follow the template in later work, page by page, owner's call).
* Changing what the Overview shows (for example the Current Value figure appearing in both the hero and the summary row): the owner chose to keep both (DD-022 §6.1).
* New fonts. Glass keeps the brand font family.
* UI_2.0.

## 6. Success

* The Overview's glass components (`SummaryCards`, `HoldingsByCurrency`, `HoldingsTable`, `Charts`, the Overview header) carry **no inline font sizes**, and their colours and spacing come from classes.
* A browser test shows the hierarchy holds (hero > card figure > row amount > label) in light, dark and cyber.
* Title-only headers render bare with a 27 px / 800 title; headers with actions keep their toolbar and an 18 px / 700 title (each asserted in light, dark and cyber); one `GlassPageHeader` replaces the seven copies.
* Shared `DashboardPage` chrome (header pills, menu, footer) computes the same sizes under UI_2.0 as before.
* Before/after screenshots at 1280 / 768 / 390 px in three themes show no lost figure, overlap or clipping.
