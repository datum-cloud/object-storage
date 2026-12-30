# Buckets

A `Bucket` is an S3 bucket in a customer's project. Customers create and delete buckets themselves, in any namespace of their project's control plane. A project must turn on Object Storage first, which creates its [`ObjectStore`](object-stores.md).

This page is for staff who help a customer with a bucket. **Customers can read everything on a `Bucket`**, so nothing on it may reveal the storage provider.

## Fields

[`config/samples/objectstorage_v1alpha1_bucket.yaml`](../config/samples/objectstorage_v1alpha1_bucket.yaml) has an example with every option.

| Field | Meaning | Can change later? |
| --- | --- | --- |
| `metadata.name` | The name that other Datum resources and the Portal use. It isn't the S3 name. | No |
| `bucketNamePrefix` | The start of the S3 name. The provider adds a unique suffix. | No |
| `bucketName` | An exact S3 name. All customers share these names, so it may be taken. | No |
| `region` | Where the data is stored. | No |
| `versioning` | `Enabled` or `Suspended`. Leave it out for no versioning. | Yes, but once set it can only be suspended, not removed |
| `objectLock.enabled` | Protects object versions from being deleted. Needs `versioning: Enabled`. | No |
| `objectLock.defaultRetention` | How long new objects are locked, in `days` or `years`. The only mode is `Governance`. | Yes |
| `tags` | Up to 50 S3 tags. | Yes |

Set exactly one of `bucketNamePrefix` and `bucketName`. The API server rejects a bucket or a change that breaks these rules, and the error says which one.

### Reserved names

S3 [reserves some names](https://docs.aws.amazon.com/AmazonS3/latest/userguide/bucketnamingrules.html), so new buckets can't use them:

| Part of the name | Reserved | Applies to |
| --- | --- | --- |
| Start | `xn--`, `sthree-`, `amzn-s3-demo-` | `bucketName` and `bucketNamePrefix` |
| End | `-s3alias`, `--ol-s3`, `--x-s3`, `--table-s3`, `-an` | `bucketName` |

To change a list, edit its rule and message in [`bucket_types.go`](../api/objectstorage/v1alpha1/bucket_types.go), run `task manifests`, and update the tests and this table. Existing buckets keep working when their name is reserved later.

## Read the status

Run these against the project's control plane, not the platform's:

```sh
kubectl get buckets --all-namespaces
kubectl describe bucket <name> --namespace <namespace>
```

| Field | Written by | Meaning |
| --- | --- | --- |
| `Ready` condition | Object Storage | The bucket can be used, and the latest change to it is applied. This is the one to check. |
| `ProviderReady` condition | The provider controller | The bucket at the provider matches the `spec` of the generation in `observedGeneration`. |
| `bucketName` | The provider controller | The final S3 name. |
| `endpoint` | The provider controller | The address S3 clients connect to. |

When `Ready` is `False`, the reason says why. If several apply, the first one in this table is shown:

| Reason | Message | What to check |
| --- | --- | --- |
| `Deleting` | The bucket is being deleted. | If it stays this way, read the provider controller's logs. |
| `SettingUp` | Object Storage is being set up for this project. | Does the project have an `ObjectStore`, and is it `Ready`? If there is none, the project may not have turned on Object Storage. |
| `ProviderUnavailable` | Object Storage is temporarily unavailable. The bucket will be ready again once it recovers. | The project's `ObjectStore` first. If it's `Ready`, the provider reported this itself, so read its controller's logs. |
| `Pending` | The bucket is being created. | If it stays this way, is the provider controller running? |
| `Updating` | The latest change to the bucket is being applied. If the bucket worked before: The bucket can still be used. | If it stays this way, read the provider controller's logs. |
| `NameTaken` | Bucket name `<name>` is already taken. Choose a different name. | Nothing. The customer must create a bucket with another name, because names can't change. |
| `UnsupportedRegion` | Region `<region>` isn't available. Choose a different region. | Nothing. The customer must create a bucket in another region, because regions can't change. |
| `Failed` | There's a problem with this bucket. Contact support if it continues. | `ProviderReady` has the provider's own reason. The details are in the provider controller's logs. |

With `bucketNamePrefix`, the `NameTaken` message is: No free name was found for the prefix `<prefix>`. Choose a different prefix.

`Ready` never repeats what the provider says, because that could reveal who the provider is. If there is no `Ready` condition at all, Object Storage isn't connected to the project. See [Read the status](object-stores.md#read-the-status) of object stores.

## Delete one

The customer deletes the `Bucket`. The provider controller holds the deletion with a finalizer until the bucket is gone at the provider. Don't remove the finalizer by hand, or the bucket and its data stay there.

**While a project has a bucket, Object Storage can't be turned off**, not even while the last bucket is still being deleted. Deleting the whole project does work, and erases its buckets. See [Turn the service on and off](object-stores.md#turn-the-service-on-and-off).

Never delete the `Bucket` CRD. That deletes every bucket in the control plane, and no check can stop it.
