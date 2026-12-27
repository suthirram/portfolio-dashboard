# DD-022: Glass type scale and Overview rebuild — Design Document

* **Status**: Draft v1 — owner decisions of 2026-12-27 applied (§6)
* **Implements**: [PRD-022](../prds/PRD-022-glass-type-and-overview.md)
* **Rollout plan**: [PD-066](../plans/PD-066-glass-type-and-overview.md)
* **Mockup**: [PD-066 visual](../visuals/PD-066-glass-type-and-overview.html) (theme switch, before/after, scale specimen)

## 0. Decisions at a glance

| # | Decision | Why |
|---|---|---|
| D1 | Seven text tokens and four spacing tokens, `--g-text-*` / `--g-space-*`, on `:root[data-ui="v2"]` | one scale for glass; the `g-` prefix keeps them apart from UI_2.0's `--u2-*` and from the shared theme tokens |
| D2 | The scale reuses the hero's existing size and the ui2-design skill's steps (27/15/11 px, 18 px panel padding) where glass has an equivalent | the two interfaces feel related; nothing new to learn for page work |
| D3 | The Overview moves to classes in a new `styles/glass-overview.css`, imported by `index.css` right after `glass.css` | keeps `glass.css` (1000+ lines) about surfaces; the Overview rules are a reviewable unit and the template for later pages |
| D4 | One `GlassPageHeader` component replaces the seven copied header blocks | reuse rule; one place for title size, back link, theme picker, bare vs toolbar |
| D5 | A header is **bare** when the page passes no `actions`; the component sets `page-nav-bare`, CSS draws no bar | decided in React, not by CSS guessing which children are visible (the back link and theme picker are hidden by media queries) |
| D6 | Summary-card rows keep #517's `metricRow` wrapping, moved into a `.metric-row` class | #517's no-overlap guarantee carries over unchanged |
| D7 | Colour cues stay as they are (green/red tints, `pos`/`neg`, the per-currency breakdown backgrounds) and move into classes (`is-pos`, `is-neg`, `--row-bg`) | rule 4: no visible change beyond type and spacing |
| D8 | Four frontend PRs after this docs PR, each one area of the Overview | each is reviewable alone, revertable alone, and adds a visible improvement |
| D9 | Tests: a jsdom test per component that it renders **no inline font size**, plus browser tests for hierarchy and fit on the real components | the first fails before each slice (inline sizes today); the second guards what the slice is for |

## 1. Inventory (main at 434e3a6)

| Overview part | File | `style={` | `fontSize` inline |
|---|---|---|---|
| Header, tabs, toolbar | `features/dashboard/DashboardPage.tsx` (both branches) | 23 | 8 |
| Hero | `components/PortfolioHero.tsx` | 6 | 0 (already classes) |
| Summary cards | `components/SummaryCards.tsx` | 48 | 20 |
| Currency groups | `features/holdings/HoldingsByCurrency.tsx` | 15 | 6 |
| Holdings table | `features/holdings/HoldingsTable.tsx` | 32 | 9 |
| Charts | `components/Charts.tsx` | 24 | 10 |

Sizes in use: 10, 11, 12, 13, 14, 15, 16, 18 px and the hero's `clamp(30px, 4vw, 44px)`.

Page headers (`<header className="nav-glass page-nav">`, same block each time):

| Page | Title size | Besides title, back link, theme picker | After |
|---|---|---|---|
| Account settings (`ProfilePage`) | 17 px inline | — | bare |
| Transactions | 17 px inline | act-as badge | bare + badge |
| History | 17 px inline | — | bare |
| History chart | 17 px inline | back to History | bare |
| Dividends | 17 px inline | act-as badge | bare + badge |
| Watchlist | 17 px inline | description `<p>` under the header | bare + description |
| Gold | 17 px inline | **Add purchase** button | toolbar |
| Overview (`DashboardPage`) | 18 px (`.page-title`) | role/region pills, Refresh, Add holding, user menu | toolbar, not migrated to the component (its header is bespoke) |

