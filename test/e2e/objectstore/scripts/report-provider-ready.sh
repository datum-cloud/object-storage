#!/usr/bin/env bash
# Writes ProviderReady on the ObjectStore the way a provider controller does.
# Usage: report-provider-ready.sh <status> <reason>
set -euo pipefail

kubectl apply --server-side --subresource=status --field-manager=e2e-provider -f - <<YAML
apiVersion: objectstorage.datumapis.com/v1alpha1
kind: ObjectStore
metadata:
  name: default
status:
  conditions:
    - type: ProviderReady
      status: "$1"
      reason: $2
      message: Set by the e2e test.
      observedGeneration: 1
      lastTransitionTime: "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
YAML
