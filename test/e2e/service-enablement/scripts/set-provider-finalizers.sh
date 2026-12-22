#!/usr/bin/env bash
# Adds or removes the finalizers that a provider controller uses to hold a
# project's ServiceConsumer and ObjectStore until it has closed the account.
# Usage: set-provider-finalizers.sh add|remove
set -euo pipefail

case "$1" in
  add)
    consumer='["services.miloapis.com/provider-teardown"]'
    store='["example.objectstorage.datumapis.com/e2e"]'
    ;;
  remove)
    consumer=null
    store=null
    ;;
  *)
    echo "usage: $0 add|remove" >&2
    exit 1
    ;;
esac

name="$(kubectl get serviceconsumers \
  -o jsonpath='{.items[?(@.spec.serviceRef.name=="objectstorage-datumapis-com")].metadata.name}')"
if [ -n "$name" ]; then
  kubectl patch serviceconsumer "$name" --type=merge -p "{\"metadata\":{\"finalizers\":$consumer}}"
elif [ "$1" = add ]; then
  echo "there is no ServiceConsumer for Object Storage" >&2
  exit 1
fi

if [ "$1" = add ] || kubectl get objectstore default >/dev/null 2>&1; then
  kubectl patch objectstore default --type=merge -p "{\"metadata\":{\"finalizers\":$store}}"
fi
