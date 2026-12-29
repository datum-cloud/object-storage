# Spec Delta

## ADDED Requirements

### Requirement: Object Storage stays on while the project has buckets
The system SHALL refuse to delete a project's entitlement for Object Storage while the project has a `Bucket` in any namespace, including one that is being deleted. The message MUST say to delete the buckets first. Nothing may be torn down by a refused request.

#### Scenario: Project has a bucket
- **WHEN** a customer turns off Object Storage in a project that has a bucket
- **THEN** the request is rejected with the message "Object Storage can't be turned off while the project has buckets. Delete the buckets first.", and the entitlement, the `ServiceConsumer` and the `ObjectStore` are unchanged

#### Scenario: Entitlement uses the service's other name
- **WHEN** the entitlement refers to the service as `objectstorage.datumapis.com` instead of `objectstorage-datumapis-com`, and the project has a bucket
- **THEN** turning it off is rejected in the same way

#### Scenario: Last bucket is gone
- **WHEN** turning off was refused, the customer deletes the last bucket, and turns the service off again once it's gone
- **THEN** the request is accepted

#### Scenario: Buckets can't be read
- **WHEN** a customer turns off Object Storage and the system can't find out whether the project has buckets
- **THEN** the request is rejected

### Requirement: The service's record of a project is kept while the project has buckets
The system SHALL refuse to delete Object Storage's `ServiceConsumer` while its consumer project has a `Bucket` in any namespace, including one that is being deleted. It MUST accept the deletion when that project is being deleted or no longer exists.

#### Scenario: Consumer project has a bucket
- **WHEN** someone deletes the `ServiceConsumer` of a project that has a bucket
- **THEN** the request is rejected with a message that names the project, and the `ServiceConsumer` isn't marked for deletion

#### Scenario: Consumer project has no buckets
- **WHEN** the `ServiceConsumer` of a project without buckets is deleted
- **THEN** the request is accepted

#### Scenario: Consumer project is being deleted
- **WHEN** a project that has buckets is being deleted and its `ServiceConsumer` is deleted
- **THEN** the request is accepted

#### Scenario: Consumer project is gone
- **WHEN** the `ServiceConsumer` of a project that no longer exists is deleted
- **THEN** the request is accepted

#### Scenario: Consumer project can't be read
- **WHEN** a `ServiceConsumer` is deleted and the system can't read the project's record or its buckets
- **THEN** the request is rejected

#### Scenario: Bucket is created while the service is being turned off
- **WHEN** turning off was accepted, and a bucket is created before the service catalog deletes the `ServiceConsumer`
- **THEN** the `ServiceConsumer` isn't deleted until that bucket is gone

### Requirement: Other services aren't affected
The system SHALL apply these checks only to deleting Object Storage's own entitlements and `ServiceConsumer`s, even while the checks are unavailable.

#### Scenario: Another service is turned off
- **WHEN** a project with buckets turns off another service while Object Storage's webhook can't be reached
- **THEN** the request is accepted

#### Scenario: Another service's record is deleted
- **WHEN** the `ServiceConsumer` of another service is deleted while Object Storage's webhook can't be reached
- **THEN** the request is accepted

#### Scenario: Check is unavailable
- **WHEN** a project turns off Object Storage while Object Storage's webhook can't be reached
- **THEN** the request is rejected

## MODIFIED Requirements

### Requirement: Turning the service off deletes the object store
The system SHALL delete a project's `ObjectStore` when the project turns off Object Storage. Turning it off MUST be accepted when the project has no buckets.

#### Scenario: Service is turned off
- **WHEN** a project with an `ObjectStore` and no buckets turns off Object Storage
- **THEN** the request is accepted and the `ObjectStore` is deleted

### Requirement: Deleting the project deletes the object store
The system SHALL delete a project's `ObjectStore` when the project is deleted, even if the project has buckets. The project MUST stay until the provider controller confirms that the storage account is closed.

#### Scenario: Project with storage is deleted
- **WHEN** a project that uses Object Storage is deleted and the provider is still tearing down
- **THEN** the `ObjectStore` is being deleted and the project still exists

#### Scenario: Project with buckets is deleted
- **WHEN** a project that has buckets is being deleted
- **THEN** deleting its entitlement and its `ObjectStore` is accepted

#### Scenario: Teardown finishes
- **WHEN** the provider confirms the teardown for a project being deleted
- **THEN** the project finishes deleting

### Requirement: Undeploying the entry keeps projects' storage
The system SHALL keep the service, its configuration and the `ObjectStore` and `Bucket` types in the control plane when they disappear from the deployed configuration. Every project's `ObjectStore` and `Bucket`s MUST stay.

#### Scenario: Catalog entry is removed from the deployed configuration
- **WHEN** a commit removes the catalog entry, or whatever deploys it, and the change is rolled out
- **THEN** the service stays in the catalog and no `ObjectStore` is deleted

#### Scenario: ObjectStore type is removed from the deployed configuration
- **WHEN** a commit removes the `ObjectStore` type and the change is rolled out
- **THEN** the type stays and no `ObjectStore` is deleted

#### Scenario: Bucket type is removed from the deployed configuration
- **WHEN** a commit removes the `Bucket` type and the change is rolled out
- **THEN** the type stays and no `Bucket` is deleted

### Requirement: Edits that would delete storage fail CI
The system SHALL fail CI when a change to this repo's catalog entry would delete projects' `ObjectStore`s or remove the protection against undeploying.

#### Scenario: Declaration is removed or renamed
- **WHEN** a change removes or renames the `object-store` declaration, or the `ObjectStore` in it
- **THEN** CI fails with a message saying that this deletes every project's data

#### Scenario: Service is no longer published
- **WHEN** a change moves the service to any phase other than `Published`
- **THEN** CI fails with a message saying that this deletes every project's data

#### Scenario: Approval becomes required
- **WHEN** a change makes the service require approval
- **THEN** CI fails with a message saying that this deletes the data of projects that already use it

#### Scenario: Protection is removed
- **WHEN** a change removes the protection from the service, its configuration, the `ObjectStore` type or the `Bucket` type
- **THEN** CI fails with a message naming the object

#### Scenario: Unrelated edit
- **WHEN** a change edits the display name or the description
- **THEN** CI passes

### Requirement: Retiring the service removes unused object stores
The system SHALL delete the `ObjectStore` of every project that has no buckets when an operator deliberately deprecates or retires the service in the catalog. A project that has buckets MUST keep its `ObjectStore` until its last bucket is gone. Operators MUST have documentation that says so.

#### Scenario: Service is deprecated
- **WHEN** an operator moves the service from `Published` to `Deprecated`
- **THEN** the `ObjectStore` of every project without buckets is deleted, and every other one is kept

#### Scenario: Last bucket is deleted after the service was deprecated
- **WHEN** the service is `Deprecated` and a project deletes its last bucket
- **THEN** its `ObjectStore` is deleted without another action

## RENAMED Requirements

- FROM: `### Requirement: Retiring the service removes it everywhere`
- TO: `### Requirement: Retiring the service removes unused object stores`
