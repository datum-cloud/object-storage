# Object Storage runbooks

What to check when an Object Storage alert fires. The controller manager's
alerts are in `config/components/prometheus-controller-manager/vmrule.yaml`
and route to the platform team.

## ObjectStorageManagerDown

Severity critical: it pages on-call in production.

No `object-storage-manager` replica has been ready for 5 minutes, so no
resources are reconciled and writes to them are refused: the admission
webhooks fail closed. Pods that crash-loop or fail their readiness probe
count as unavailable, so this fires for those too.

1. Check the pods in `object-storage-system` and their recent events: a crash
   loop, an image that won't pull, or a volume that won't mount (the webhook
   certificate comes from cert-manager).
2. Read the manager's logs. At startup it loads `/config/config.yaml`, which is
   decoded strictly, so an unknown or misspelled key stops it, then connects
   to Milo with the configured kubeconfig.
3. Check the Flux Kustomization that deploys the manager for a failed apply.

## ObjectStorageReconcileErrorsHigh

A controller keeps failing to reconcile, so the records it handles aren't
progressing.

1. The alert names the controller.
2. Find the records that are stuck: their status conditions name the failing
   step and say why.
3. Read the manager's logs for the same records. A `forbidden` error means the
   manager lacks a permission.

## ObjectStorageControllerDown

Severity critical: it pages on-call in production.

A controller has failed over 90% of its reconciles for 20 minutes, across many
records. The manager is up and accepts writes, but customers' changes to that
kind of resource don't take effect. One stuck record can't fire this alert:
that case is `ObjectStorageReconcileFailing`.

1. Look for what changed for everyone at once: a release of the manager, a
   change to its permissions or config, or an outage of a service it calls.
   If a release started it, roll back first.
2. Read the manager's logs for the controller the alert names. The same error
   repeating for every record points at the shared cause. A `forbidden` error
   means the manager lacks a permission.
3. Read a few failing records' status conditions to confirm they fail the
   same way.

## ObjectStorageReconcileFailing

A controller has kept failing at least one reconcile for 30 minutes. Unlike
`ObjectStorageReconcileErrorsHigh`, it fires for a single stuck record.

1. Find the failing record in the manager's logs:
   `kubectl logs -n <namespace> deployment/object-storage-manager | grep 'Reconciler error' | grep <controller>`
2. Read that record's status conditions; they name the failing step and say
   why.
3. Then follow step 3 of `ObjectStorageReconcileErrorsHigh` above.

## ObjectStorageWebhookDown

Severity critical: it pages on-call in production.

A webhook has answered over 90% of its requests with a server error for 10
minutes. The webhooks fail closed, so nearly every write to that kind of
resource is refused, even though the manager is up.

1. Look for what changed: a release of the manager, an expired or rotated
   webhook certificate, or an outage of Milo, which the webhooks read while
   validating. If a release started it, roll back first.
2. Read the manager's logs for the webhook the alert names.

## ObjectStorageWebhookErrors

A webhook is returning server errors, so writes to that kind of resource are
refused.

1. The alert names the webhook. Read the manager's logs for its errors.
2. Webhooks may read other records from Milo while validating, so a Milo
   outage or a missing permission shows up here too.