`SummaryCards`, `HoldingsTable`, `Charts` and `PortfolioHero` are imported only by `DashboardPage` (`HoldingsTable` via `HoldingsByCurrency`) and render only on its glass branch; UI_2.0 renders `Ui2SummaryCards`, `Ui2Holdings`, `Ui2Allocation` instead.

**`HoldingsByCurrency` is shared**: UI_2.0 renders it with `ui2Panel` and its own `renderRows`. Only its glass branch (`ui2Panel` false) moves to classes; the `ui2Panel` branch keeps its `u2-*` classes untouched, and the new classes are scoped to `data-ui="v2"` so they cannot match under UI_2.0. Slice 4's test renders both branches.

## 2. The scale

```css
:root[data-ui="v2"] {
  /* Text: hero > title > figure > strong > body > small > label */
  --g-text-hero: clamp(30px, 4vw, 44px);   /* the one key figure (unchanged) */
  --g-text-title: 1.6875rem;               /* 27px: page title, as Ui2PageIntro */
  --g-text-figure: 1.375rem;               /* 22px: a summary card's figure */
  --g-text-strong: 0.9375rem;              /* 15px: section heading, row amount */
  --g-text-body: 0.8125rem;                /* 13px: table body, descriptions */
  --g-text-small: 0.75rem;                 /* 12px: secondary amount (€ line), notes */
  --g-text-label: 0.6875rem;               /* 11px: small-caps labels and units */

  /* Spacing */
  --g-space-panel: 18px;    /* inner padding of a card or panel */
  --g-space-section: 16px;  /* gap between cards and between sections */
  --g-space-row: 8px;       /* gap between controls or rows in a group */
  --g-space-tight: 4px;     /* label to value, value to sub-line */
}
```

Weights: hero 750, title 800, figure 700, strong 700, body 400 (500 for names), small 600 for amounts / 400 for notes, label 600 uppercase `0.06em`.

Hierarchy check (the browser test asserts this order of computed `font-size`): `.hero-value` > `.g-figure` > `.metric-row-value` > `.g-label`.

Page titles come in two variants, each asserted on its own:

| Header | Pages | Title | Place in the hierarchy |
|---|---|---|---|
| bare (`page-nav-bare`, no actions) | Watchlist, History, History chart, Dividends, Transactions, Account settings | `--g-text-title` 27 px / 800 | content: between the hero and the card figure |
| toolbar (actions) | Overview, Gold | 18 px / 700 (`.page-title`, unchanged) | chrome: the bar's label; the hero or the actions lead |

## 3. Shared header

```tsx
// components/shell/GlassPageHeader.tsx
<header className={`nav-glass page-nav${actions ? '' : ' page-nav-bare'}`}>
  <div className="page-heading">
    <Link to={backTo} className="btn-icon" aria-label={backLabel} title={backLabel}>…</Link>
    <div className="page-heading-text">
      <h1 className="page-title">{title}{badge && <span className="pill page-badge">{badge}</span>}</h1>
      {description && <p className="page-description">{description}</p>}
    </div>
  </div>
  {actions && <div className="page-actions">{actions}</div>}
  <ThemePicker variant="inline" … />   {/* own useTheme + useAuth */}
</header>
```

Props: `title`, `backTo` (default `/`), `backLabel` (default "Back to dashboard"), `badge?` (act-as label), `description?`, `actions?`.

* `page-nav-bare`: no background, border, shadow or blur; `position: static; height: auto; padding: 8px 2px 0`. The title uses `--g-text-title`; the description `--g-text-body`, muted.
* Watchlist passes the description that today sits in a `<p>` under the header; the others pass none.
* Gold passes **Add purchase** as `actions` and keeps the toolbar. The Overview header stays bespoke in `DashboardPage` (pills, user menu) and only takes the title size from the scale.
* At ≤ 860 px #515's rules still apply: the theme picker shows as a 36 px icon on the right of every header, bare or not.

