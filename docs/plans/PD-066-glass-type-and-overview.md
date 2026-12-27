# PD-066: Rollout plan — Glass type scale and Overview rebuild

* **Status**: Draft v1 — owner decisions of 2026-12-27 applied (keep both Current Value figures, 27 px titles, next pages History → Transactions → Dividends → Watchlist)
* **Owner**: project owner
* **Goal**: Glass gets one type and spacing scale; title-only page headers stop being empty glass bars; the Overview moves from inline styles to classes on that scale, as the template for the other glass pages. No data or behaviour changes.
* **Architecture**: `--g-text-*` / `--g-space-*` tokens and the shared header rules in `styles/glass.css`; a `GlassPageHeader` component replaces seven copied header blocks; the Overview's glass presentation moves into a new `styles/glass-overview.css` (imported after `glass.css`), area by area: summary cards, currency groups and table, dashboard chrome and charts.
* **Tech stack**: React 18, TypeScript, Vite, plain CSS (cascade scoped by `:root[data-ui="v2"]`), vitest + Testing Library (jsdom), the Playwright browser harness (`src/test/browser/harness.ts`). No new dependencies.
* **Spec**: [PRD-022](../prds/PRD-022-glass-type-and-overview.md) · [DD-022](../designs/DD-022-glass-type-and-overview.md) · [mockup](../visuals/PD-066-glass-type-and-overview.html)
* **Builds on**: #514 (lighting, merged), #517 (P&L overlap + Watchlist fit; must merge before Task 3, which starts from its `metricRow`).

## Rules this plan follows

| Rule | How it shows up |
|---|---|
| Reuse before writing | one `GlassPageHeader` for seven copies; #517's `metricRow` becomes `.metric-row`; `clickableCard`, `useCardFlip`, `ThemePicker`, `useTheme` reused |
| Branch → PR, never `main` | one branch per PR from `main` |
| Frontend and backend never in one PR | frontend only; no backend change |
| Three gates per slice | PR sequence table |
| PR body < 200 words: What / How to test / No regression | each task's PR step |
| Behaviour tests | each slice: a jsdom test that fails before it, plus a browser test on real CSS |
| `ui2-design` skill review | each PR: screenshots at 1280 / 768 / 390 in light, dark, cyber |
| Naming, lint | descriptive locals; `npm run lint:changed -- origin/main` before each commit |
| Gitmoji, subject ≤ 50 chars, no AI attribution | every commit and PR |
| Edit tool for source | every Modify step is an Edit (current → replacement) |

## File map

| Action | File | Responsibility |
|---|---|---|
| Create | `docs/prds/PRD-022-…`, `docs/designs/DD-022-…`, `docs/plans/PD-066-…`, `docs/visuals/PD-066-…html` | this docs PR |
| Modify | `frontend/src/styles/glass.css` | `--g-text-*` / `--g-space-*` tokens; `.page-title`, `.page-nav-bare`, `.page-heading`, `.page-description`, `.page-badge`, `.page-actions` |
| Create | `frontend/src/components/shell/GlassPageHeader.tsx` (+ `.test.tsx`) | the shared glass page header |
| Modify | `features/auth/ProfilePage.tsx`, `features/transactions/TransactionsPage.tsx`, `features/history/HistoryPage.tsx`, `features/history/HistoryChartPage.tsx`, `features/dividends/DividendsPage.tsx`, `features/watchlist/WatchlistGlassPage.tsx`, `features/gold/GoldPage.tsx` | use `GlassPageHeader` |
| Create | `frontend/src/styles/glass-overview.css`; Modify `frontend/src/index.css` | Overview classes; import after `glass.css` |
| Modify | `frontend/src/components/SummaryCards.tsx` | classes instead of inline styles |
| Modify | `frontend/src/features/holdings/HoldingsByCurrency.tsx` (glass branch), `HoldingsTable.tsx` | classes |
| Modify | `frontend/src/features/dashboard/DashboardPage.tsx` (glass branch), `components/Charts.tsx` | classes; Overview title on the scale |
| Create | `frontend/src/styles/glassScale.browser.test.ts`, `src/test/browser/glassScale.fixture.{html,tsx}` | hierarchy, bare header, fit, in three themes |
| Modify | `.claude/skills/ui2-design/SKILL.md` | a glass section with the tested rules |

## PR sequence

| PR | Branch | Slice | No regression | Adds value | Test that fails without it |
|---|---|---|---|---|---|
| 1 | `docs/PD-066-glass-type-and-overview` | PRD + DD + plan + mockup | docs only | owner-reviewed design | n/a (docs) |
| 2 | `feat/PD-066-glass-header` | tokens; `GlassPageHeader` on seven pages; bare headers | same titles, links, picker; Gold keeps its toolbar | no empty glass bars; one title per header variant (27 px bare, 18 px toolbar) | header test: bare without actions, toolbar with, each variant's title asserted per seeded theme; pages render one `h1` with no inline size |
| 3 | `feat/PD-066-summary-classes` | summary cards on the scale, in classes, **including the "Portfolio Overview" heading and the `1 EUR = ₹…` chip** they render | same figures, flip, click, keyboard; #517 no-overlap test kept | summary hierarchy; sheen reaches every card | `SummaryCards` renders no inline `font-size`; hierarchy browser test |
| 4 | `feat/PD-066-holdings-classes` | currency groups (glass branch) + holdings table | `ui2Panel` branch byte-identical; same columns and actions | group strip and table on the scale | no inline `font-size` in the glass branch; ui2Panel branch still uses `u2-*` |
| 5 | `feat/PD-066-dashboard-classes` | Overview chrome (pills, updated note, tabs, filter) + charts, including both chart tooltips and the legend | same tabs, filters, chart data, tooltips | whole Overview on the scale | Overview chrome has no inline `font-size`; browser scan of every reachable Overview state |
| 6 | `docs/PD-066-glass-skill` | glass section in the `ui2-design` skill | docs only | future glass pages follow tested rules | n/a (docs) |

Each PR builds on merged work only. **Merge order: #517 → 2 → 3 → 4 → 5 → 6**, each branched from `main` after the previous one merges:

| PR | Needs merged | Why |
|---|---|---|
| 2 | #518 (docs) | — |
| 3 | 2, #517 | the `--g-*` tokens; #517's `metricRow` is what it converts; it **creates** `styles/glass-overview.css` |
| 4 | 3 | appends to `glass-overview.css` and reuses its `.g-label` |
| 5 | 3, 4 | appends to `glass-overview.css`; its whole-Overview scan passes only once summary cards and holdings carry no inline sizes |
| 6 | 5 | the skill records rules the code has proven |

## Task 1 — Docs PR (this PR)

