#!/usr/bin/env bash
# Sets the Bucket's finalizers, which a provider uses to hold a deletion.
# Usage: set-finalizers.sh <JSON list>
set -euo pipefail

kubectl patch bucket e2e-bucket --namespace default --type=merge -p "{\"metadata\":{\"finalizers\":$1}}"