`useTheme` instances stay in sync through the `pd:theme` event, so the header owning its own `useTheme()` agrees with the sidebar's picker.

## 4. Class map

Summary cards (`SummaryCards.tsx`):

| Today (inline) | Class |
|---|---|
| `cardStyle` (`padding 16px 20px`, `flex 1 1 174px`, `minWidth 180`) | `.sum-card` (`padding: var(--g-space-panel)`) |
| `cardLabelStyle` | `.g-label` |
| card figure (`fontSize` 22 via accent styles) | `.g-figure` (+ `.is-accent`, `.pos`, `.neg`) |
| € sub-line | `.g-sub` |
| `metricRow(background)` | `.metric-row` + `is-pos` / `is-neg` / `style={{'--row-bg': …}}` for breakdown colours |
| row label spans | `.metric-row-label` (`.metric-row-symbol`, `.metric-row-name`) |
| row value column | `.metric-row-value` (`> small` for the second line) |
| "vs 24-12-2026 close" note | `.g-note` |

The per-currency breakdown background is a custom property because each row's colour comes from data (`var(--breakdown-inr-bg)` …); a class per currency would duplicate the theme tokens.

Currency groups and table (`HoldingsByCurrency.tsx`, `HoldingsTable.tsx`): group heading `.g-section-title`; the stat strip `.group-stats` with `.group-stat` (`.g-label` + `.g-amount` + `.g-sub`); table head `.g-label`; cells `--g-text-body`; symbol name 500.

Dashboard chrome and charts: `DashboardPage`'s header (role badge, region pill, "Updated" note, user menu) and footer render in **both** interfaces. Their classes (`dash-pill`, `dash-region`, `dash-updated`, `dash-menu-item`, `dash-footer`) are therefore unscoped, and every size is `var(--g-text-…, <today's px>)`: glass gets the token, UI_2.0 (no `--g-*` tokens) computes today's value. A browser test pins those UI_2.0 values. The filter box and `Charts` render only in glass and are scoped to `data-ui="v2"`; both chart tooltips (`chart-tooltip`) and the P&L legend move out of inline styles too, and their states (by holding, by sector, charts, each tooltip open) are scanned in the browser. The heading row above the summary cards ("Portfolio Overview", the `1 EUR = ₹…` chip) belongs to `SummaryCards` and moves with it in slice 3.

## 5. Testing

* **jsdom, per component** (fails before each slice): render with fixture data; `container.querySelectorAll('[style*="font-size"]')` is empty. Existing tests stay green unchanged (they query text and roles, not styles).
* **Browser** (`*.browser.test.ts`, real Chromium, glass stylesheet): hierarchy order of §2 in light, dark, cyber; no metric-row overlap (#517's test, kept); bare header has no background or border, toolbar header keeps them; no sideways scroll at 1280 / 768 / 390.
* **Manual**: before/after screenshots of the Overview and one bare-header page at 1280 / 768 / 390 in three themes, attached to each PR.

## 6. Decisions (owner review of 2026-12-27)

1. The Current Value figure shows in the hero and again as a summary card: **keep both** (owner). Revisit after the rebuild.
2. Bare-header title size: **27 px** (owner left it to the implementer). It matches UI_2.0's page title and stays well below the 30–44 px hero. Slice 2 checks it on Watchlist and History at 1280 / 768 / 390; if it crowds a page at 390 px, that slice steps it down to 24 px with a `max-width: 860px` rule and records why in its PR.
3. Pages after the Overview, in order (owner): **History, Transactions, Dividends, Watchlist.** Each is its own later PD on this template.
4. The P&L row tag (`Unrealised` / `Realised`) keeps its 10 px (`.metric-row-tag`), one step under `--g-text-label`, so the card looks the same; promote to 11 px only if screenshots show it too faint.
5. The currency group strip's figures keep 18 px (`.group-stat-value`), between `--g-text-strong` and `--g-text-figure`, so the strip reads as a sub-summary under the cards. It is the scale's only literal size.
