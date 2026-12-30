# Design

## Context

See `proposal.md` for the motivation.

The repo has no `renovate.json`, but Renovate runs on it with the rules of the shared preset, `datum-cloud/.github:renovate-config`. What matters here:

- Patch updates, and minor updates of tools that a regex rule finds, open a pull request without approval. Renovate merges it once a person approves it and the checks pass. Other minor and major updates wait on the Dependency Dashboard.
- In a Taskfile, the preset finds a version when its name ends in `VERSION` and a `# renovate: datasource=... depName=...` comment is on the line above.

Renovate's built-in Kustomize support finds `?ref=` in GitHub URLs and `newTag`, so it will detect both service catalog versions by itself. It doesn't find versions in `raw.githubusercontent.com` URLs.

`main` requires one approval, and no status checks.

## Goals / Non-Goals

**Goals:**

- Every pinned external version is tracked by Renovate, or follows one that is.

**Non-Goals:**

- Pinning what floats on purpose, such as the `distroless/static:nonroot` image.

## Decisions

### 1. The service catalog and billing are one group

A rule for `hack/service-catalog/**` puts all its versions in one group, with `dependencyDashboardApproval: true` and `automerge: false`. A regex rule finds the billing version in the five raw URLs.

The rule must override the preset, which would otherwise open minor billing updates without approval and merge them once approved.

Two versions depend on something Renovate can't check:

- The service catalog should be the version production runs.
- Billing should be the version in that catalog release's `go.mod`, because the operator is built against it. Today that's v0.7.4, while billing's latest is v0.20.1.

`prBodyNotes` puts both checks in the pull request's description, so the reviewer doesn't need to know them.

**Alternatives:** not tracking billing would keep the dashboard quiet, but nobody would be told about updates. Reading the version from the catalog's `go.mod` automatically needs a custom data source, which is too much for test setup.

### 2. Code generators are never merged by Renovate

`controller-gen` and `defaulter-gen` get the preset's comment in the Taskfile, with `datasource=go`. The GitHub releases of `controller-tools` also contain `envtest-v...` releases, which aren't versions of the tool.

A repo rule sets `automerge: false` for them and puts them in their own group. A new version can change the generated files, and CI doesn't notice when they're stale. `prBodyNotes` asks the reviewer to run `task generate && task manifests` on the branch.

### 3. test-infra gets a regex rule

`TEST_INFRA_REPO_REF` doesn't end in `VERSION`, so the preset skips it. A regex rule in `renovate.json` finds it. It follows the preset's normal rules, because the E2E workflow uses it in the same pull request.

**Alternative:** renaming the variable. Other Datum and Milo repos use the same name, so keeping it is easier to follow.

### 4. The test Kubernetes version follows go.mod

`hack/envtest-assets.sh` prints the path of the test binaries. It takes the Kubernetes minor version from `k8s.io/api` and the `setup-envtest` release branch from `sigs.k8s.io/controller-runtime`, both in `go.mod`. The Tests workflow and the command in `CLAUDE.md` use it, so the version is no longer written in either place.

This is how kubebuilder's own projects do it. It also keeps the tests close to Milo, whose API server is built from the same Kubernetes minor version.

**Alternative:** a Renovate rule for the pinned version. It could move the tests to a Kubernetes version that our libraries and Milo don't use yet.

### 5. Checking the configuration

Renovate can run locally with `--platform=local --dry-run=extract`, which lists what it finds without changing anything. It reads only committed files and can't fetch the shared preset without a GitHub token. So the check runs on a scratch clone with the preset's content copied in.

It isn't added to CI. The Dependency Dashboard shows the same list after every run.

## Risks / Trade-offs

- **[Someone approves a billing update that the catalog doesn't support]** → The pull request's notes say what to check, and the e2e suite runs against it.
- **[The billing update stays on the dashboard for a long time]** → Accepted. It goes away when the catalog catches up.
- **[A new Kubernetes minor version has no test binaries yet]** → The Tests workflow fails in the pull request that updates `go.mod`, not on `main`.
- **[A new pin is added in a form Renovate doesn't find]** → `CLAUDE.md` says how to add one.
