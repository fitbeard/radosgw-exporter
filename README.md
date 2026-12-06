# radosgw-exporter

A Prometheus exporter for Ceph RADOS Gateway (RGW) that surfaces the metrics the
**native** Ceph exporter does not: per-bucket / per-user / per-account **storage
usage**, **quotas**, and **account (IAM) limits**.

It reads the RGW **Admin Ops API** via [`go-ceph`](https://github.com/ceph/go-ceph)
(pure Go — no `librados`/cgo).

Supported Ceph: **Tentacle (v20) and newer**, targeting **Umbrella (v21)**. Pinned
to `go-ceph@master` so merged-but-unreleased Admin Ops (e.g. account quotas,
which need Ceph ≥ v20.2.2) are available ahead of the tagged release.

## Why it exists

The native `ceph-exporter` is operation-centric (op counts/latency, off by
default and lossy at scale) and exposes **no** bucket size, stored capacity,
quota, or account metrics. This exporter fills that gap and is meant to run
*alongside* the native one, not replace it.

## Collectors

| Collector  | Source (Admin Ops)                         | Key metrics |
|------------|--------------------------------------------|-------------|
| `buckets`  | `GET /{admin}/bucket?stats`                | `radosgw_bucket_size_bytes`, `_objects`, `_shards`, `_quota_*` |
| `users`    | `GET /{admin}/user?stats` (per user)       | `radosgw_user_size_bytes`, `_objects`, `_max_buckets`, `_suspended`, `_quota_*`, `_bucket_quota_*` |
| `accounts` | `GET /{admin}/account` (IDs discovered from users) + bucket aggregation | `radosgw_account_size_bytes`, `_size_actual_bytes`, `_objects`, `_buckets`, `_quota_*`, `_bucket_quota_*`, `_max_{users,roles,groups,buckets,access_keys}` |

Exporter meta: `radosgw_exporter_build_info{version,commit,goversion}`,
`radosgw_up`, `radosgw_collector_success{collector}`,
`radosgw_collector_duration_seconds{collector}`,
`radosgw_collector_last_success_age_seconds{collector}` (data staleness), and
per-operation request telemetry `radosgw_rgw_request_duration_seconds{op}`,
`radosgw_rgw_request_errors_total{op,reason}`, `radosgw_rgw_slowdown_total{op}`,
`radosgw_rgw_request_last_success_timestamp_seconds{op}`. The registry is bare —
no Go runtime (`go_*`) or process (`process_*`) metrics.

## Scaling model

Collection is **decoupled from scraping**. A background loop refreshes all RGW
data every `--collect.interval` (default 60s) and stores the rendered metrics;
each Prometheus scrape replays the last snapshot **instantly** without touching
RGW. So RGW load is bounded by the collect interval, not by scrape frequency or
the number of Prometheus replicas — a cluster with thousands of buckets scraped
every few seconds still only costs one collection per interval.

If a collection cycle fails (timeout, RGW `SlowDown`/503, …), the previous
snapshot keeps being served and `radosgw_collector_last_success_age_seconds`
grows so staleness is visible; `radosgw_up` reflects the latest cycle. Admin
requests that return `SlowDown` are retried with exponential backoff
(`--rgw.max-attempts`, `--rgw.retry-backoff`).

## RGW permissions

Create a dedicated read-only admin user. The minimal caps for all Admin Ops
collectors:

```bash
radosgw-admin user create --uid radosgw-exporter --display-name "radosgw-exporter" \
  --caps "buckets=read;users=read;metadata=read;accounts=read"
radosgw-admin user info --uid radosgw-exporter | jq '.keys[0] | {access_key, secret_key}'
```

Caps are per collector — grant only what you enable:

| Collector  | Caps |
|------------|------|
| `buckets`  | `buckets=read` |
| `users`    | `metadata=read` (user listing goes via `/admin/metadata/user`) + `users=read` |
| `accounts` | `metadata=read` + `users=read` (ID discovery) + `accounts=read` |

> **accounts caveat:** the Ceph docs disagree on whether reading an account
> needs `accounts=read` or `accounts=write`, and some Tentacle builds return
> `403` on `/admin/account`. In practice `accounts=read` worked against a live
> Umbrella cluster; if the accounts collector 403s, grant `accounts=*`.

Not required by any current collector (reserved for roadmap features):
`ratelimit` (rate-limit metrics), `zone` (realm/zone metadata, multi-site),
`roles`/`user-policy`/`oidc-provider` (IAM/STS), `bilog`/`mdlog`/`datalog`
(multisite sync status), `usage` (request-rate metrics), `info` (cluster-id probe).

## Run

```bash
# build
make build

# minimal
RADOSGW_ENDPOINT=http://rgw:8080 \
RADOSGW_ACCESS_KEY=... RADOSGW_SECRET_KEY=... \
./radosgw-exporter

# or with flags
./radosgw-exporter --rgw.endpoint http://rgw:8080 \
  --rgw.access-key ... --rgw.secret-key ... \
  --collectors.enabled buckets,users,accounts \
  --buckets.min-size-bytes 10485760      # only emit per-bucket series >= 10 MiB
```

Metrics on `:9242/metrics`, liveness on `/healthz`, readiness on `/readyz`
(returns `200` once the initial collection cycle finishes). Run with `--version`
for build metadata. Every flag has an env equivalent — see `--help` or
`.env.example`.

## Cardinality

Per-bucket series are the main cardinality risk. Gate them with
`--buckets.min-size-bytes` and `--buckets.min-objects` (a bucket is emitted only
when it meets **both**). Per-user and per-account aggregates are always emitted.
Note the threshold reduces emitted **series**, not collection cost — collection
cost is bounded by `--collect.interval` instead (see Scaling model).

## Docker

Multi-arch container images (`linux/amd64`, `linux/arm64`) are published to GHCR:

```bash
docker run -d -p 9242:9242 \
  -e RADOSGW_ENDPOINT=https://rgw.example.com \
  -e RADOSGW_ACCESS_KEY=... \
  -e RADOSGW_SECRET_KEY=... \
  ghcr.io/fitbeard/radosgw-exporter:latest
```

To build locally:

```bash
make docker            # builds ghcr.io/fitbeard/radosgw-exporter:<version>
```

## Notes

- **Account storage** (`radosgw_account_size_bytes` etc.) is aggregated from
  buckets whose `owner` is the account ID. Buckets owned by an account's member
  users (not the account itself) are not included.
- **User `size_actual`** is intentionally not exported: the Admin Ops user-stats
  `size_rounded` is unreliable (returns 0 without `radosgw-admin user stats
  --sync-stats`). Use the per-bucket `size_actual_bytes` instead.
- **The `users` collector covers standalone (non-account) users only.** Account
  members don't own buckets (the account does) and their quota is enforced at the
  account level, so exporting them as users would double-count storage and expose
  unenforced default quotas. They are fully represented by the `accounts`
  collector. `radosgw_users_total` counts standalone users accordingly.

## Status / roadmap

Working base validated against a live Umbrella cluster: config, HTTP server, and
the three collectors above, including account-level storage aggregation. Planned:
multi-realm scraping, rate-limit metrics, member-user bucket attribution for
accounts, and fixture-based tests recorded from the Admin Ops responses.
