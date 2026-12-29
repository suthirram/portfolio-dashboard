# Artifact Registry cleanup: delete old dev images

Every `gcloud run deploy --source` pushes a new image to the
`cloud-run-source-deploy` repository and nothing ever deletes the old ones.
Storage above the 0.5 GB free tier costs about $0.10/GB/month, so the bill
grows with every deploy.

Status on 2026-12-28:

| Package | Images | Size (approx.) | In use by |
|---|---|---|---|
| `portfolio-dashboard-api` (prod) | 106 | 1.9 GB | service `portfolio-dashboard-api`, jobs `pd-snapshot`, `portfolio-dashboard-migrate`, `pd-migrate-txns` |
| `portfolio-dashboard-api-dev` | 55 | 1.0 GB | service `portfolio-dashboard-api-dev` |

Repository total: 2.5 GB (packages share some layers). No cleanup policy.

This runbook deletes the **dev** images only. Prod images are not touched.

## Check storage usage

Run these any time, before and after a cleanup. All of them are read-only.

### Command line

1. Repository size (MB) for every repository in the project:

   ```bash
   gcloud artifacts repositories list \
     --project=portfolio-dashboard-suthir \
     --format="table(name.basename(),format,sizeBytes.size(units_out=M))"
   ```

   Expected: one row, `cloud-run-source-deploy`, with its size in MB
   (about 2,430 on 2026-12-28). Above 500 MB is billed.

2. Number of images per package:

   ```bash
   REPO=europe-west1-docker.pkg.dev/portfolio-dashboard-suthir/cloud-run-source-deploy
   gcloud artifacts docker images list "$REPO" --format="value(package.basename())" \
     | sort | uniq -c
   ```

   Expected: a count per package (`portfolio-dashboard-api`,
   `portfolio-dashboard-api-dev`).

3. Approximate size per package (MB). Packages share layers, so these add up
   to more than the repository size in step 1:

   ```bash
   gcloud artifacts docker images list "$REPO" \
     --format="value(package.basename(),metadata.imageSizeBytes)" \
     | awk '{size[$1]+=$2} END {for (pkg in size) printf "%-32s %6.0f MB\n", pkg, size[pkg]/1048576}'
   ```

4. Oldest and newest image per package:

   ```bash
   for pkg in portfolio-dashboard-api portfolio-dashboard-api-dev; do
     echo "$pkg: $(gcloud artifacts docker images list "$REPO/$pkg" \
       --sort-by=CREATE_TIME --format="value(createTime)" | sed -n '1p;$p' | tr '\n' ' ')"
   done
   ```

5. Which images are in use (keep these):

   ```bash
   gcloud run services list --format="value(metadata.name,spec.template.spec.containers[0].image)"
   gcloud run jobs list --region=europe-west1 \
     --format="value(metadata.name,spec.template.spec.template.spec.containers[0].image)"
   ```

6. Source-upload bucket used by `--source` deploys (free up to 5 GB):

   ```bash
   gcloud storage du -s --readable-sizes \
     gs://run-sources-portfolio-dashboard-suthir-europe-west1
   ```

   Expected: about 82 MB on 2026-12-28.

7. Cleanup policy currently set (empty output = none):

   ```bash
   gcloud artifacts repositories describe cloud-run-source-deploy \
     --location=europe-west1 --format="value(cleanupPolicies)"
   ```

### Cloud Console

* **Repository size:** <https://console.cloud.google.com/artifacts> → project
  `portfolio-dashboard-suthir`. The **Size** column shows each repository's
  total. Click `cloud-run-source-deploy` to see each package; click a package
  to see each image with its size and created date.
* **Bucket size:** Cloud Storage → **Buckets** → click
  `run-sources-portfolio-dashboard-suthir-europe-west1` → **Observability**
  (or **Monitoring**) tab → *Total bytes*.
* **What it costs:** Billing → **Reports** → set *Group by* to **Service** to
  see Artifact Registry next to Cloud Run, Cloud Build and Cloud Storage. Then
  filter to Artifact Registry and group by **SKU**: the storage SKU is the line
  this runbook reduces. Billing data lags by about a day.

## Before you start

Keep the dev image the dev service currently runs. Deleting it can stop
`portfolio-dashboard-api-dev` from starting new instances until the next dev
deploy. Find its digest:

```bash
gcloud run services describe portfolio-dashboard-api-dev \
  --region=europe-west1 \
  --format="value(spec.template.spec.containers[0].image)"
```

The digest is the part after `@sha256:` (on 2026-12-28 it started with
`646ae45be515`, tagged `latest`). The commands and UI steps below keep that one.

If you don't need the dev environment until the next `dev`-labelled PR, you
can delete every dev image instead: the next dev deploy pushes a fresh one.

## Option A: command line

Run from any shell logged in with `gcloud auth login` on project
`portfolio-dashboard-suthir`.

1. Set the variables:

   ```bash
   REPO=europe-west1-docker.pkg.dev/portfolio-dashboard-suthir/cloud-run-source-deploy
   PKG=$REPO/portfolio-dashboard-api-dev
   KEEP=$(gcloud run services describe portfolio-dashboard-api-dev \
     --region=europe-west1 \
     --format="value(spec.template.spec.containers[0].image)" | sed 's/.*@//')
   echo "Keeping $KEEP"
   ```

