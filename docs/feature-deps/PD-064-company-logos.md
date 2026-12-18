# PD-064: Company logo dependencies

* **Status**: Draft
* **Owner**: project owner
* **Requirements**: [PRD-020](../prds/PRD-020-company-logos.md)
* **Design**: [DD-020](../designs/DD-020-company-logos.md)
* **Decision record**: [ADR-0005](../adrs/ADR-0005-media-in-mongo.md)
* **Plan**: [PD-064](../plans/PD-064-company-logos.md)

## 1. Libraries and images

| Kind | Dependency | Why |
|---|---|---|
| Go module | `golang.org/x/image` v0.46.0 (pinned: later releases also upgrade `x/text` and `x/tools`) | WebP decoding (`x/image/webp`; the standard library has none) and quality resampling (`x/image/draw.CatmullRom`) for the upload pipeline (DD-020 §4). Maintained by the Go project. Imported only by `internal/services/logo_image.go`. |

Nothing else is added. PNG and JPEG decoding, PNG encoding, SHA-256 and multipart
parsing come from the Go standard library; the multipart request and binary
response use the existing oapi-codegen strict server. The frontend uses `fetch`
`FormData` and existing React / Testing Library. No npm package, container image
or browser script is added.

## 2. External service scope

None. Logos are uploaded by users and the super admin and stored in the existing
MongoDB (`companies`, `media` collections; ADR-0005). No logo provider, CDN or
object storage is called; auto-fetch is deferred (PRD-020 §8) and would need its
own entry here when it lands.

## 3. Infrastructure

No new service, bucket, secret or environment variable. Two new Mongo
collections with indexes created by `serve` at boot (`db.EnsureIndexes`); no
migration job step.
