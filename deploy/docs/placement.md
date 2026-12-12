# Production placement

Every production workload runs on ssd2 (k3s-infra#213). The data volume moved
on 2026-11-30; web and both Redis instances followed later.

| Workload | Node | Data claim |
|---|---|---|
| `spanbarn` (writer) | ssd2 | `spanbarn-fast-ssd2` |
| `spanbarn-ingest` (reader) | ssd2 | `spanbarn-fast-ssd2` |
| `spanbarn-settings-snapshot` (CronJob) | ssd2 | `spanbarn-fast-ssd2` |
| `spanbarn-web` | ssd2 | none |
| `spanbarn-redis` (cache) | ssd2 | none |
| `spanbarn-redis-queue` (write queue) | ssd2 | none |

Two patches in `deploy/k8s/production` set the node selector and the toleration
for the ssd2 taint:

- `patch-ssd2.yaml`: the three workloads that mount the data volume, which also
  get the claim name.
- `patch-ssd2-no-volume.yaml`: web and both Redis instances. Removing it from
  the kustomization moves only these three off ssd2.

Neither Redis uses a volume claim. `spanbarn-redis-queue` writes an append-only
file to an emptyDir (`appendfsync everysec`), so a container restart reloads the
queue. A new `spanbarn-redis-queue` pod starts empty, and whatever the old one
still held is lost. The reader's spool also sits on an emptyDir and has the same
limit: it survives a container restart and not a pod replacement.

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
