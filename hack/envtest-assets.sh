#!/usr/bin/env bash
# Prints the path of the Kubernetes binaries that the controller tests need, and
# downloads them if they're missing. The versions come from go.mod, so the tests
# use the same Kubernetes minor version as our libraries.
set -euo pipefail

cd "$(dirname "$0")/.."

# Prints the minor version of a module in go.mod: 25 for v0.25.3.
minor() {
  go list -m -f '{{.Version}}' "$1" | cut -d. -f2
}

kubernetes="1.$(minor k8s.io/api).x"
branch="release-0.$(minor sigs.k8s.io/controller-runtime)"

go run "sigs.k8s.io/controller-runtime/tools/setup-envtest@${branch}" use "${kubernetes}" -p path