**Files:** `docs/prds/PRD-022-glass-type-and-overview.md`, `docs/designs/DD-022-glass-type-and-overview.md`, `docs/plans/PD-066-glass-type-and-overview.md`, `docs/visuals/PD-066-glass-type-and-overview.html`

* [ ] **Step 1: Check the mockup in a browser.** WHY: the visual is a spec; it must render in all three themes before review.
  Run: open `docs/visuals/PD-066-glass-type-and-overview.html`; switch Light / Dark / Cyber and Before / After.
  Expected: every combination renders; After shows the scale specimen, a bare header and the five summary cards with the hierarchy of DD-022 §2; at 860 px and below both example headers carry the 36 px theme icon on the right; no horizontal overflow at 1280 / 768 / 390.
* [ ] **Step 2: Commit and open the PR.**

  ```bash
  git add docs/prds/PRD-022-glass-type-and-overview.md docs/designs/DD-022-glass-type-and-overview.md docs/plans/PD-066-glass-type-and-overview.md docs/visuals/PD-066-glass-type-and-overview.html
  git commit -m "📝 Plan the glass type scale and Overview rebuild"
  ```

## Task 2 — Scale tokens and the shared header (PR 2)

**Files:** `frontend/src/styles/glass.css`, `frontend/src/components/shell/GlassPageHeader.tsx`, `frontend/src/components/shell/GlassPageHeader.test.tsx`, the seven pages in the file map, `frontend/src/styles/glassScale.browser.test.ts`, `frontend/src/test/browser/glassScale.fixture.html`, `frontend/src/test/browser/glassScale.fixture.tsx`

* [ ] **Step 1: Add the tokens.** WHY: every later slice sizes text from these; they live on the glass root so UI_2.0 never sees them.
  Current (`styles/glass.css`, top of the first `:root[data-ui="v2"] {` block):

  ```css
  :root[data-ui="v2"] {
  ```

  Replacement:

  ```css
  :root[data-ui="v2"] {
    /* Type scale (PD-066): hero > title > figure > strong > body > small > label. */
    --g-text-hero: clamp(30px, 4vw, 44px);
    --g-text-title: 1.6875rem;
    --g-text-figure: 1.375rem;
    --g-text-strong: 0.9375rem;
    --g-text-body: 0.8125rem;
    --g-text-small: 0.75rem;
    --g-text-label: 0.6875rem;
    /* Spacing scale (PD-066). */
    --g-space-panel: 18px;
    --g-space-section: 16px;
    --g-space-row: 8px;
    --g-space-tight: 4px;
  ```

  And `.hero-value` takes `font-size: var(--g-text-hero);` in place of its literal `clamp(30px, 4vw, 44px)`.

* [ ] **Step 2: Header rules.** WHY: the title size moves from seven inline objects to one rule, and a header without actions loses its glass bar.
  Current (`styles/glass.css`):

  ```css
  :root[data-ui="v2"] .shell .page-title {
    font-size: 1.125rem;
    font-weight: 700;
    letter-spacing: -0.02em;
    margin: 0 8px 0 0;
    white-space: nowrap;
  }
  ```

  Replacement:

  ```css
  :root[data-ui="v2"] .shell .page-title {
    font-size: 1.125rem;
    font-weight: 700;
    letter-spacing: -0.02em;
    margin: 0 8px 0 0;
    white-space: nowrap;
  }
  /* GlassPageHeader (PD-066). */
  :root[data-ui="v2"] .shell .page-heading { display: flex; align-items: center; gap: 14px; min-width: 0; }
  :root[data-ui="v2"] .shell .page-heading-text { min-width: 0; }
  :root[data-ui="v2"] .shell .page-badge { margin-left: var(--g-space-row); font-size: var(--g-text-label); vertical-align: middle; }
  :root[data-ui="v2"] .shell .page-description { margin: var(--g-space-tight) 0 0; font-size: var(--g-text-body); color: var(--text-muted); }
  :root[data-ui="v2"] .shell .page-actions { display: flex; align-items: center; gap: var(--g-space-row); }
  /* A header with no action: the title sits on the page, no glass bar. */
  :root[data-ui="v2"] .shell .page-nav.page-nav-bare {
    position: static;
    height: auto;
    padding: 10px 2px 0;
    background: none;
    border: 0;
    box-shadow: none;
    -webkit-backdrop-filter: none;
    backdrop-filter: none;
  }
  :root[data-ui="v2"] .shell .page-nav-bare .page-title {
    font-size: var(--g-text-title);
    font-weight: 800;
    letter-spacing: -0.03em;
    white-space: normal;
  }
  ```

* [ ] **Step 3: The component.** WHY: seven pages repeat the same block with drifting sizes; one component owns it.

  ```tsx
  import type { ReactNode } from 'react'
  import { Link } from 'react-router-dom'
  import ThemePicker from '../ThemePicker'
  import { ArrowLeftIcon } from '../Icon'
  import { useTheme } from '../../lib/useTheme'
  import { useAuthOptional } from '../../features/auth/AuthContext'

  // GlassPageHeader is the glass interface's page header (PD-066): a back link,
  // the page title with an optional badge and description, the page's actions,
  // and the theme picker (shown only at 860px and below, #515). Without actions
  // it is bare: the title sits on the page instead of in an empty glass bar.
  export function GlassPageHeader({ title, backTo = '/', backLabel = 'Back to dashboard', badge, description, actions }: {
    title: ReactNode
    backTo?: string
    backLabel?: string
    badge?: ReactNode
    description?: ReactNode
    actions?: ReactNode
  }) {
    // Same calls the pages make today; useTheme instances agree through the pd:theme event.
    const auth = useAuthOptional()
    const { theme, set: setTheme } = useTheme({ premium: auth?.user ? auth.user.premium : undefined })
    return (
      <header className={`nav-glass page-nav${actions ? '' : ' page-nav-bare'}`}>
        <div className="page-heading">
          <Link to={backTo} className="btn-icon" aria-label={backLabel} title={backLabel}>
            <ArrowLeftIcon size={14} />
          </Link>
          <div className="page-heading-text">
            <h1 className="page-title">{title}{badge && <span className="pill page-badge">{badge}</span>}</h1>
            {description && <p className="page-description">{description}</p>}
          </div>
        </div>
        {actions && <div className="page-actions">{actions}</div>}
        <ThemePicker variant="inline" theme={theme} premium={auth?.user?.premium} onSelect={setTheme} />
      </header>
    )
  }
  ```

