# PD-062 — Dependency manifest

* **Feature**: Year in Review recap page
* **Plan**: [PD-062](../plans/PD-062-year-recap.md)
* **Design**: [DD-018](../designs/DD-018-year-recap.md)

Libraries, npm packages, Go modules, container images, and external
services that PD-062 introduces or widens — plus the rationale and
vulnerability check for each change.

## 1. Go backend

**No new Go modules.** The feature reuses everything already in
`backend/go.mod`:

| Package | Used by | Existing? |
|---|---|---|
| `go.mongodb.org/mongo-driver` | new `RecapService` queries | yes |
| `go.mongodb.org/mongo-driver/mongo/integration/mtest` | `recap_test.go` | yes |
| `golang.org/x/sync/errgroup` | five parallel goroutines in `RecapService.Build` | yes (used by snapshot service) |
| `go.uber.org/zap` | logging in `RecapService` | yes |
| `go.opentelemetry.io/otel/trace` | tracing span in `RecapService.Build` | yes |

`services.RecomputePosition` (from `internal/services/ledger.go`) is
called directly — same package, no new import.

**Vulnerability check:** `govulncheck ./...` clean as of HEAD.

## 2. Frontend (npm)

### Recharts 2 → 3 upgrade (`recharts ^2.10.3` → `^3.11.3`)

This upgrade arrived on the docs branch (`docs/PD-062-year-recap`,
PR #453) rather than a PD-062 implementation slice. It was not part of
the Year in Review feature itself, but it was bundled into that PR.

**Reason for the upgrade**: Recharts 3 renames `TooltipProps` →
`TooltipContentProps` and changes `<Tooltip content={<Comp />}>` to
`<Tooltip content={Comp}>` (component reference instead of element).
Both call sites in `frontend/src/components/Charts.tsx` were updated
accordingly. Without the upgrade, existing charts type-check with a
deprecation warning; with it, the API is correct and no future breakage
accrues.

**New transitive runtime dependencies introduced by Recharts 3**
(from `frontend/package-lock.json` delta, entries not present in Recharts 2):

| Package | Purpose |
|---|---|
| `victory-vendor` | math helpers (bezier, quadratic) for chart curve rendering |
| `d3-array@^3` | statistical aggregation utilities used internally by Recharts 3 |

No breaking changes to existing chart output were observed; the pie
chart and P&L bar chart render identically in both versions.

**Vulnerability check:**

```bash
cd frontend && npm audit --production
```

Expected: 0 high/critical advisories against `recharts@3.x` and its
new transitive dependencies.

**Audited by**: project owner on upgrade date; re-run before PR3 merges.

## 3. No other changes

PD-062 uses CSS `@keyframes` for animations (no animation library),
existing `services/xirr.go` for XIRR, and existing Recharts components
(already a dependency before this feature) for the compounding bar chart
on Card 9. No new CDN, container image, or external service is added.
