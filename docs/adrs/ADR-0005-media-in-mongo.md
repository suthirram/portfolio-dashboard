# ADR-0005: Store media bytes in MongoDB, not object storage

* **Status**: Draft
* **Date**: 2026-12-17
* **Deciders**: project owner
* **Related**: [PRD-020](../prds/PRD-020-company-logos.md),
  [DD-020](../designs/DD-020-company-logos.md),
  [PD-064](../plans/PD-064-company-logos.md)

## 1. Context

Company logos (PRD-020) are the first binary media the app stores. They are
small: every upload is re-encoded to a PNG that fits 128×128, about 10–20 KB,
and a realistic catalogue is a few thousand companies (~40 MB). They are
shared by all users, but a user's **Pending** suggestion must be visible only
to its submitter and the super admin, so every image read needs an authz
check. Other small media (e.g. avatars) may follow, so the store should be
generic rather than logo-specific.

The backend runs on Cloud Run in `europe-west1`; Mongo is the primary store
and Postgres is optional at boot (gold is disabled without it).

## 2. Decision

Store media bytes in a generic Mongo **`media`** collection, one document per
image (`_id` ObjectId, unique `hash` = sha256 of the bytes, `contentType`,
`bytes`, dimensions, `uploadedBy`, `createdAt`, `lastUsedAt`). The bytes
are immutable: a change creates a new document and moves the reference.
Features reference media by id and never embed bytes. Storing an image is
one upsert on `hash` that always stamps `lastUsedAt`, even when the bytes
already exist, so a transaction reusing an image and one deleting it as
unreferenced write the same document and conflict (one retries) instead of
both committing and leaving a reference to deleted bytes.

Serve images through the backend at `GET /api/media/{id}` with
`Cache-Control: private, max-age=31536000, immutable`. The endpoint enforces
authz (Pending media → submitter and super admin only, else `404`).

Access goes through a small `MediaStore` interface (put / get / delete), so
a different backend can replace Mongo without touching feature code.

Unreferenced media is deleted in the same operation that drops the last
reference; there is no stored reference counter.

## 3. Alternatives considered

**GCS bucket, served through the backend.** Same browser behaviour as the
decision, but adds a bucket, IAM wiring, a dev emulator and a second system
that can drift from the referencing documents (orphans). Its real advantage,
browsers or a CDN loading images directly, is lost once every read must pass
an authz check. Cost is negligible either way (< $1/month at our scale).

**GCS bucket, public or two buckets (private pending, public approved).**
Direct, CDN-friendly loads, but a public bucket exposes Pending images by URL
(obscurity only), and two buckets add a copy-on-approve step and more infra.

**Azure Blob Storage.** Comparable price; cross-cloud transfer from Cloud Run,
and a connection string / SAS token to store and rotate as a secret. No gain
over GCS for a GCP-hosted app.

**Postgres (`bytea`).** Postgres is optional at boot; logos must not
disappear when it is down.

**Embed bytes in the company document.** Couples media to one feature,
prevents dedup across companies (several ETFs share a fund-house logo), and
bloats every company read.

## 4. Consequences

* No new infrastructure, secrets or dev containers; media is covered by the
  existing Mongo backups.
* A company and its media reference change in one Mongo operation, so no
  cross-system orphans.
* Every image request reaches the backend once per browser (cached forever
  afterwards); acceptable for small images.
* The upload pipeline must keep documents small (2 MB raw cap, resize,
  re-encode), well under Mongo's 16 MB document limit; no GridFS.
* On the Atlas free tier (512 MB) the catalogue uses a small share; watch it
  if media use grows.

## 5. Revisit when

* Media grows beyond small images (video, large files, many MB per item), or
* Images should load directly from a CDN (public assets with no per-viewer
  authz).

Then add a GCS implementation of `MediaStore` and migrate the bytes; feature
code and the `/api/media/{id}` contract stay unchanged.