* [ ] **Step 4: Use it on the seven pages.** WHY: removes the copies.
  Current (`features/watchlist/WatchlistGlassPage.tsx`; the other six are the same block with their own title, back target and extras):

  ```tsx
  <header className="nav-glass page-nav">
    <div style={{ display: 'flex', alignItems: 'center', gap: 14 }}>
      <Link to="/" className="btn-icon" aria-label="Back to dashboard" title="Back to dashboard">
        <ArrowLeftIcon size={14} />
      </Link>
      <h1 style={{ fontSize: 17, fontWeight: 700, margin: 0 }}>Watchlist</h1>
    </div>
    <ThemePicker variant="inline" theme={theme} premium={auth?.user?.premium} onSelect={setTheme} />
  </header>
  ```

  Replacement:

  ```tsx
  <GlassPageHeader title="Watchlist"
    description="Symbols you follow, with live prices, ranges and P/E. Held ones show your position too." />
  ```

  and the `<p>` holding that sentence under the header is deleted. Per page:

  | Page | Props |
  |---|---|
  | `ProfilePage` | `title="Account settings"` |
  | `TransactionsPage` | `title="All transactions" backTo={actAsUserId ? \`/admin/users/${actAsUserId}\` : '/'} badge={actAsLabel}` |
  | `HistoryPage` | `title="Historical data"` |
  | `HistoryChartPage` | `title={\`${label} — Invested vs Current\`} backTo="/history" backLabel="Back to historical data"` |
  | `DividendsPage` | `title="Dividends" backTo={actAsUserId ? \`/admin/users/${actAsUserId}\` : '/'} badge={actAsLabel}` |
  | `WatchlistGlassPage` | as above |
  | `GoldPage` | `title="Gold" actions={<button onClick={() => setModal({ open: true, txn: null })} className="btn-primary"><PlusIcon size={14} /> Add purchase</button>}` |

  Remove each page's now-unused `useTheme`, `ThemePicker`, `ArrowLeftIcon`, `Link` imports (lint flags them).

* [ ] **Step 5: jsdom test.** WHY: fails before (no component), and pins bare vs toolbar.

  ```tsx
  import { render, screen } from '@testing-library/react'
  import { MemoryRouter } from 'react-router-dom'
  import { describe, expect, it } from 'vitest'
  import { GlassPageHeader } from './GlassPageHeader'

  const renderHeader = (node: React.ReactNode) => render(<MemoryRouter>{node}</MemoryRouter>)

  describe('GlassPageHeader', () => {
    it('is bare when the page has no actions', () => {
      renderHeader(<GlassPageHeader title="Watchlist" description="Symbols you follow." />)
      const header = screen.getByRole('banner')
      expect(header).toHaveClass('page-nav-bare')
      expect(screen.getByRole('heading', { level: 1, name: 'Watchlist' })).not.toHaveAttribute('style')
      expect(screen.getByText('Symbols you follow.')).toBeInTheDocument()
    })

    it('keeps the toolbar when the page has actions', () => {
      renderHeader(<GlassPageHeader title="Gold" actions={<button>Add purchase</button>} />)
      expect(screen.getByRole('banner')).not.toHaveClass('page-nav-bare')
      expect(screen.getByRole('button', { name: 'Add purchase' })).toBeInTheDocument()
    })

    it('links back where the page says, with the act-as badge', () => {
      renderHeader(<GlassPageHeader title="Dividends" backTo="/admin/users/42" badge="Asha" />)
      expect(screen.getByRole('link', { name: 'Back to dashboard' })).toHaveAttribute('href', '/admin/users/42')
      expect(screen.getByText('Asha')).toHaveClass('page-badge')
    })
  })
  ```

  (`useAuthOptional` returns `null` outside a provider, so no wrapper is needed.)

* [ ] **Step 6: Browser test, real CSS.** WHY: "bare" is a CSS outcome; only a browser can see the bar is gone.
  `glassScale.fixture.tsx` renders inside `<div class="shell">`, with `data-ui="v2"` on `<html>`: a bare `GlassPageHeader` (`?view=bare`) or one with an action (`?view=toolbar`).

  The theme must be **seeded, not set on `<html>`**: the header's own `useTheme` reads `localStorage` on mount and writes that value back to `<html data-theme>`, so a theme set only on the root is overwritten by the stored default (dark) and a light or cyber case would silently test dark. The test stores the choice before any page script runs, and asserts the root theme it got. Cyber is premium-only, but `useTheme` downgrades it only when `premium === false`; the fixture renders without an auth provider (`useAuthOptional()` → `null`, `premium` undefined), so a stored cyber choice stays, and the root-theme assertion proves it did. The fixture never sets `data-theme` itself.

  ```ts
  const THEMES = ['light', 'dark', 'cyberpunk'] as const

  async function openView(view: string, theme: (typeof THEMES)[number], width = 1280) {
    const page = await browser!.newPage({ viewport: { width, height: 900 } })
    // Before any page script: the stored choice useTheme reads on mount.
    await page.addInitScript(chosen => {
      localStorage.setItem('pd_theme', chosen)
      localStorage.setItem('pd_theme_chosen', '1')
    }, theme)
    await page.goto(`${baseUrl}/src/test/browser/glassScale.fixture.html?view=${view}`)
    await page.locator('header.page-nav, #root > *').first().waitFor()
    // The theme actually applied, not the one asked for.
    expect(await page.evaluate(() => document.documentElement.dataset.theme)).toBe(theme)
    return page
  }

  const headerLook = (page: Page) => page.locator('header.page-nav').evaluate(element => {
    const header = getComputedStyle(element)
    const title = getComputedStyle(element.querySelector('h1')!)
    return {
      background: header.backgroundColor, image: header.backgroundImage, border: header.borderTopWidth,
      titleSize: parseFloat(title.fontSize), titleWeight: title.fontWeight,
    }
  })

  it.each(THEMES)('%s: a title-only header is bare, with the 27px page title', async theme => {
    const page = await openView('bare', theme)
    const look = await headerLook(page)
    await page.close()
    expect(look.background).toBe('rgba(0, 0, 0, 0)')
    expect(look.image).toBe('none')
    expect(look.border).toBe('0px')
    expect(look.titleSize).toBe(27)
    expect(look.titleWeight).toBe('800')
  })

  it.each(THEMES)('%s: a header with actions keeps its toolbar and the 18px toolbar title', async theme => {
    const page = await openView('toolbar', theme)
    const look = await headerLook(page)
    await page.close()
    expect(look.background).not.toBe('rgba(0, 0, 0, 0)')
    expect(look.border).toBe('1px')
    expect(look.titleSize).toBe(18)
    expect(look.titleWeight).toBe('700')
  })
  ```

  Every later browser test in this plan opens pages through the same `openView`, so each theme case runs in that theme.

  Run: `cd frontend && npx vitest run src/components/shell/GlassPageHeader.test.tsx src/styles/glassScale.browser.test.ts`
  Expected: all pass; with Step 2 reverted, the bare-header assertions fail.

