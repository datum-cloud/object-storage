# bucket Specification

## Purpose

Lets customers create, configure and delete S3 buckets in their project, and shows them whether each bucket is ready to use without revealing the storage provider.

## Requirements

### Requirement: Projects have buckets
The system SHALL provide a namespaced `Bucket` resource in `objectstorage.datumapis.com/v1alpha1`, served in each project's control plane. `metadata.name` is the name other Datum resources use for the bucket. The resource MUST be declared as visible in the project context.

#### Scenario: Bucket is created
- **WHEN** a customer creates a `Bucket` with a valid name and a region
- **THEN** it is stored

#### Scenario: Same name in two namespaces
- **WHEN** a project has a `Bucket` named `logs` in one namespace and creates another `logs` in a different namespace
- **THEN** both exist

#### Scenario: Spec is left out
- **WHEN** a `Bucket` is created without a `spec`
- **THEN** the request is rejected

### Requirement: S3 name is chosen in one of two ways
The system SHALL require exactly one of `spec.bucketNamePrefix`, which the provider completes with a unique suffix, or `spec.bucketName`, an exact S3 name. There MUST NOT be a default.

#### Scenario: Neither is set
- **WHEN** a `Bucket` is created with neither field
- **THEN** the request is rejected with a message saying to set exactly one

#### Scenario: Both are set
- **WHEN** a `Bucket` is created with both fields
- **THEN** the request is rejected with a message saying to set exactly one

### Requirement: S3 names are valid
The system SHALL accept only lowercase letters, digits and hyphens in both name fields. `bucketName` MUST have 3 to 63 characters and start and end with a letter or digit. `bucketNamePrefix` MUST have 1 to 57 characters and start with a letter or digit.

#### Scenario: Exact name is invalid
- **WHEN** `bucketName` is `ab`, `Audit`, `audit-`, `audit.logs` or `192.168.0.1`
- **THEN** the request is rejected with an error on `spec.bucketName`

#### Scenario: Prefix ends in a hyphen
- **WHEN** `bucketNamePrefix` is `audit-exports-`
- **THEN** the request is accepted

#### Scenario: Prefix leaves no room for the suffix
- **WHEN** `bucketNamePrefix` has 58 characters
- **THEN** the request is rejected with an error on `spec.bucketNamePrefix`

### Requirement: Reserved S3 names are rejected
The system SHALL reject a new `Bucket` whose `bucketName` or `bucketNamePrefix` starts with `xn--`, `sthree-` or `amzn-s3-demo-`, or whose `bucketName` ends with `-s3alias`, `--ol-s3`, `--x-s3`, `--table-s3` or `-an`. The message MUST list the reserved starts or ends. Reserving another name later MUST NOT affect buckets that already exist.

#### Scenario: Reserved start
- **WHEN** a `Bucket` is created with `bucketName` `xn--logs` or `bucketNamePrefix` `sthree-logs-`
- **THEN** the request is rejected with an error on that field that lists the reserved starts

#### Scenario: Reserved end
- **WHEN** a `Bucket` is created with `bucketName` `logs-s3alias`
- **THEN** the request is rejected with an error on `spec.bucketName` that lists the reserved ends

#### Scenario: Prefix with a reserved end
- **WHEN** a `Bucket` is created with `bucketNamePrefix` `logs-an`
- **THEN** the request is accepted, because a suffix is added after it

#### Scenario: Similar name
- **WHEN** a `Bucket` is created with `bucketName` `logs-xn--a` or `logs-plan`
- **THEN** the request is accepted

#### Scenario: Name is reserved later
- **WHEN** a release reserves a name that an existing bucket has, and the bucket's tags or finalizers are changed
- **THEN** the request is accepted

### Requirement: Name and region never change
The system SHALL reject an update that changes, adds or removes `bucketName` or `bucketNamePrefix`, or changes `region`. `region` MUST be set when the bucket is created.

#### Scenario: Region is changed
- **WHEN** an update changes `region`
- **THEN** the request is rejected with a message saying that the region can't be changed

#### Scenario: Naming is switched
- **WHEN** an update replaces `bucketName` with `bucketNamePrefix`
- **THEN** the request is rejected

### Requirement: Versioning can be suspended but not removed
The system SHALL accept `Enabled` or `Suspended` for `spec.versioning`, or no value for a bucket that never had versioning. Once set, it MUST NOT be removed.

#### Scenario: Versioning is suspended
- **WHEN** a bucket without object lock changes `versioning` from `Enabled` to `Suspended`
- **THEN** the request is accepted

#### Scenario: Versioning is removed
- **WHEN** an update removes `versioning` from a bucket that had it
- **THEN** the request is rejected with a message saying to suspend it instead

### Requirement: Object lock requires versioning
The system SHALL accept object lock only while `versioning` is `Enabled`.

#### Scenario: Object lock without versioning
- **WHEN** a `Bucket` is created with object lock and without `versioning`
- **THEN** the request is rejected with the message "Object lock requires versioning"

#### Scenario: Versioning is suspended on a locked bucket
- **WHEN** an update sets `versioning` to `Suspended` on a bucket with object lock
- **THEN** the request is rejected with the message "Object lock requires versioning"

### Requirement: Object lock is set at creation
The system SHALL reject an update that turns object lock on or off.

#### Scenario: Object lock is turned off
- **WHEN** an update disables or removes `objectLock` on a locked bucket
- **THEN** the request is rejected with a message saying that object lock can only be set at creation

#### Scenario: Object lock is added later
- **WHEN** an update enables `objectLock` on a bucket created without it
- **THEN** the request is rejected with a message saying that object lock can only be set at creation

