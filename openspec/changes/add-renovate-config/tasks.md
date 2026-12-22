# Tasks

## 1. Test Kubernetes version

- [x] 1.1 Add `hack/envtest-assets.sh` (design decision 4), and use it in `.github/workflows/test.yml` and in the verification commands in `CLAUDE.md`. Verify that it prints a Kubernetes 1.37 path, that `task test` passes with it, and that `1.31.0` is no longer in the workflow or `CLAUDE.md`.

## 2. Renovate

- [x] 2.1 Add the `# renovate:` comments for `CONTROLLER_TOOLS_VERSION` and `DEFAULTER_GEN_VERSION` in `Taskfile.yaml`. Verify that `task --list` still works and that only comments changed.
- [x] 2.2 Add `renovate.json` with the preset, the two regex rules and the two groups (design decisions 1 to 3). Verify with `renovate-config-validator`, and with a dry run on a scratch clone (decision 5) that it finds all five billing URLs, both service catalog versions, `test-infra`, `controller-gen` and `defaulter-gen`, and still finds everything on the current dashboard.
- [x] 2.3 Verify in the resolved rules that the service catalog group needs approval and isn't merged by Renovate, and that the generators aren't merged by Renovate.
- [x] 2.4 Add a short section to `CLAUDE.md` on pinning external versions: which forms Renovate finds, when to add a rule, and what to check for the service catalog, billing and generator updates. Update the version comment in `hack/service-catalog/kustomization.yaml` to match. Verify that both match `renovate.json`.

## 3. Integration check

- [x] 3.1 Run `task generate && task manifests`, `task build`, `task test`, `task lint` and `kustomize build hack/service-catalog`. Verify that all pass and that regenerating changes nothing.

## Workflow follow-up

- Archive the change once it has been reviewed.
- After merging to `main`, check that the Dependency Dashboard (#4) lists the new versions, and that the service catalog group is under "Pending Approval".
