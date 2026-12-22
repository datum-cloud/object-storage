# Design

## Context

See `proposal.md` for the motivation and `specs/` for the required behavior.

The manager connects to one API server today, the platform control plane, where `ObjectStorageClass` lives. `ObjectStore` lives in each project's own control plane. Milo serves the same CRDs and webhook configurations everywhere, but stores each project's objects separately, so no single query returns every project's `ObjectStore`.

```
 Platform control plane                      Project control planes
+-------------------------------+           +------------------------------+
| ObjectStorageClass   Project  |           | ObjectStore "default"        |
+-------------------------------+           |   ProviderReady <- provider  |
   ^        ^              ^                |   Ready         <- this repo |
   |        |              |                +------------------------------+
   | get,   | list         | watch             ^                ^
   | list   |              |                   | get (live)     | watch, status
+--+--------+--+  +--------+---------+         |                |
| ObjectStore  |  | project provider |---------|----------------+
| webhook      |  | + controller     |         |     leader only
+--------------+  +------------------+         |
| class delete |-------------------------------+
| webhook      |        every replica
+--------------+
```

The service catalog creates the `ObjectStore` (#10). It applies `spec: {}` with forced server-side apply, repeats that about every hour, and retries failures on its own.

## Goals / Non-Goals

**Goals:**

- Admission works on every replica without a standing connection to any project.
- Everything a class or an `ObjectStore` decision depends on is read live.
- `Bucket` (#11) can reuse the project wiring as it is.

**Non-Goals:**

- Connecting only to projects that use the service. #10 can add that behind the same setting.
- Closing the short race between turning on the service and deleting a class. See Risks.

## Decisions

### 1. Where each rule lives

| Rule | Layer |
|---|---|
| Class reference is required and not empty | CRD schema, checked after the defaulting webhook has filled it in |
| Name is `default` | CEL on the object: `self.metadata.name == 'default'` |
| Class reference can't change | CEL transition rule: `self == oldSelf` |
| Fill in the default class; keep the stored one on update | Defaulting webhook |
| The class exists and isn't being deleted | Validating webhook, on create |
| A class in use can't be deleted | Validating webhook on `ObjectStorageClass` |

A cluster-scoped resource with a fixed name can exist only once, so the API server enforces "one per project" by itself. #9 proposed a webhook, but two simultaneous requests could both pass one.

### 2. The defaulting webhook

- **On create, with no class:** list classes, drop those being deleted, take the defaults and use the first by name. If none is left, return an `Invalid` error on `spec.objectStorageClassRef`. The service catalog copies this message into the project's entitlement, which customers can read, so it names no class or provider.
- **On update, with no class:** copy the reference from the old object in the admission request. Without this, the hourly `spec: {}` could clear the class, get a newer default injected, and then fail the immutability rule. Whether server-side apply really clears a field that a webhook added is untested; this makes the answer irrelevant, and an envtest covers it.
- **Otherwise:** change nothing.

The default is used even when it isn't `Ready`, as #8 decided. The provider picks the `ObjectStore` up once it recovers.

The validating webhook then reads the class by name. It runs only on create, so finalizer and label updates never depend on the class.

Choosing the class and checking it are functions in `internal/validation/objectstorage` that take the classes as arguments.

### 3. Webhooks read the platform directly

Both `ObjectStore` webhooks need only classes, which they read with the manager's `GetAPIReader()`. They never look at the project, so a request for a project the manager hasn't connected to yet works like any other. Compute's `InstanceType` webhook and service-catalog's `ServiceConsumer` webhook went through a connected project and refused valid requests until the connection was up.

This also means Milo's cluster-aware webhook server isn't needed.

### 4. Refuse to delete a class in use

The class's validating webhook also handles `delete`. It lists every `Project` on the platform and reads `objectstores/default` in each one, live. It refuses on the first one that refers to the class.

- **One REST client for all projects.** The path is fixed (`/apis/resourcemanager.miloapis.com/v1alpha1/projects/<project>/control-plane/apis/objectstorage.datumapis.com/v1alpha1/objectstores/default`), so there is no client or discovery per project. Client-side throttling is off, and 20 requests run at a time instead.
- **Every project counts**, ready or not, because one that isn't ready can still hold an `ObjectStore`.
- **`NotFound` means unused only when the project answers that its `ObjectStore` doesn't exist.** Any other 404, such as one for an API that isn't served, says nothing about whether the class is used. It refuses the deletion, and so does any other error or running out of time.
- **Time limit.** The webhook's `timeoutSeconds` is 30, the maximum. The check stops itself after 25 seconds, so the operator gets a clear message instead of a generic timeout.
- **In `single` mode** it reads the one cluster.

The check is behind a small interface, so the webhook can be tested without projects.

Alternatives considered:

- **A finalizer held by the provider controller**, as #9 suggested. Deletion can't be cancelled once requested. One mistake would leave the class being deleted for as long as any project uses it, and it couldn't be used for new projects. Every provider would also have to implement it.
- **The controller's cache.** Only the leader has one, it leaves out projects that aren't ready, and it can't tell "unused" from "not connected yet".
- **A usage record on the class.** It would be fast, but it can be out of date in the direction that loses data.

### 5. One manager for everything

The existing manager is wrapped as a multi-cluster manager. The class controller and all webhooks stay on it unchanged. The `ObjectStore` controller is built with the multi-cluster builder.

`discovery.mode` in `ObjectStorageOperator` selects how clusters are found:

| Mode | Provider | Used for |
|---|---|---|
| `single` (default) | `multicluster-runtime`'s single provider, given the manager's own cluster | kind, e2e |
| `milo` | Milo's project provider, given the platform config | staging, production |

The Milo provider derives each project's address from the platform config, so one kubeconfig is enough. It needs our scheme in its cluster options, `ObjectStore` as a pre-started informer, and 8 projects connecting at once, as service-catalog uses.

**Leader election.** `multicluster-runtime` starts the provider only on the leader. Milo and service-catalog had to work around that because their webhooks use the connections. Ours don't (decisions 3 and 4), so the default is what we want: only the leader connects to projects. Service-catalog needs separate managers for this reason, and we don't.

Unknown modes fail at startup, and the mode is logged.

### 6. The `ObjectStore` controller

It follows `ObjectStorageClass`: one writer per condition, `Status().Update` with an explicit field owner on the object just read, conflicts returned so they're retried, and no write when nothing changed. It doesn't watch classes, and there is no predicate, because `ProviderReady` changes don't change the generation.

| Situation | `Ready` | Reason and message |
|---|---|---|
| Being deleted | `False` | `Deleting` |
| `ProviderReady` missing | `False` | `Pending` |
| `ProviderReady` `False` or `Unknown` | `False` | Copied from `ProviderReady` |
| `ProviderReady` `True` | `True` | `Ready` |

The last three rows are the class's rules, so both controllers share one function for them. The shared function takes the conditions, the generation and the `Pending` message.

If the project is no longer connected, the reconcile ends without an error; reconnecting triggers it again.

Copying the provider's message is safe because customers can't read `ObjectStore`. `Bucket` must not copy anything from here.

**Which provider acts.** A provider controller looks up the `ObjectStore`'s class and acts only if `spec.provider` is its own identity. The match is by provider, not by class, so one provider can serve several classes, each with its own configuration. Neither reference can change, so the same provider is responsible until the `ObjectStore` is gone, including erasing the data. This repo can't enforce the rule, because every provider controller can see every `ObjectStore`. It's part of the provider contract, stated in the comment on `ObjectStoreProviderReady`.

### 7. Visible in project discovery

`parent-contexts` is `Project`. Milo filters discovery for every caller in a project, including this controller and the service catalog, which would then report the type as not served. So customers can learn that the type exists. Keeping them from reading it is up to IAM (#16).

### 8. The alert for a missing default

`ObjectStorageNoDefaultClass` fires after 5 minutes of:

```promql
(
  count by (cluster) (last_over_time(milo_object_storage_classes_default[30d]))
  unless
  max by (cluster) (milo_object_storage_classes_default) == 1
)
and
count by (cluster) (milo_organizations_info)
```

- **First line:** the environment has had a class in the last 30 days. This keeps firing after the only class is deleted, and stays quiet where no class was ever added.
- **`unless`:** a class is the default now.
- **Last line:** the exporter works. `milo_organizations_info` comes from the same exporter and the same Milo API. Without it, an exporter outage would look like a deleted class.

It needs no new metrics. `infra` already looks back 30 days in `DatumCloudProjectExporterCohortAbsent`, against the same metrics store.

### 9. Names and labels

- Webhooks: `mobjectstore.objectstorage.objectstorage.datumapis.com` and `vobjectstore.objectstorage.objectstorage.datumapis.com`, matching the class's.
- Condition constants: `ObjectStoreProviderReady`, `ObjectStoreReady`, `ObjectStoreReasonReady`, `ObjectStoreReasonPending` and `ObjectStoreReasonDeleting`.

### 10. No ActivityPolicy

The service catalog creates and deletes `ObjectStore`s, and customers can't read them, so there is no customer activity to show.

## Risks / Trade-offs

- **[A class can be deleted while a project is turning on the service]** The project's request passes, the check finds nothing, and then the `ObjectStore` is stored. → It takes both within moments of each other. The `ObjectStore` stays `Pending`. The runbook for a missing class covers creating it again under the same name.
- **[The deletion check slows down as projects are added]** → It refuses when it runs out of time, so it never deletes wrongly. Deletions are rare. #10 can narrow the check to projects that use the service.
- **[One unreadable project blocks every class deletion]** → The message names it. Refusing is the safe answer, because deleting the class could strand that project's data.
- **[Flux keeps retrying a refused deletion]** Removing a class from `infra` while it's in use makes its Kustomization fail. → That's the intended signal, and the operator guide explains it.
- **[The leader holds a connection and a cache for every project]** → `ObjectStore` is one small object per project, but each connection costs memory. `infra` must raise the manager's 128Mi limit; service-catalog runs with 2 to 3Gi in production. #10 can limit connections to projects that use the service.
- **[Production runs in `single` mode by mistake]** Then no `ObjectStore` in any project gets a `Ready` condition, and the deletion check misses projects. → The mode is logged at startup, and setting it is a step in the migration plan. Checking a project's `ObjectStore` after deployment confirms it.
- **[The missing-default alert stops after 30 days]** The last class falls out of the window. → A critical alert should be resolved long before that.
- **[Switching the default can page]** If more than 5 minutes pass between the two merges, nobody can turn on the service, so the page is correct. → The operator guide says so.
- **[A new project's `Ready` can take a moment]** The controller connects after the project becomes ready. → Creating the `ObjectStore` doesn't wait for it.

## Migration Plan

1. Release this repo with the CRD, webhooks and controller. Nothing creates an `ObjectStore` until #10.
2. In `infra`, set `discovery.mode: milo`, raise the manager's memory limit, and make sure its identity can list `Project`s and can read `ObjectStore`s and write their status in every project. Staging first.
3. Create an `ObjectStore` in a staging project, check that it gets the default class and `Ready` `False` with reason `Pending`, and check that deleting the class is refused.
4. Deploy the alert, and check that `milo_organizations_info` and the class metrics have the same `cluster` label.

To roll back before #10, delete any test `ObjectStore`s and deploy the previous version. After #10, the CRD must stay, because removing it deletes every project's `ObjectStore`.