* [ ] **Step 7: Verify in the app.** Run the full suite (`npx vitest run`, expect every test to pass), `npx tsc --noEmit`, `npm run lint:changed -- origin/main`. Screenshot Watchlist, History, Gold at 1280 / 768 / 390 in three themes.
  Expected: Watchlist / History start with a 27 px title on the page, no bar; Gold keeps its toolbar with Add purchase; at 390 px every header shows the 36 px theme icon.

* [ ] **Step 8: Commit and PR.**

  ```bash
  git add frontend/src/styles/glass.css frontend/src/components/shell/GlassPageHeader.tsx frontend/src/components/shell/GlassPageHeader.test.tsx frontend/src/features/auth/ProfilePage.tsx frontend/src/features/transactions/TransactionsPage.tsx frontend/src/features/history/HistoryPage.tsx frontend/src/features/history/HistoryChartPage.tsx frontend/src/features/dividends/DividendsPage.tsx frontend/src/features/watchlist/WatchlistGlassPage.tsx frontend/src/features/gold/GoldPage.tsx frontend/src/styles/glassScale.browser.test.ts frontend/src/test/browser/glassScale.fixture.html frontend/src/test/browser/glassScale.fixture.tsx
  git commit -m "💄 Add glass type scale and shared page header"
  ```

## Task 3 — Summary cards in classes (PR 3)

**Files:** `frontend/src/styles/glass-overview.css` (create), `frontend/src/index.css`, `frontend/src/components/SummaryCards.tsx`, `frontend/src/components/SummaryCards.test.tsx`, `frontend/src/styles/glassScale.browser.test.ts`, `frontend/src/test/browser/glassScale.fixture.tsx`

* [ ] **Step 1: Import the Overview stylesheet.** WHY: Overview rules load after the glass surfaces they build on.
  Current (`index.css`): `@import './styles/glass.css';`
  Replacement:

  ```css
  @import './styles/glass.css';
  @import './styles/glass-overview.css';
  ```

* [ ] **Step 2: Summary classes.** WHY: one place for every size, colour and gap the cards used inline.

  ```css
  /* Glass Overview (PD-066): classes on the --g-* scale. Glass only. */
  :root[data-ui="v2"] .g-label {
    font-size: var(--g-text-label); font-weight: 600; letter-spacing: 0.06em;
    text-transform: uppercase; color: var(--text-secondary); margin-bottom: var(--g-space-row);
  }
  :root[data-ui="v2"] .g-figure { font-size: var(--g-text-figure); font-weight: 700; font-variant-numeric: tabular-nums; line-height: 1.2; }
  :root[data-ui="v2"] .g-figure.is-accent { color: var(--blue); }
  :root[data-ui="v2"] .g-sub { font-size: var(--g-text-small); color: var(--text-muted); margin-top: var(--g-space-tight); font-variant-numeric: tabular-nums; }
  :root[data-ui="v2"] .g-note { font-size: var(--g-text-label); color: var(--text-muted); margin-top: var(--g-space-row); }
  :root[data-ui="v2"] .g-empty { font-size: var(--g-text-strong); font-weight: 600; color: var(--text-muted); margin-top: var(--g-space-tight); }

  :root[data-ui="v2"] .sum-card { padding: var(--g-space-panel); flex: 1 1 174px; min-width: 180px; overflow: hidden; }
  :root[data-ui="v2"] .sum-card[role="button"] { cursor: pointer; }
  :root[data-ui="v2"] .sum-flip { flex: 1 1 174px; min-width: 180px; min-height: 174px; display: flex; flex-direction: column; }
  :root[data-ui="v2"] .sum-flip > div { flex: 1; display: flex; flex-direction: column; }

  /* A tinted label-and-amount row (#517: wraps rather than overlapping). */
  :root[data-ui="v2"] .metric-row {
    display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between;
    column-gap: var(--g-space-row); row-gap: 2px;
    padding: 5px 10px; margin-top: 6px; border-radius: var(--radius-sm);
    background: var(--row-bg, transparent); font-variant-numeric: tabular-nums; min-width: 0;
  }
  :root[data-ui="v2"] .metric-row.is-pos { --row-bg: rgba(34, 197, 94, 0.10); }
  :root[data-ui="v2"] .metric-row.is-neg { --row-bg: rgba(239, 68, 68, 0.10); }
  :root[data-ui="v2"] .metric-row-label { display: inline-flex; align-items: center; gap: 6px; flex-shrink: 0; }
  :root[data-ui="v2"] .metric-row-symbol { font-size: var(--g-text-body); font-weight: 700; color: var(--text-secondary); }
  :root[data-ui="v2"] .metric-row-name { font-size: var(--g-text-body); font-weight: 600; letter-spacing: 0.04em; color: var(--text-muted); }
  :root[data-ui="v2"] .metric-row-tag { font-size: 10px; font-weight: 600; letter-spacing: 0.04em; text-transform: uppercase; color: var(--text-muted); flex-shrink: 0; }
  :root[data-ui="v2"] .metric-row-value {
    display: flex; flex-direction: column; align-items: flex-end; line-height: 1.25; margin-left: auto;
    font-size: var(--g-text-strong); font-weight: 700; white-space: nowrap;
  }
  :root[data-ui="v2"] .metric-row-value small { font-size: var(--g-text-label); font-weight: 600; opacity: 0.85; }
  :root[data-ui="v2"] .metric-row-gold { display: inline-flex; align-items: center; color: #f5b800; }

  /* The "Portfolio Overview" heading row SummaryCards renders above the cards. */
  :root[data-ui="v2"] .overview-heading { display: flex; align-items: center; gap: 12px; margin-bottom: 12px; }
  :root[data-ui="v2"] .overview-section-label { margin: 0; font-size: var(--g-text-body); font-weight: 500; color: var(--text-secondary); }
  :root[data-ui="v2"] .overview-rate {
    font-size: var(--g-text-label); color: var(--text-muted); background: var(--bg-card);
    padding: 2px 8px; border-radius: 4px; border: 1px solid var(--border);
  }
  ```

  (`.metric-row-tag` keeps the P&L row's 10 px label: it is the one size below `--g-text-label` and the plan keeps it rather than change the card's look; DD-022 §6.4.)

