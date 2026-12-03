# Production placement

State after the move of the data volume to ssd2 (2026-11-30, k3s-infra#213).

| Workload | Node | Data claim |
|---|---|---|
| `spanbarn` (writer) | ssd2 | `spanbarn-fast-ssd2` |
| `spanbarn-ingest` (reader) | ssd2 | `spanbarn-fast-ssd2` |
| `spanbarn-settings-snapshot` (CronJob) | ssd2 | `spanbarn-fast-ssd2` |
| `spanbarn-web` | layer7-prod | none |
| `spanbarn-redis` (cache) | layer7-prod | none on ssd2 |
| `spanbarn-redis-queue` (write queue) | layer7-prod | none on ssd2 |

`deploy/k8s/production/patch-ssd2.yaml` gives the three ssd2 workloads their
node selector, toleration and claim name. The others have no toleration for the
ssd2 taint, so they are scheduled elsewhere.

## Where the ssd2 volume is defined

The `spanbarn-fast-ssd2` claim, its volume (40Gi, Retain) and the `ssd2-local`
storage class are defined in the k3s-infra repository only. This repository
refers to the claim by name and creates none of them, so a resize or a rebuild
of the volume is a k3s-infra change.

## The old volume

The layer7-prod claim `spanbarn-data` (volume `spanbarn-fast-storage`, defined
in `deploy/k8s/base/pv-spanbarn-data.yaml`) still exists and is not mounted by
production. Reverting `patch-ssd2.yaml` puts the pods back on it. It holds the
data as of the move, so anything written since is only on ssd2. Testing and
staging use a claim named `spanbarn-data` in their own namespaces.
