# Design

## Context

See `proposal.md` for the motivation and `specs/object-storage-class/spec.md` for the required behavior.

This is the first resource in the `objectstorage.datumapis.com` group. Billing's `PaymentMethodClass` is the closest precedent. This design differs from it in marking the default with a field, requiring `spec`, reading other classes live, and having a controller.

```
 Platform control plane                       Project control plane
+----------------------------------+         +-----------------------------+
| ObjectStorageClass               |<--------| ObjectStore (#9)            |
|   spec.provider       immutable  | by name |   spec.objectStorageClassRef|
|   spec.parametersRef  immutable  |         +-----------------------------+
|   spec.default        editable   |
|   status.conditions              |
|     ProviderReady <-- provider controller (provider repo)
|          |                       |
|          v                       |
|     Ready         <-- class controller (this repo)
+----------------------------------+
```

Classes are created by operators through the `infra` repo and applied by Flux, as billing's are.

## Goals / Non-Goals

**Goals:**

- Put each rule in the first layer that can express it: schema, then CEL, then Go.
- Give each status condition exactly one writer.
- Give #9 and the provider controller constants to import instead of strings to copy.

**Non-Goals:**

- Preventing two defaults or duplicate references under simultaneous writes. See Risks.
- Automating the switch from one default to another.

## Decisions

### 1. Schema first, then CEL, then Go

| Rule | Layer |
|---|---|
| Required fields, non-empty strings, boolean `default` | CRD schema |
| `provider` and `parametersRef` can't change | CEL transition rule on each field (`self == oldSelf`) |
| One default | Go webhook, because CEL can't read other objects |
| One class per `parametersRef` | Go webhook, for the same reason |

The API server enforces schema and CEL rules itself, so they hold even when the webhook is down. `CLAUDE.md` currently sends every rule to `internal/validation`; this change updates it to this order.

`Spec` is declared `json:"spec"` and required. Billing and the example resource use `omitempty`, which makes `spec` optional, so an object without one skips the checks on the fields inside it. Both immutable fields are required, so an update can't avoid the CEL rules by removing them.

### 2. Mark the default with `spec.default`

A label change doesn't bump `metadata.generation`, so an old `ProviderReady=True` would look the same as one the provider wrote after the change. A spec field bumps it, which makes `observedGeneration` a reliable confirmation. A boolean also can't hold a mistyped value like `"True"`, which a CRD's CEL rules couldn't catch because they can't read labels.

- **Cost:** it departs from #8 and the enhancement, and classes can no longer be selected by label. Readers list all classes and filter, which is fine for the handful that will exist.
- **Alternative, keep the label and have the provider copy it into status:** rejected. It adds a second record of the default that can disagree with the first.

### 3. Only `provider` and `parametersRef` are immutable

Each `ObjectStore` keeps its class for life because the provider holds state for it. Changing what's behind a class would move every project to a controller or account that doesn't have their data. Operators can still change settings by editing the configuration resource that `parametersRef` names.

### 4. One class per configuration, whatever the provider

The duplicate check compares only `group`, `kind` and `name`. The configuration belongs to one provider, so the same reference under another `provider` is a mistake. It runs only on create, because the field can't change afterwards.

### 5. Read other classes live

The webhook lists classes with the manager's `GetAPIReader()` and passes them to functions in `internal/validation/objectstorage`, which need no API client. Billing uses the cached client. Right after a default is removed, a stale cache would still show it and wrongly reject the new one.

The list runs on every create, and on an update only when `spec.default` changes from `false` to `true`. If it fails, the webhook returns an internal error and the write is refused.

### 6. Check for another default only when a class becomes one

Billing checks every update to a default class. If a race left two defaults, that would block unrelated edits to either one, such as a provider adding its finalizer.

### 7. One condition per writer

| Field | Writer |
|---|---|
| `ProviderReady` condition | Provider controller |
| `Ready` condition and `status.observedGeneration` | Class controller, this repo |

The class controller writes with `Status().Update` and an explicit field owner. An update sends the whole status, including `ProviderReady`, so what protects the provider's condition is `resourceVersion`: if the provider writes between our read and our update, the API server returns a conflict. The controller returns that error and retries with fresh data. The field owner doesn't prevent overwrites; it only records in `managedFields` which controller changed what.

- **Alternative, server-side apply:** avoids conflicts, but `client.Apply` is deprecated and its replacement needs generated apply configurations. That's too much for one status write on objects that rarely change.

The provider controller may use either server-side apply or an update that carries the `resourceVersion` it read. It must not use a merge patch without one, because that would replace the whole `conditions` list.

This matches what #9 plans for `ObjectStore`. The API package exports both condition types and the reasons `Pending` and `Ready`. Providers define their own failure reasons.

### 8. How `Ready` is computed

| `ProviderReady` | `Ready` | Reason and message |
|---|---|---|
| Missing | `False` | `Pending` |
| `False` or `Unknown` | `False` | Copied from `ProviderReady` |
| `True` | `True` | `Ready` |

- The generation of `ProviderReady` doesn't matter. `default` is the only field that can change, and the provider doesn't act on it, so a result for an older generation is still correct. Requiring the current generation would make a working class `Pending` after every switch, page on-call if the provider is slow, and give new projects a class that isn't ready.
- If an editable field that the provider acts on is ever added, `Ready` must compare the generations again.

- The computation is a function with no API client, so a table-driven test covers every row.
- The controller must react to status changes, because `ProviderReady` lives there. It can't use a predicate that only passes generation changes.
- It skips the write when nothing changed, so its own update doesn't trigger an endless loop.
- `lastTransitionTime` changes only when the condition's status does.
- Copying the provider's message is safe because only operators can read classes. #9 must not do this for `ObjectStore`, which customers can read.