### Requirement: Default retention is valid
The system SHALL accept `defaultRetention` only with object lock enabled, with mode `Governance` and exactly one of `days` (1 to 36500) or `years` (1 to 100). It can be changed, added or removed later.

#### Scenario: Both periods are set
- **WHEN** `defaultRetention` has both `days` and `years`
- **THEN** the request is rejected with a message saying to set exactly one

#### Scenario: Compliance mode is requested
- **WHEN** `defaultRetention.mode` is `Compliance`
- **THEN** the request is rejected with a message that lists `Governance` as the supported value

#### Scenario: Retention without object lock
- **WHEN** `defaultRetention` is set and object lock is disabled
- **THEN** the request is rejected

#### Scenario: Period is changed
- **WHEN** an update changes `defaultRetention` from 7 years to 90 days
- **THEN** the request is accepted

### Requirement: Tags follow S3 limits
The system SHALL accept up to 50 tags. Keys MUST have 1 to 128 characters and not start with `aws:` in any letter case, and values at most 256. Both MUST contain only letters, digits, spaces and `_ . : / = + - @`.

#### Scenario: Valid tags
- **WHEN** a bucket has the tags `team=data` and `équipe données=a+b`
- **THEN** the request is accepted

#### Scenario: Largest allowed tags
- **WHEN** a bucket has 50 tags with keys of 128 characters and values of 256
- **THEN** the request is accepted

#### Scenario: Invalid tags
- **WHEN** a bucket has 51 tags, an empty key, a key starting with `aws:`, or a `#` in a key or value
- **THEN** the request is rejected with an error on `spec.tags`

### Requirement: Provider reports the bucket
The system SHALL let the provider controller report the final S3 name in `status.bucketName`, the address in `status.endpoint`, and whether the bucket matches its spec in a `ProviderReady` condition with the generation it evaluated. The service MUST NOT write any of them. The published API MUST define the condition types and the shared reasons.

#### Scenario: Provider reports a bucket
- **WHEN** the provider writes `bucketName`, `endpoint` and `ProviderReady` through the status subresource
- **THEN** they are stored, and stay unchanged when the service updates `Ready`

### Requirement: Bucket is ready when the provider applied it
The system SHALL set `Ready` to `True` only when `ProviderReady` is `True` for the bucket's current generation, the project's `ObjectStore` is `Ready`, and the bucket isn't being deleted. `Ready` MUST carry the generation it was evaluated for.

#### Scenario: Provider applied the bucket
- **WHEN** the `ObjectStore` is `Ready` and the provider sets `ProviderReady` to `True` for the current generation
- **THEN** `Ready` becomes `True`

#### Scenario: Storage account stops being ready
- **WHEN** a bucket is `Ready` and the project's `ObjectStore` stops being `Ready`
- **THEN** the bucket's `Ready` becomes `False`

#### Scenario: Storage account recovers
- **WHEN** the `ObjectStore` becomes `Ready` again and the bucket's `ProviderReady` is `True` for its current generation
- **THEN** the bucket's `Ready` becomes `True` without a change to the bucket

### Requirement: Ready says why a bucket can't be used
The system SHALL give `Ready` `False` the first reason that applies: `Deleting`, `SettingUp`, `ProviderUnavailable`, `Pending`, `Updating`, then the provider's own reason.

#### Scenario: Bucket is being deleted
- **WHEN** a ready bucket is deleted and a finalizer holds it
- **THEN** the reason is `Deleting`

#### Scenario: Storage account isn't ready yet
- **WHEN** the `ObjectStore` is missing or not `Ready`, and the provider has never reported on the bucket
- **THEN** the reason is `SettingUp`

#### Scenario: Storage account has a problem later
- **WHEN** the `ObjectStore` isn't `Ready`, and the provider has reported on the bucket before
- **THEN** the reason is `ProviderUnavailable`

#### Scenario: Provider hasn't reported
- **WHEN** the `ObjectStore` is `Ready` and the bucket has no `ProviderReady`
- **THEN** the reason is `Pending`

#### Scenario: Change isn't applied yet
- **WHEN** a ready bucket's tags are changed and `ProviderReady` is still for the previous generation
- **THEN** the reason is `Updating`

#### Scenario: Provider reports a known problem
- **WHEN** `ProviderReady` is `False` for the current generation with reason `NameTaken`, `UnsupportedRegion` or `ProviderUnavailable`
- **THEN** `Ready` has the same reason, with the service's own message

### Requirement: Ready never reveals the provider
The system SHALL write its own messages in a bucket's `Ready` condition. It MUST NOT copy a message from the provider or from the `ObjectStore`, or a reason that the published API doesn't define.

#### Scenario: Provider reports an unknown reason
- **WHEN** `ProviderReady` is `False` with reason `AcmeQuotaExceeded` and a message that names the provider
- **THEN** `Ready` is `False` with reason `Failed` and a general message, and neither contains the provider's text

#### Scenario: Exact name is taken
- **WHEN** the provider reports `NameTaken` for a bucket with `bucketName` `audit-exports`
- **THEN** the message is "Bucket name `audit-exports` is already taken. Choose a different name."

### Requirement: Every project's buckets are covered
The system SHALL keep `Ready` up to date for the buckets of every ready project, in every namespace, including projects created while the service is running.

#### Scenario: Two projects
- **WHEN** the `ObjectStore` of project `a` stops being `Ready` and the one of project `b` stays `Ready`
- **THEN** only the buckets of `a` stop being `Ready`

### Requirement: Listing shows what customers need
The system SHALL show the final S3 name, the region, the `Ready` status and the age of a `Bucket` in the standard table output.

#### Scenario: Customer lists buckets
- **WHEN** a customer lists buckets with `kubectl get buckets`
- **THEN** the output has columns for the S3 name, region, readiness and age
