# Proposal

## Why

Renovate already updates this repo's Go modules, GitHub Actions and some tools, but it can't see several other pinned versions. The newest are the billing CRDs that the e2e cluster installs from raw URLs. Versions that nobody is told about go stale: the controller tests still run against Kubernetes 1.31, while Milo runs 1.37.

## What Changes

- Add a `renovate.json` that extends Datum's shared preset, as other Datum repos do.
- Track the billing CRDs in `hack/service-catalog/kustomization.yaml`, and group them with the service catalog's version. These updates wait for approval on the Dependency Dashboard and are never merged by Renovate.
- Track the `test-infra` release, `controller-gen` and `defaulter-gen` in the Taskfile. Renovate never merges the two generators, because someone has to regenerate the files first.
- Take the Kubernetes version of the controller tests from `go.mod`, which Renovate already updates, instead of pinning it separately.
- Document how to pin a new external version.

Already covered, so not changed: `go.mod` (including `go.miloapis.com/milo`), the Dockerfile's Go image, GitHub Actions, `golangci-lint`, `chainsaw` and `activitytool`.

Out of scope:

- Applying any update. The updates that Renovate offers are reviewed one by one.
- Changes to the shared preset.
- A CI check that generated files are up to date.

## Capabilities

### New Capabilities

None. This changes tooling only, so the change sets `skip_specs: true`.

### Modified Capabilities

None.

## Impact

- **New file:** `renovate.json`.
- **Changed:** `Taskfile.yaml` (comments only), `.github/workflows/test.yml`, `CLAUDE.md`, and a new script in `hack/`.
- **Tests:** the controller tests move from Kubernetes 1.31 to 1.37. They already pass there.
- **Reviewers:** more updates on the Dependency Dashboard (#4). The billing update to the latest release appears straight away, and must wait until the service catalog uses that version.
