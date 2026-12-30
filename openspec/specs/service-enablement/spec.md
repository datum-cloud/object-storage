# service-enablement Specification

## Purpose

Lets a project turn Object Storage on and off through the service catalog, and keeps projects' storage from being deleted by a mistake in how the service is deployed.

## Requirements

### Requirement: Object Storage is in the service catalog
The system SHALL register Object Storage in the service catalog as a published service named `objectstorage.datumapis.com`. A project MUST be able to turn it on without anyone's approval.

#### Scenario: Project turns the service on
- **WHEN** a project requests the `objectstorage.datumapis.com` service
- **THEN** its entitlement becomes active without an approval step

### Requirement: Turning the service on creates the object store
The system SHALL give each project that turns on Object Storage exactly one `ObjectStore`, named `default`, with the default class. A project that hasn't turned it on MUST NOT get one.

#### Scenario: Service is turned on
- **WHEN** a default class exists and a project turns on Object Storage
- **THEN** the project has one `ObjectStore`, named `default`, that uses the default class

#### Scenario: Service is published
- **WHEN** Object Storage is in the catalog and a project hasn't turned it on
- **THEN** that project has no `ObjectStore`

### Requirement: The entitlement shows whether setup worked
The system SHALL let customers see on their project's entitlement whether the `ObjectStore` was installed, without access to the `ObjectStore` itself. `SetupComplete` MUST be `True` once it's installed, even if the provider hasn't reported yet.

#### Scenario: Object store is installed
- **WHEN** a project turns on Object Storage and its `ObjectStore` is created
- **THEN** the entitlement lists the `object-store` resource as `Installed`, and `SetupComplete` is `True`

#### Scenario: There is no default class
- **WHEN** a project turns on Object Storage while no class is the default
- **THEN** the entitlement lists the `object-store` resource as `Failed`, and `SetupComplete` is `False`

#### Scenario: Default class is added later
- **WHEN** setup failed because there was no default class, and a class then becomes the default
- **THEN** the `ObjectStore` is created and `SetupComplete` becomes `True` without the customer doing anything

### Requirement: Turning the service off deletes the object store
The system SHALL delete a project's `ObjectStore` when the project turns off Object Storage. Turning it off MUST NOT be refused, whatever the project stores.

#### Scenario: Service is turned off
- **WHEN** a project with an `ObjectStore` turns off Object Storage
- **THEN** the request is accepted and the `ObjectStore` is deleted

### Requirement: Turning off finishes after the provider's teardown
The system SHALL keep the project's entitlement until the provider controller confirms that the storage account is closed.

#### Scenario: Provider is still tearing down
- **WHEN** a project turns off Object Storage and the provider holds the project's `ServiceConsumer`
- **THEN** the entitlement stays, marked as being deleted

#### Scenario: Provider has finished
- **WHEN** the provider releases the `ServiceConsumer` and the `ObjectStore`
- **THEN** the `ServiceConsumer`, the `ObjectStore` and the entitlement are gone

### Requirement: Deleting the project deletes the object store
The system SHALL delete a project's `ObjectStore` when the project is deleted. The project MUST stay until the provider controller confirms that the storage account is closed.

#### Scenario: Project with storage is deleted
- **WHEN** a project that uses Object Storage is deleted and the provider is still tearing down
- **THEN** the `ObjectStore` is being deleted and the project still exists

#### Scenario: Teardown finishes
- **WHEN** the provider confirms the teardown for a project being deleted
- **THEN** the project finishes deleting

### Requirement: Undeploying the entry keeps projects' storage
The system SHALL keep the service, its configuration and the `ObjectStore` type in the control plane when they disappear from the deployed configuration. Every project's `ObjectStore` MUST stay.

#### Scenario: Catalog entry is removed from the deployed configuration
- **WHEN** a commit removes the catalog entry, or whatever deploys it, and the change is rolled out
- **THEN** the service stays in the catalog and no `ObjectStore` is deleted

#### Scenario: ObjectStore type is removed from the deployed configuration
- **WHEN** a commit removes the `ObjectStore` type and the change is rolled out
- **THEN** the type stays and no `ObjectStore` is deleted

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
- **WHEN** a change removes the protection from the service, its configuration or the `ObjectStore` type
- **THEN** CI fails with a message naming the object

#### Scenario: Unrelated edit
- **WHEN** a change edits the display name or the description
- **THEN** CI passes

### Requirement: Retiring the service removes it everywhere
The system SHALL delete the `ObjectStore` of every project when an operator deliberately deprecates, retires or deletes the service in the catalog. Operators MUST have documentation that says so.

#### Scenario: Service is deprecated
- **WHEN** an operator moves the service from `Published` to `Deprecated`
- **THEN** every project's `ObjectStore` is deleted
