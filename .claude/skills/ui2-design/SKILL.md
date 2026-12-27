---
name: ui2-design
description: Visual hierarchy and layout rules for Portfolio Dashboard pages in the UI_2.0 (ui2) interface, with the project's tokens, primitives and spacing. Use when building, restyling or reviewing any frontend page, panel, table, form or dialog, or when a layout looks off (padding, alignment, what draws the eye first). Pair with the run-app skill to check the result in a browser.
---

# UI_2.0 design and visual hierarchy

The hierarchy principles below follow the MIT-licensed `visual-hierarchy` skill
in `sethdford/claude-skills`, restated for this project. The numbers and class
names are the ones UI_2.0 actually uses; a page that disagrees with them is
the bug, not the skill.

## 1. Decide what the page is for

Before touching CSS, write one line: what does the user do here, and what do
they look at first? Everything else is ranked below that.

| Level | What it is | In UI_2.0 |
|---|---|---|
| Primary | page title, the one main action, the key figure | `Ui2PageIntro` h1 (27px, 800), one `ui2-btn-primary` per view |
| Secondary | section headings, the main table or chart | `ui2-panel` h2 (15px, 700), table body |
| Tertiary | labels, units, currency notes | `ui2-note` / `small`, `--u2-muted`, 10-11px |
| Quaternary | fine print, timestamps, hints | muted, smallest size, never bold |

## 2. The tools, in order of strength

1. **Size**: at least 1.5x between neighbouring levels, or they read as equals.
2. **Weight**: bold for the thing to read, regular for the rest. Never bold a whole row.
3. **Colour and contrast**: spend it on meaning only. `--u2-green` / `--u2-red`
   (`u2-positive` / `u2-negative`) mean gain or loss, `--u2-accent` means "act
   here". Decorative colour dilutes both.
4. **Space**: more room around an element raises its rank; grouped elements
   read as one unit. Group with spacing before you reach for borders.
5. **Position**: top-left first (F-pattern). Title, then actions, then data.

One primary action per view. A second primary button means one of them is
secondary: use `ui2-btn`. Destructive actions are `ui2-btn-danger`, never primary.

## 3. Spacing and shape scale (use these, do not invent new values)

| Thing | Value |
|---|---|
| Panel inner block padding | **18px** (`ui2-panel` has none: every block pads itself) |
| Gap between panels / sections | 16px (`display: grid; gap: 16px`) |
| Gap between controls in a row | 8-10px |
| Panel radius / control radius / field radius | 13px / 8px / 7-8px |
| Table cell padding | `ui2-table` default (head 10x12, body 15x12) |
| Page intro margin | `ui2-intro` default (28px 0 22px) |

A panel's table runs **edge to edge**; the blocks above it (filters, tabs, add
rows) carry the 18px and a divider (`border-bottom: 1px solid var(--u2-border)`).
Messages and empty states inside a panel get `padding: 14px 18px`.

## 4. Tables and numbers

* Numbers right-aligned (`ui2-table` default), words left (`u2-left`), short
  codes centred (`u2-center`); put the class on the `th` and every `td`.
* Money, quantities and percentages use `font-variant-numeric: tabular-nums`
  and a fixed decimal policy (`formatMoney`, `formatQuantity`).
* Signed figures show the sign and colour (`+4.0%` green, `−2.5%` red); zero
  and "no data" stay neutral. A missing value is `—`, never `0` or blank.
* A currency is always labelled where two can appear (`USD (listing)`,
  `EUR (holding)`).
* Two related values stack on two rows (high over low) before a column gets
  wide. The table should fit the window without a horizontal scroll on a normal
  desktop; keep `overflow-x: auto` only as the narrow-screen fallback.
* Secondary text in a cell is `small` in `--u2-muted`, on its own line.

## 5. Forms and filters

* Label, input, helper, error, in that order; the error is the only coloured line.
* Fields use the filter look: `--u2-bg` background, `1px solid --u2-border`,
  8px radius, 12px `--u2-font`, 3px `--u2-accent` focus ring.
* A row of controls wraps (`flex-wrap`), the text input grows (`flex: 1 1 260px`),
  buttons keep their size, a counter or status sits last, right-aligned.
* A disabled control says why next to it (the "list is full" hint), not only by dimming.

## 6. Tokens and scoping

* Colours: `var(--u2-*)` only. The glass interface uses a different palette
  (`--bg-input`, `--text-secondary`, ...); mixing the two leaves a value
  undefined and the element silently unstyled.
* Every UI_2.0 rule is scoped `:root[data-ui="ui2"] .class`. A page built from
  hooks shared with the glass page keeps its logic in hooks and its markup in two
  thin views, so neither interface is left unstyled.
* Reuse primitives before adding CSS: `ui2-panel`, `ui2-btn(-primary|-danger)`,
  `ui2-table`, `ui2-note`, `ui2-intro`, `ui2-dialog*`, `ui2-form*`.
* Support light, dark and cyber themes: no hard-coded greys, check all three.

## 7. Review checklist (run before every UI PR)

1. Squint test: blur your eyes. Is the title, then the main data, still clear?
2. Exactly one primary action? Is the most important figure the biggest?
3. Is anything bold, coloured or boxed that does not need to be?
4. Padding: do inputs, tabs, messages or empty states touch a panel edge?
5. Do columns align (numbers right, words left) and do the numbers use tabular figures?
6. Is every missing value `—` and every currency labelled?
7. At 1280, 768 and 390 px: no horizontal page scroll, controls wrap, nothing is clipped.
8. Light, dark and cyber themes: contrast holds, no invisible text.
9. Keyboard: focus ring visible, tab order follows reading order, buttons are buttons.

Check it in a real browser, not from the CSS. The `run-app` skill has the
launch flow, and `frontend/src/test/browser/harness` runs Chromium against the
built app with mocked API routes for a quick screenshot. A mocked unit test
cannot see padding.