2. Preview what will be deleted (deletes nothing):

   ```bash
   gcloud artifacts docker images list "$PKG" \
     --format="value(version,createTime)" | grep -v "$KEEP"
   ```

   Expected: about 54 lines, each a `sha256:` digest and a date.

3. Delete them:

   ```bash
   gcloud artifacts docker images list "$PKG" --format="value(version)" \
     | grep -v "$KEEP" \
     | while read -r digest; do
         gcloud artifacts docker images delete "$PKG@$digest" \
           --delete-tags --quiet
       done
   ```

   Each delete takes a few seconds; 54 images take a few minutes.

4. Check the result:

   ```bash
   gcloud artifacts docker images list "$PKG" --include-tags
   gcloud artifacts repositories describe cloud-run-source-deploy \
     --location=europe-west1 --format="value(sizeBytes)"
   ```

   Expected: one image left (the one tagged `latest`). The repository size
   drops by roughly 1 GB (shared layers are kept while prod still uses them).

To delete **all** dev images instead, skip the `grep -v "$KEEP"` line in
step 3.

## Option B: Cloud Console

1. Open <https://console.cloud.google.com/artifacts> and select project
   `portfolio-dashboard-suthir`.
2. Click the repository **cloud-run-source-deploy** (location `europe-west1`).
3. Click the image **portfolio-dashboard-api-dev**. You see one row per image
   (digest), with tags and created date.
4. Sort by **Created** (newest first). The top row, tagged `latest`, is the one
   the dev service runs: leave it unticked.
5. Tick the checkbox in the header to select all rows on the page, then untick
   the `latest` row. The list is paged (default 20–50 rows per page): raise
   **Rows per page** at the bottom to the maximum first, or repeat per page.
6. Click **Delete** at the top, and confirm.
7. Go back to the repository list. The **Size** column for
   `cloud-run-source-deploy` should drop by roughly 1 GB after a few minutes.

To delete the whole dev package in one go (all images, including `latest`):
on the repository page tick **portfolio-dashboard-api-dev** and click
**Delete**. The next dev deploy recreates it.

## Cleanup policy (applied 2026-12-28)

**Status:** enforced (not dry run) on `cloud-run-source-deploy` since
2026-12-28. Check it with step 7 of *Check storage usage*. Re-apply with the
commands below only if it was removed or you want to change it.

Deleting by hand only resets the size. A cleanup policy keeps it small
automatically. This one keeps the 5 newest images per package and deletes
anything older than 14 days (`Keep` wins over `Delete`). Google runs it in the
background about once a day:

```json
[
  {"name": "keep-recent", "action": {"type": "Keep"},
   "mostRecentVersions": {"keepCount": 5}},
  {"name": "delete-old", "action": {"type": "Delete"},
   "condition": {"olderThan": "14d"}}
]
```

```bash
# Save the JSON above as policy.json, then:
gcloud artifacts repositories set-cleanup-policies cloud-run-source-deploy \
  --location=europe-west1 --policy=policy.json --dry-run     # logs only
gcloud artifacts repositories set-cleanup-policies cloud-run-source-deploy \
  --location=europe-west1 --policy=policy.json --no-dry-run  # enforce
```

UI: repository page → **Edit repository** → **Cleanup policies** → add the
same two rules → choose **Dry run** first, then **Delete artifacts**.

Before enforcing it, deal with the job `pd-migrate-txns`: it still pins a prod
image from 2026-11-16, which this policy would delete. The job is obsolete
(bare `migrate` replaced it), so delete the job, or repoint it with
`deploy/cloudrun/repoint-job.sh portfolio-dashboard-api pd-migrate-txns europe-west1`.

Also: rolling back with Cloud Run only works to revisions whose image still
exists, so the policy limits rollback to the last 5 deploys.

## Source bucket lifecycle rule (applied 2026-12-29)

`gcloud run deploy --source` uploads the source as a zip to
`gs://run-sources-portfolio-dashboard-suthir-europe-west1` before Cloud Build
turns it into the image. The zip is only needed during that build. A lifecycle
rule deletes every object older than 7 days.

**Status:** enforced since 2026-12-29. Google applies lifecycle rules in the
background, usually within a day.

Check it:

```bash
gcloud storage buckets describe \
  gs://run-sources-portfolio-dashboard-suthir-europe-west1 \
  --format="yaml(lifecycle_config)"
```

Expected: one rule, `action: type: Delete`, `condition: age: 7`.

Re-apply (only if it was removed):

```bash
echo '{"rule": [{"action": {"type": "Delete"}, "condition": {"age": 7}}]}' > lifecycle.json
gcloud storage buckets update \
  gs://run-sources-portfolio-dashboard-suthir-europe-west1 \
  --lifecycle-file=lifecycle.json
```

UI: Cloud Storage → **Buckets** → click the bucket → **Lifecycle** tab →
**Add a rule** → action *Delete object*, condition *Age* = 7 days → **Create**.