### 9. The default never waits for readiness

Only this service uses `spec.default`, when #9 injects a class. The provider doesn't act on it. So a switch takes effect once it's stored, even if the provider is down, and `Ready` doesn't change. Operators who want to know that the provider has seen it compare the `observedGeneration` of `ProviderReady` with the class's `generation`. A class that is no longer the default keeps serving its projects.

### 10. Name the webhook for the pending alert rule

The webhook is named `vobjectstorageclass.objectstorage.objectstorage.datumapis.com`. The `fix/alerts-and-lease-rbac` branch, not merged yet, adds the `ObjectStorageWebhookUnreachable` alert, which finds this service's webhooks by the suffix `.objectstorage.datumapis.com`. The example's current `.kb.io` name would be missed by it. This name is valid with or without that branch.

### 11. No ActivityPolicy

The repo requires one for each user-facing resource. Only operators use classes.

### 12. Alert from the stored class, with no Go code

`infra` runs a shared `kube-state-metrics` collector that reads Milo's API and turns object fields into metrics. A service describes the fields in a ConfigMap labelled `telemetry.datumapis.com/core-resource-metrics-config: "true"`. Billing ships its ConfigMaps from `config/resources-metrics`, and feedback alerts on a `Ready` condition this way. This change does the same, with the prefix `milo_object_storage_classes`:

| Metric | Field |
|---|---|
| `_default` | `spec.default` |
| `_generation` | `metadata.generation` |
| `_observed_generation` | `status.observedGeneration` |
| `_status_condition` (labels `type`, `reason`) | `status.conditions` |

`ObjectStorageDefaultClassNotReady` fires after 5 minutes of:

```promql
max by (cluster, resource_name) (milo_object_storage_classes_default) == 1
unless
(
  max by (cluster, resource_name) (milo_object_storage_classes_status_condition{type="Ready"}) == 1
  and
  max by (cluster, resource_name) (milo_object_storage_classes_observed_generation)
    == max by (cluster, resource_name) (milo_object_storage_classes_generation)
)
```

- **`unless` covers missing data.** A class with no status has no condition metric, so nothing cancels the alert.
- **Comparing generations catches a stopped controller.** Both values are about this service, not the provider: `status.observedGeneration` falls behind only when our controller hasn't processed the last change. A slow provider doesn't affect it.
- **It works while the manager is down**, because the collector reads the class from Milo.
- **`resource_name` is the class name.** The collector's scrape config renames the `name` label to it.
- **No `namespace` label.** Classes are cluster-scoped, and the scrape config drops the collector's own namespace.

Alternative considered: a gauge set by the controller, as billing does for `billing_pricelist_ready`. It needs Go code and disappears when no controller is running.

## Risks / Trade-offs

- **[Two simultaneous writes can create two defaults or two classes with the same reference]** Neither request sees the other. → Classes stay editable (decision 6), so an operator can fix the default or delete the duplicate. #9 should choose the first default by name when it finds more than one, as billing does.
- **[Simultaneous status writes cause conflicts]** They appear as occasional reconcile errors in the logs. → Each retry reads fresh data, and classes rarely change.
- **[A provider that doesn't set `observedGeneration` can't confirm a switch]** The class still becomes ready, but nobody can tell which version the provider saw. → Require it in the comment on the constant and in the operator guide.
- **[No default exists while switching]** New `ObjectStore`s are rejected until the new default is set. → Projects that already have one aren't affected, and the operator guide keeps the gap short. #10 should confirm that the service catalog retries a rejected create.
- **[Switching in a single merge can fail]** The new class may be checked while the old one is still the default. → The operator guide uses two merges.
- **[The alert misses a provider controller that crashes after reporting ready]** `ProviderReady` stays `True`, so the class still looks ready. → The provider repo needs its own alert for its controller being down.
- **[The alert depends on the shared collector]** If the collector is down, or `infra` hasn't deployed the configuration, there are no metrics and the alert stays quiet. → Deploy the configuration before the first class, and check that its metrics arrive.
- **[The alert doesn't cover having no default class]** New projects can't get storage then either, but alerting on it would page in every environment until its first class is added. This includes deleting the only class, which removes its metrics. → No project can use a class before #9, so the alert belongs there. Until then, the operator guide has operators check the default after a switch.
- **[A class in use can be deleted]** `ObjectStore`s live in project control planes, so this webhook can't cheaply find them. → No project can use a class before #9, so #9 must add the guard. One option is a finalizer that the provider controller holds while the class is in use.
- **[Hiding the type isn't access control]** Milo's annotation only filters discovery, and a request that knows the type is still served. → IAM (#16) must give customers no permission on classes.

## Migration Plan

1. Release this repo with the CRD, webhook and controller. No class exists yet, so nothing changes for users.
2. In the `infra` repo, deploy `config/resources-metrics` with a Flux Kustomization, as billing does, and add the alert component if it isn't deployed yet.
3. Once the provider controller is deployed, add its configuration and a class with `spec.default: true` in the `infra` repo, staging first. Check that the class's metrics arrive.

To roll back, remove the webhook, controller and CRD. That's safe only while no `ObjectStore` refers to a class.

## Open Questions

- **Can customers learn the provider from the class name?** The class can be named after the provider, such as `wasabi`, because customers can't read classes. But #9 copies the name into each project's `ObjectStore`, and #16 plans to let project viewers read that. #9 and #16 need to resolve this, for example by not giving customers read access to `ObjectStore` and showing its readiness another way. It doesn't change this resource.
