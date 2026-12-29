# Datum Object Storage

Object storage for Datum Cloud.

## Development

Object Storage is a native Milo service built from [controller-template](https://github.com/milo-os/controller-template). It serves the `objectstorage.datumapis.com/v1alpha1` API group as CRDs, reconciled by a single controller manager.

| Tool | Version |
| --- | --- |
| Go | 1.27+ |
| [Task](https://taskfile.dev/installation) | v3+ |
| Docker and kind | recent (only for `task dev:*`) |

The Taskfile includes a remote Taskfile from `datum-cloud/test-infra`, so set `TASK_X_REMOTE_TASKFILES=1`.

```bash
task generate    # deepcopy and defaults code generation
task manifests   # CRDs, RBAC, and the CRD kustomization
task build       # build bin/object-storage
task test        # run Go tests
task lint        # run golangci-lint
task dev:setup   # kind cluster plus a dev deployment
```

### End-to-end tests

Chainsaw tests live in `test/e2e/<suite>/` and run against the test-infra kind cluster.

```bash
task dev:setup                          # create the cluster and deploy object-storage (once)
task dev:deploy                         # reapply manifests after config changes
task dev:redeploy                       # rebuild and restart after code changes
task test:e2e                           # run every suite
task test:e2e -- exampleresource        # run only test/e2e/exampleresource
task test-infra:cluster-down            # delete the cluster
```

The E2E workflow runs the same steps in CI and can be started manually with a chosen suite.

### Activity policies

`ActivityPolicy` resources live in `config/components/activity-policies` and are applied to the Milo control plane on the deploy side. Their unit tests live in `test/activity-policies` and run offline in the activitytool image (Docker required):

```bash
task test:activity-policies
```

The Activity Policy Tests workflow runs the same check when policies or tests change.

### Metrics and alerts

The manager serves controller-runtime metrics on its `metrics` port (8443). `config/components/prometheus-controller-manager` adds a VictoriaMetrics scrape and alert rules on the deploy side; it isn't part of the dev overlay. Every alert has a section in [docs/runbooks](docs/runbooks/README.md) and a promtool unit test in `test/alerts`:

```bash
task test:alerts
```

The Tests workflow runs the same check.

### Object storage classes

Operators connect a storage provider through an `ObjectStorageClass`. See [docs/object-storage-classes.md](docs/object-storage-classes.md) for adding one, reading its status, switching the default, and deleting one.

### Object stores

Each project that turns on Object Storage has one `ObjectStore`, its account at the storage provider. Only staff can read it. See [docs/object-stores.md](docs/object-stores.md) for reading its status and what deleting it does.

### Buckets

Customers create a `Bucket` for each S3 bucket they want. See [docs/buckets.md](docs/buckets.md) for the fields, what each status reason means, and what to check.

### Adding a resource

1. Add `api/objectstorage/v1alpha1/<kind>_types.go` with the type, its list type, kubebuilder markers including the resource scope, and an `init()` that registers both with `SchemeBuilder`.
2. Run `task generate && task manifests`.

The CRD is written to `config/base/crd/bases`, listed in the CRD kustomization, and registered with the manager's scheme automatically.

The template's example `Resource` kind lives in its own `example.miloapis.com` group under `api/example/v1alpha1`, with its controller, webhooks, and sample. It is kept as a reference for new resources and should be removed once real resources exist.
