#!/usr/bin/env bash
# Writes a Bucket's status the way a provider controller does, for the bucket's
# current generation.
# Usage: report-provider-ready.sh <status> <reason>
set -euo pipefail

generation="$(kubectl get bucket e2e-bucket --namespace default -o jsonpath='{.metadata.generation}')"
kubectl apply --server-side --subresource=status --field-manager=e2e-provider -f - <<YAML
apiVersion: objectstorage.datumapis.com/v1alpha1
kind: Bucket
metadata:
  name: e2e-bucket
  namespace: default
status:
  bucketName: e2e-bucket-logs
  endpoint: https://s3.example.com
  conditions:
    - type: ProviderReady
      status: "$1"
      reason: $2
      message: Internal provider details.
      observedGeneration: $generation
      lastTransitionTime: "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
YAML
