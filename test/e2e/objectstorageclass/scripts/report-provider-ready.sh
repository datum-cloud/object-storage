#!/usr/bin/env bash
# Writes ProviderReady on a class the way a provider controller does.
# Usage: report-provider-ready.sh <class> <generation> <status> <reason>
set -euo pipefail

kubectl apply --server-side --subresource=status --field-manager=e2e-provider -f - <<YAML
apiVersion: objectstorage.datumapis.com/v1alpha1
kind: ObjectStorageClass
metadata:
  name: $1
status:
  conditions:
    - type: ProviderReady
      status: "$3"
      reason: $4
      message: Set by the e2e test.
      observedGeneration: $2
      lastTransitionTime: "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
YAML
