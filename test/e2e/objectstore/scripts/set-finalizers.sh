#!/usr/bin/env bash
# Sets the ObjectStore's finalizers, which a provider uses to hold a deletion.
# Usage: set-finalizers.sh <JSON list>
set -euo pipefail

kubectl patch objectstore default --type=merge -p "{\"metadata\":{\"finalizers\":$1}}"
