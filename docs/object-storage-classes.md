# Object storage classes

An `ObjectStorageClass` connects Object Storage to a storage provider. It names the provider controller in charge and points at that provider's configuration. One class is the default, and projects that turn on Object Storage get it.

Operators manage classes in the platform control plane. Customers can't see them.

## Add a class

Create the provider's configuration first, then a class that points at it:

```yaml
apiVersion: objectstorage.datumapis.com/v1alpha1
kind: ObjectStorageClass
metadata:
  name: example
spec:
  provider: example          # The provider controller in charge. Can't be changed.
  parametersRef:             # The provider's configuration. Can't be changed or shared with another class.
    group: example.objectstorage.datumapis.com
    kind: ProviderConfig
    name: default
  default: true              # Leave out if another class is the default.
```

Then check that it's ready:

```sh
kubectl get objectstorageclasses
kubectl wait --for=condition=Ready objectstorageclass/example --timeout=60s
```

## Read the status

| Condition | Written by | Meaning |
| --- | --- | --- |
| `Ready` | Object Storage | The class can be used. This is the one to check. |
| `ProviderReady` | The provider controller | The provider accepted the class and its configuration. |

`Ready` is `True` while `ProviderReady` is `True`. When it's `False`, the reason says why:

- **`Pending`:** the provider has never reported on the class. If it stays this way, check that the provider controller is running and that `spec.provider` matches its identity.
- **Anything else:** the provider reported a problem. The reason and message are the provider's own.

```sh
kubectl describe objectstorageclass example
```

If the default class isn't ready for 5 minutes, the [`ObjectStorageDefaultClassNotReady`](runbooks/README.md#objectstoragedefaultclassnotready) alert pages on-call.

## Switch the default

Only one class can be the default, so switching takes two steps. If classes are deployed with Flux, use a separate merge for each step. In a single merge, the new class can be rejected because the old one is still the default.

1. Add the new class with `default: false` and wait until it's `Ready`.
2. Set `default: false` on the old class and wait for it to be applied.
3. Set `default: true` on the new class.
4. Check that only the new class is the default:

   ```sh
   kubectl get objectstorageclasses
   ```

The switch takes effect as soon as each change is saved, even if a provider controller is down. It doesn't change `Ready` on either class. Between steps 2 and 3 there is no default, so projects can't turn on Object Storage. Keep that gap short: after 5 minutes, the [`ObjectStorageNoDefaultClass`](runbooks/README.md#objectstoragenodefaultclass) alert pages on-call.

**Projects that already use Object Storage keep their class.** Keep the old class and its provider controller for as long as any project uses them.

### Confirm that the provider saw the change

You don't need to wait for this, because the provider doesn't act on `default`. Changing it creates a new version of the class, and the provider has seen that version when these two numbers match:

```sh
kubectl get objectstorageclass example \
  -o jsonpath='{.metadata.generation} {.status.conditions[?(@.type=="ProviderReady")].observedGeneration}{"\n"}'
```

If they never match, check that the provider controller is running and that it sets `observedGeneration` on `ProviderReady`.

## Change a class

To change provider settings, edit the configuration resource that `parametersRef` points at.

`provider` and `parametersRef` can't be changed, because projects depend on them. To use different ones, create a new class and switch the default to it. If a class was created with the wrong `provider` and no project uses it, delete it and create it again.

## Delete a class

A class can be deleted only when no project uses it. The default class follows the same rule, so switch the default first, or projects can't turn on Object Storage.

```sh
kubectl delete objectstorageclass example
```

Object Storage checks every project before it allows the deletion. If it refuses, the class isn't changed, and the message says why:

| Message | What to do |
| --- | --- |
| `ObjectStorageClass "example" is used by project "my-project"` | Keep the class. The message names one project, but others may use it too. |
| `can't confirm that no project uses ObjectStorageClass "example": 1 of 40 projects couldn't be read, such as "my-project"` | Find out why that project's control plane doesn't answer, then try again. |
| `can't confirm that no project uses ObjectStorageClass "example": the check didn't finish within 25s` | Try again. If it keeps happening, check whether Milo is slow. |

A project uses its class until its `ObjectStore` is gone, which includes the time the provider needs to delete the project's data. See [Object stores](object-stores.md).

**Removing a class from `infra` deletes it too.** While a project uses the class, Flux can't delete it, and its Kustomization fails with the message above. Put the class back in `infra` to fix it.
