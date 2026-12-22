#!/usr/bin/env bash
# Applies the empty ObjectStore the way the service catalog does.
set -euo pipefail

kubectl apply --server-side --force-conflicts --field-manager=services-operator-provisioning \
  -f resources/store.yaml
