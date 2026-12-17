# Act-as company logos stay stale after navigation

* Status: Resolved
* Last verified: 2026-12-17
* Environment: frontend logo provider, UI_2.0 and glass
* Related: [PR #477](https://github.com/suthirram/portfolio-dashboard/pull/477)

## Problem and trigger

An admin views a symbol they do not hold. After its logo changes elsewhere,
returning to that portfolio or showing the browser tab leaves the old logo
or letter tile visible.

## Reproduction and diagnostic aids

Load an act-as symbol, change its logo in another session, then navigate or
hide and show the original tab. Expect the new logo (or letters after removal).
Previously, only the admin's held map was requested again; the extra symbol
request was absent. There is no server error associated with this failure.

## Cause and evidence

Navigation and visibility handlers called `revalidateHeld`. The registration
set prevented already-requested extra symbols from being fetched again.
The provider's full `refresh` callback was not used for these events.

## Solution

Use the full refresh callback on navigation and visible-tab events. Capture
previously requested symbols before revalidating holdings; newly queued symbols
remain handled by the existing batch flush, avoiding duplicate initial requests.
This changes frontend cache refresh only; no data migration is needed.

## Verification

```bash
cd frontend
npx vitest run src/lib/logos/LogoMapContext.test.tsx
npx tsc --noEmit
npm run lint:changed -- origin/feat/PD-064-company-logos
```

All eight provider tests passed, including added, replaced, and removed logos
on both navigation and tab visibility with an unchanged held map. Initial
batching and fetch-failure fallback tests also passed. TypeScript and changed
file lint passed.

## Follow-up

None required for this finding.