* [ ] **Step 3: Use the classes.** WHY: every inline object in `SummaryCards.tsx` maps 1:1 to a class (DD-022 §4).
  Current (`metricRow`, from #517):

  ```tsx
  const metricRow = (background?: string): React.CSSProperties => ({ … })
  ```

  Replacement: delete it; rows become

  ```tsx
  const tone = (value: number) => (value >= 0 ? 'is-pos' : 'is-neg')
  // ChangeLine (priced)
  <div className={`metric-row ${tone(row.value)}`}>
    <span className="metric-row-label">
      <span className="metric-row-symbol">{row.symbol}</span>
      <span className="metric-row-name">{row.name}</span>
    </span>
    <span className={`metric-row-value ${cls}`}>
      <span>{arrow} {fmt(row.value, row.symbol)}</span>
      <small>{pct}</small>
    </span>
  </div>
  // ChangeLine (no close)
  <div className="metric-row">
    <span className="metric-row-label">…same…</span>
    <span className="metric-row-value" title="A holding has no previous close yet" style={{ color: 'var(--text-muted)' }}>—<span className="sr-only">: a holding has no previous close yet</span></span>
  </div>
  // BreakdownLine
  <div className={`metric-row${cls ? ` is-${cls}` : ''}`} style={cls ? undefined : { '--row-bg': row.bg ?? 'var(--bg-card)' } as React.CSSProperties}>
    <span className="metric-row-label">
      <span className="metric-row-symbol">{row.symbol}</span>
      {row.icon ? <span className="metric-row-gold">{row.icon}</span> : <span className="metric-row-name">{row.name}</span>}
    </span>
    <span className={`metric-row-value ${cls}`}>{sign}{val}</span>
  </div>
  // PnLRow
  <div className={`metric-row ${tone(inr)}`}>
    <span className="metric-row-tag">{label}</span>
    <span className={`metric-row-value ${cls}`}>
      <span>{sign}{fmt(inr)}</span>
      <small>{sign}{fmtEur(eur)}</small>
    </span>
  </div>
  ```

  (`is-pos`/`is-neg` on `.metric-row` set the tint; `pos`/`neg` on the value keep the text colour from the theme, as today. The no-close dash keeps one inline `color` because the muted dash is not a sign colour; it carries no font size.)

  Cards:

  ```tsx
  // Card
  <div className={`${cardClass(highlight)} sum-card`} {...clickableCard(onClick)}>
    <div className="g-label">{label}</div>
    <div className={`g-figure${accent ? ' is-accent' : ''} ${cls}`}>{sign}{fmt(inr)}</div>
    <div className={`g-sub ${cls}`}>{sign}{fmtEur(eur)}</div>
  </div>
  // ChangeCard
  <div className="card sum-card">
    <div className="g-label">Change vs Prev Close</div>
    {rows.length === 0 ? <div className="g-empty">—</div> : rows.map(row => <ChangeLine key={row.name} row={row} />)}
    {date && rows.length > 0 && <div className="g-note">vs {formatDate(date)} close</div>}
  </div>
  // PnLCard, the three breakdown cards, DividendIncomeCard: className "card sum-card" (+ "card-highlight" where they have it),
  //   the label div → className="g-label"; onClick cards keep their onClick (breakdowns) or clickableCard (PnLCard).
  // FlipCard
  <div className={`${cls} sum-flip`} {...clickableCard(handleClick)}><div>{children}</div></div>
  ```

  `accent` today is 28 px; it becomes `--g-text-figure` (22 px) in blue, so no summary figure competes with the hero (DD-022 §2 hierarchy). Delete `cardStyle` and `cardLabelStyle`.

  The heading row above the cards is also rendered by `SummaryCards`, always (the heading) or whenever a rate is known (the chip), so it moves in this slice, or Step 4's test could not pass.
  Current:

  ```tsx
  <div style={{display: 'flex', alignItems: 'center', gap: 12, marginBottom: 12}}>
      <h2 style={{fontSize: 13, color: 'var(--text-secondary)', fontWeight: 500}}>
          Portfolio Overview
      </h2>
      {eur_rate > 0 && (
          <span style={{
              fontSize: 11,
              color: 'var(--text-muted)',
              background: 'var(--bg-card)',
              padding: '2px 8px',
              borderRadius: 4,
              border: '1px solid var(--border)'
          }}>
  1 EUR = ₹{(1 / eur_rate).toLocaleString('en-IN', {maximumFractionDigits: 2})}
  ```

  Replacement:

  ```tsx
  <div className="overview-heading">
      <h2 className="overview-section-label">Portfolio Overview</h2>
      {eur_rate > 0 && (
          <span className="overview-rate">
  1 EUR = ₹{(1 / eur_rate).toLocaleString('en-IN', {maximumFractionDigits: 2})}
  ```

  (the loading spinner after it and the closing tags are unchanged.)

* [ ] **Step 4: jsdom test.** WHY: fails today (20 inline sizes); guards against new inline sizes.
  Add to `SummaryCards.test.tsx`:

  ```tsx
  it('takes every text size from the glass scale, not inline styles', () => {
    // base has eur_rate, so the rate chip renders; two currencies give the change card a row each.
    const summary: Summary = {
      ...base,
      previous_close_date: '2026-06-16',
      per_currency: [
        { currency: 'INR', current: 35000, previous_close: 30000, change_value: 5000, change_pct: 16.67 },
        { currency: 'EUR', current: 600, previous_close: 620, change_value: -20, change_pct: -3.23 },
      ],
    }
    const { container } = render(<SummaryCards summary={summary} loading={false} />)
    expect(screen.getByText(/1 EUR = ₹/)).toHaveClass('overview-rate')
    expect(screen.getByRole('heading', { name: 'Portfolio Overview' })).toHaveClass('overview-section-label')
    expect(screen.getByText('Profit & Loss')).toHaveClass('g-label')
    expect(container.querySelectorAll('[style*="font-size"]')).toHaveLength(0)
  })
  ```

  (`base` = the file's existing top-level fixture, with `eur_rate: 0.011`.)

* [ ] **Step 5: Hierarchy browser test.** WHY: the point of the slice is the visual order; check the real computed sizes.
  Extend `glassScale.fixture.tsx` with `?view=overview`: `PortfolioHero` + `SummaryCards` at 988 px (the Overview's content width at 1280). Test per theme, opened with Task 2's `openView` (seeded theme, asserted):

  ```ts
  const page = await openView('overview', theme)
  const sizes = await page.evaluate(() => {
    const size = (selector: string) => parseFloat(getComputedStyle(document.querySelector(selector)!).fontSize)
    return { hero: size('.hero-value'), figure: size('.g-figure'), amount: size('.metric-row-value'), label: size('.g-label') }
  })
  expect(sizes.hero).toBeGreaterThan(sizes.figure)
  expect(sizes.figure).toBeGreaterThan(sizes.amount)
  expect(sizes.amount).toBeGreaterThan(sizes.label)
  ```

  Keep #517's `glassFit.browser.test.ts` (no-overlap) unchanged: it must still pass.
  Run: `cd frontend && npx vitest run src/components/SummaryCards.test.tsx src/styles/glassScale.browser.test.ts src/styles/glassFit.browser.test.ts`
  Expected: all pass.

* [ ] **Step 6: Verify and commit.** Full suite, `tsc`, `lint:changed`; Overview screenshots at 1280 / 768 / 390 × three themes; flip each flip card; Enter on the P&L card opens its breakdown.

  ```bash
  git add frontend/src/styles/glass-overview.css frontend/src/index.css frontend/src/components/SummaryCards.tsx frontend/src/components/SummaryCards.test.tsx frontend/src/styles/glassScale.browser.test.ts frontend/src/test/browser/glassScale.fixture.tsx
  git commit -m "💄 Move glass summary cards onto the type scale"
  ```

## Task 4 — Currency groups and holdings table (PR 4)

**Files:** `frontend/src/styles/glass-overview.css`, `frontend/src/features/holdings/HoldingsByCurrency.tsx`, `frontend/src/features/holdings/HoldingsTable.tsx`, their `.test.tsx` files

* [ ] **Step 1: Classes.** WHY: the group strip (cost / value / unrealised / realised / today / XIRR) and the table set their own 11 / 12 / 14 / 18 px inline.

  ```css
  :root[data-ui="v2"] .group-section { margin-bottom: 24px; }
  :root[data-ui="v2"] .group-heading { display: flex; align-items: baseline; gap: 10px; margin-bottom: var(--g-space-row); }
  :root[data-ui="v2"] .group-title { font-size: var(--g-text-strong); font-weight: 700; color: var(--text-primary); }
  :root[data-ui="v2"] .group-count { font-size: var(--g-text-small); color: var(--text-muted); }
  :root[data-ui="v2"] .group-stat { flex: 1 1 140px; min-width: 120px; }
  :root[data-ui="v2"] .group-stat .g-label { margin-bottom: 0; color: var(--text-muted); }
  :root[data-ui="v2"] .group-stat-value { font-size: 1.125rem; font-weight: 600; margin-top: 2px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  :root[data-ui="v2"] .group-stat-sub { font-size: var(--g-text-label); color: var(--text-muted); margin-top: 2px; white-space: nowrap; }
  :root[data-ui="v2"] .group-toolbar { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 10px; margin-bottom: var(--g-space-section); }
  :root[data-ui="v2"] .group-toggle { margin-left: auto; }
  :root[data-ui="v2"] .seg-count { margin-left: 6px; font-size: var(--g-text-label); font-weight: 500; color: var(--text-muted); opacity: 0.8; }
  :root[data-ui="v2"] .holdings-table th { font-size: var(--g-text-label); font-weight: 600; letter-spacing: 0.05em; text-transform: uppercase; color: var(--text-muted); }
  :root[data-ui="v2"] .holdings-table td { font-size: var(--g-text-body); }
  :root[data-ui="v2"] .holdings-table .holding-name { font-weight: 500; }
  :root[data-ui="v2"] .holdings-table .holding-sub { font-size: var(--g-text-label); color: var(--text-muted); }
  ```

  `group-stat-value` keeps today's 18 px (between strong and figure) so the strip reads as a sub-summary; it is the only literal size (DD-022 §6.5).

* [ ] **Step 2: Glass branch of `HoldingsByCurrency`.** WHY: only `ui2Panel === false` changes. Map (current line → class): 135 `style={{ marginBottom: 24 }}` → `className="group-section"`; 149 header → `group-heading`; 150 → `group-title`; 153 → `group-count`; 286 → `group-toolbar`; 292 `style={{ marginLeft: 'auto' }}` → add `group-toggle`; 327–334 stat → `group-stat`, `g-label`, `group-stat-value` (+ `mono`, tone), `group-stat-sub mono`. Line 161's strip container: `.group-stats` (`display: flex; flex-wrap: wrap; gap: var(--g-space-section)` plus the existing card class). Lines 211 and 258 are on the ui2Panel path: unchanged.

  Line 110 is the count inside `segBtn`, which **both** branches call (lines 254–256 for `ui2Panel`, 288–290 for glass). Only the glass call changes; UI_2.0 keeps today's inline style byte for byte:

  Current:

  ```tsx
  <span style={{ marginLeft: 6, fontSize: 11, fontWeight: 500,
    color: view === key && ui2Panel ? 'inherit' : 'var(--text-muted)', opacity: 0.8 }}>
    {count}
  </span>
  ```

  Replacement:

  ```tsx
  {ui2Panel
    // UI_2.0 (PRD-022 rule 5): unchanged.
    ? <span style={{ marginLeft: 6, fontSize: 11, fontWeight: 500,
        color: view === key ? 'inherit' : 'var(--text-muted)', opacity: 0.8 }}>
        {count}
      </span>
    : <span className="seg-count">{count}</span>}
  ```

  (`view === key && ui2Panel` reduces to `view === key` inside the `ui2Panel` arm, and to `false` in the glass arm, which `.seg-count`'s muted colour matches.)
* [ ] **Step 3: `HoldingsTable`.** WHY: same, for the table. Its `<table>` gets `className="holdings-table"`; every inline `fontSize` on `th`/`td`/name/sub-lines is removed in favour of the rules above; widths, alignment and colours that are data-driven (P&L sign) stay.
* [ ] **Step 4: Tests.** Add to `HoldingsByCurrency.test.tsx`:

  ```tsx
  it('styles the glass branch from the scale and leaves the UI_2.0 branch alone', () => {
    const glass = render(<HoldingsByCurrency {...props} />)
    expect(glass.container.querySelectorAll('[style*="font-size"]')).toHaveLength(0)
    glass.unmount()
    const ui2 = render(<HoldingsByCurrency {...props} ui2Panel />)
    expect(ui2.container.querySelector('[class*="u2-"]')).not.toBeNull()
    // The shared segBtn count keeps its UI_2.0 inline style.
    const count = within(ui2.getByRole('button', { name: /^Holdings/ })).getByText(String(props.holdings.length))
    expect(count).toHaveStyle({ fontSize: '11px', marginLeft: '6px' })
    expect(count).not.toHaveClass('seg-count')
  })
  ```

  (`props` = the file's existing fixture props.) Run: `npx vitest run src/features/holdings`. Expected: pass; fails before Step 2.
* [ ] **Step 5: Verify and commit.** Full suite, `tsc`, lint; screenshots of the Overview table in both layouts (By holding / By sector) × three themes; UI_2.0 Overview screenshot unchanged.

  ```bash
  git add frontend/src/styles/glass-overview.css frontend/src/features/holdings/HoldingsByCurrency.tsx frontend/src/features/holdings/HoldingsTable.tsx frontend/src/features/holdings/HoldingsByCurrency.test.tsx
  git commit -m "💄 Move glass holdings groups onto the scale"
  ```

## Task 5 — Dashboard chrome and charts (PR 5)

**Files:** `frontend/src/styles/glass-overview.css`, `frontend/src/features/dashboard/DashboardPage.tsx`, `frontend/src/components/Charts.tsx`, `frontend/src/features/dashboard/DashboardPage.test.tsx`, `frontend/src/styles/glassScale.browser.test.ts`, `frontend/src/test/browser/glassScale.fixture.tsx`

* [ ] **Step 1: Classes.** WHY two kinds: `DashboardPage`'s header (role badge, region pill, "Updated" note, user menu) and its footer render in **both** interfaces, so their rules are *not* scoped to `data-ui="v2"`; each size reads its `--g-*` token with today's pixel value as the fallback. Under UI_2.0 the tokens do not exist, so UI_2.0 computes exactly today's sizes (PRD-022 rule 5). The filter box and `Charts` render only in glass, so their rules are scoped.

  ```css
  /* Shared with UI_2.0 (DashboardPage header and footer): unscoped, and each
     size falls back to today's value where the glass tokens are absent. */
  .dash-pill {
    background: var(--pill-bg); color: var(--pill-color); padding: 3px 8px;
    border-radius: var(--radius-sm); font-size: var(--g-text-label, 11px); font-weight: 600;
  }
  .dash-region {
    background: var(--bg-card); color: var(--text-secondary); padding: 3px 8px; border-radius: var(--radius-sm);
    font-size: var(--g-text-label, 11px); border: 1px solid var(--border);
    display: inline-flex; align-items: center; gap: 4px; white-space: nowrap;
  }
  .dash-brand-name { font-size: 16px; font-weight: 700; letter-spacing: -0.02em; white-space: nowrap; }
  .dash-updated { font-size: var(--g-text-label, 11px); color: var(--text-muted); white-space: nowrap; }
  .dash-menu-item {
    display: flex; align-items: center; gap: 8px; padding: 8px 12px;
    color: var(--text-primary); text-decoration: none; font-size: var(--g-text-body, 13px);
  }
  button.dash-menu-item { width: 100%; text-align: left; background: transparent; }
  .dash-footer { font-size: var(--g-text-small, 12px); }

  /* Glass only. */
  :root[data-ui="v2"] .dash-filter {
    background: var(--bg-card); border: 1px solid var(--border); border-radius: var(--radius-sm);
    padding: 6px 12px; color: var(--text-primary); outline: none; width: 220px; font-size: var(--g-text-body);
  }
  :root[data-ui="v2"] .chart-panel-title { font-size: var(--g-text-strong); font-weight: 600; }
  :root[data-ui="v2"] .chart-legend-name { flex: 1; font-size: var(--g-text-small); color: var(--text-secondary); }
  :root[data-ui="v2"] .chart-legend-pct { font-size: var(--g-text-small); color: var(--text-muted); }
  :root[data-ui="v2"] .chart-legend-item { font-size: var(--g-text-small); display: flex; align-items: center; gap: 6px; }
  :root[data-ui="v2"] .chart-legend-value { font-size: var(--g-text-small); color: var(--text-secondary); }
  :root[data-ui="v2"] .chart-tooltip {
    background: var(--bg-card); border: 1px solid var(--border); border-radius: 8px;
    padding: 10px 14px; font-size: var(--g-text-small);
  }
  /* Recharts' <Legend> wrapper: its size moves out of wrapperStyle. */
  :root[data-ui="v2"] .chart-pnl .recharts-legend-wrapper { font-size: var(--g-text-small); }
  ```

  `.dash-brand-name` keeps a literal 16 px: it is the `shell-dup` brand both shells hide, and it has no step on the scale.

* [ ] **Step 2: `DashboardPage`.** WHY: every inline size in the file maps to one class above; colours that come from data stay as custom properties.

  | Line (main at 434e3a6) | Current | Replacement |
  |---|---|---|
  | 264–267 role badge | `style={{ background: map.bg, color: map.color, padding…, fontSize: 11, fontWeight: 600 }}` | `className="dash-pill" style={{ '--pill-bg': map.bg, '--pill-color': map.color } as React.CSSProperties}` |
  | 277 brand name | `style={{ fontSize: 16, fontWeight: 700, letterSpacing: '-0.02em', whiteSpace: 'nowrap' }}` | `className="dash-brand-name"` |
  | 282–287 region pill | `style={{ background…, fontSize: 11, border…, display…, whiteSpace: 'nowrap' }}` | `className="dash-region"` |
  | 318 updated note | `className="dash-nav-hide-sm" style={{ fontSize: 11, color…, whiteSpace… }}` | `className="dash-nav-hide-sm dash-updated"` |
  | 344–348 Account settings link | `style={{ display…, padding: '8px 12px', color…, textDecoration: 'none', fontSize: 13 }}` | `className="dash-menu-item"` |
  | 350–355 Log out button | `style={{ display…, width: '100%', textAlign: 'left', padding…, background: 'transparent', color…, fontSize: 13 }}` | `className="dash-menu-item"` |
  | 446–450 filter input (glass only) | `style={{ background…, padding: '6px 12px', …, width: 220, fontSize: 13 }}` | `className="dash-filter"` |
  | 533–539 footer | `style={{ padding: '16px 24px', textAlign: 'center', fontSize: 12, color…, borderTop… }}` | keep the style object without `fontSize`; add `className="dash-footer"` |

  The Overview toolbar title keeps 18 px (`.page-title` in a toolbar header, DD-022 §2).

* [ ] **Step 3: `Charts`.** WHY: the two custom tooltips and the legend set 12 px inline, and the tooltips render only on interaction, so a page scan without hovering never sees them.

  | Line | Current | Replacement |
  |---|---|---|
  | 23 `CustomTooltip` | `<div style={{ background…, borderRadius: 8, padding: '10px 14px', fontSize: 12 }}` | `<div className="chart-tooltip"` |
  | 33 `PnLTooltip` | same | `<div className="chart-tooltip"` |
  | 89 panel heading | `<h3 style={{ fontSize: 14, fontWeight: 600 }}>Charts</h3>` | `<h3 className="chart-panel-title">Charts</h3>` |
  | 117 / 118 legend rows | `style={{ flex: 1, fontSize: 12, color… }}` / `style={{ fontSize: 12, color… }}` | `className="chart-legend-name"` / `className="chart-legend-pct"` |
  | 133 P&L `<Legend>` | `wrapperStyle={{ fontSize: 12, color: 'var(--text-secondary)' }}` | `wrapperStyle={{ color: 'var(--text-secondary)' }}`; its chart card gains `chart-pnl` |
  | 158 / 162 sector rows | `style={{ fontSize: 12, display: 'flex', … }}` / `style={{ fontSize: 12, color… }}` | `className="chart-legend-item"` / `className="chart-legend-value"` |

  `tick={{ fontSize: 11 }}` on the axes stays: Recharts writes it as an SVG `font-size` attribute, not a `style`, so it is not an inline style and the scan below does not match it.

* [ ] **Step 4: Tests.** WHY three: `DashboardPage.test.tsx` mocks `SummaryCards`, `HoldingsByCurrency` and `Charts` to empty `<div>`s, so it can check only the page's own chrome; the real components and their interactive states are checked unmocked in the browser; and the shared chrome must be proven unchanged under UI_2.0.

  (a) Chrome, in `DashboardPage.test.tsx` with its existing mocks (the mocked children render no styles, so anything found is the page's own). Fails today on the badge, region pill, updated note and filter.

  ```tsx
  it('renders the glass Overview chrome without inline font sizes', () => {
    dashboard.uiMode = 'glass'
    const { container } = render(<MemoryRouter><DashboardPage /></MemoryRouter>)
    expect(screen.getByRole('button', { name: 'Holdings' })).toBeInTheDocument()
    expect(container.querySelectorAll('[style*="font-size"]')).toHaveLength(0)
  })
  ```

  (b) Every reachable Overview state, real components. `glassScale.fixture.tsx` gains `?view=overview-all`: the **unmocked** `PortfolioHero`, `SummaryCards`, and a Holdings / Charts switch that mounts **either** `HoldingsByCurrency` (glass, INR + EUR holdings, with its By holding / By sector toggle) **or** `Charts`, as `DashboardPage` does (`tab === 'table'` / `tab === 'charts'`), at 988 px. In `glassScale.browser.test.ts`:

  ```ts
  // Inline font sizes anywhere in the rendered page, as short HTML snippets.
  const inlineSizes = (page: Page) => page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>('#root [style*="font-size"]')].map(element => element.outerHTML.slice(0, 100)))

  it.each(THEMES)('%s: no Overview state has inline font sizes', async theme => {
    const page = await openView('overview-all', theme)
    await page.getByText('Profit & Loss').waitFor()

    // Holdings, by holding (the default): populated table.
    await page.getByRole('table').first().waitFor()
    expect(await inlineSizes(page)).toEqual([])

    // Holdings, by sector.
    await page.getByRole('button', { name: 'By sector' }).click()
    expect(await inlineSizes(page)).toEqual([])

    // Charts (unmounts the holdings, mounts the charts).
    await page.getByRole('button', { name: 'Charts' }).click()
    await page.locator('.recharts-pie-sector').first().waitFor()
    expect(await inlineSizes(page)).toEqual([])

    // Pie tooltip, rendered only on hover.
    await page.locator('.recharts-pie-sector').first().hover()
    const pieTip = page.locator('.recharts-tooltip-wrapper .chart-tooltip').first()
    await pieTip.waitFor()
    expect(await inlineSizes(page)).toEqual([])

    // P&L bar tooltip.
    await page.locator('.chart-pnl .recharts-bar-rectangle').first().hover()
    await page.locator('.chart-pnl .recharts-tooltip-wrapper .chart-tooltip').waitFor()
    expect(await inlineSizes(page)).toEqual([])
    await page.close()
  })
  ```

  (c) Shared chrome unchanged under UI_2.0: `?view=chrome-ui2` renders the eight shared class names on plain elements under `data-ui="ui2"` with `ui2.css` loaded; the test asserts the computed `font-size` of each equals today's (`dash-pill` 11, `dash-region` 11, `dash-brand-name` 16, `dash-updated` 11, `dash-menu-item` 13, `dash-footer` 12 px).

  Run: `cd frontend && npx vitest run src/features/dashboard/DashboardPage.test.tsx src/styles/glassScale.browser.test.ts`.
  Expected: (a) fails before Step 2; (b) fails before Steps 2–3 (the tooltips, legend and sector rows); (c) fails before Step 1 (the classes have no rules yet) and pins today's UI_2.0 values after; all pass after.

* [ ] **Step 5: Verify and commit.** Full suite, `tsc`, lint; screenshots × three themes × three widths, both tabs, both layouts, both tooltips open; a UI_2.0 Overview screenshot identical to before.

  ```bash
  git add frontend/src/styles/glass-overview.css frontend/src/features/dashboard/DashboardPage.tsx frontend/src/components/Charts.tsx frontend/src/features/dashboard/DashboardPage.test.tsx frontend/src/styles/glassScale.browser.test.ts frontend/src/test/browser/glassScale.fixture.tsx
  git commit -m "💄 Move glass Overview chrome onto the scale"
  ```

## Task 6 — Glass section in the design skill (PR 6)

**Files:** `.claude/skills/ui2-design/SKILL.md`

* [ ] **Step 1: Write the section.** WHY: the rules are now tested; future glass pages should follow them, not rediscover them. Content: the `--g-*` tokens and when to use each; `GlassPageHeader` (bare vs actions); `glass-overview.css` as the template (classes, no inline sizes, data-driven colours via custom properties such as `--row-bg`); the #517 wrap rule for label/amount rows; the review checklist (three themes × 1280 / 768 / 390, no inline `font-size`, hierarchy order).
* [ ] **Step 2: Commit.**

  ```bash
  git add .claude/skills/ui2-design/SKILL.md
  git commit -m "📝 Add glass rules to the design skill"
  ```

## Task 7 — End-to-end verification

* [ ] Throwaway stack (`run-app` skill), a glass user with INR + EUR holdings, gold, dividends, a watchlist.
* [ ] Overview, light / dark / cyber, at 1280 / 768 / 390: hero > card figures > rows > labels; no overlap, clipping or sideways scroll; flip cards and clickable cards work by mouse and keyboard; By holding / By sector; Holdings / Charts tabs.
* [ ] Watchlist, History, History chart, Dividends, Transactions, Account settings: bare header with a 27 px title; Gold: toolbar with Add purchase; at 390 px the theme icon is in every header and switches theme.
* [ ] Admin act-as (glass): Transactions and Dividends show the act-as badge; the back link goes to the user's admin page.
* [ ] A UI_2.0 user: Overview, Watchlist and History look exactly as before (compare screenshots).

## Done

* PRD-022, DD-022, PD-066 and the mockup reviewed and merged.
* Seven header copies replaced by `GlassPageHeader`; title-only headers bare.
* The glass Overview has no inline font sizes; its text follows one scale in three themes.
* The design skill has a glass section.

**Next:** move the other glass pages onto the template, one PD each, in the owner's order (DD-022 §6.3): History, Transactions, Dividends, Watchlist.
