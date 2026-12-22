# object-store Specification

## Purpose

Represents the one storage account a project has at the storage provider: which class it uses, whether it's ready, and when it must be removed. The service creates it and only staff read it.

## Requirements

### Requirement: Project has one object store
The system SHALL provide a cluster-scoped `ObjectStore` resource in `objectstorage.datumapis.com/v1alpha1`, served in each project's control plane. A project MUST have at most one, and it MUST be named `default`.

#### Scenario: First object store is accepted
- **WHEN** an `ObjectStore` named `default` is created in a project that has none, and a default class exists
- **THEN** it is created

#### Scenario: Any other name is rejected
- **WHEN** an `ObjectStore` with a name other than `default` is created
- **THEN** the request is rejected with a message saying that a project has one `ObjectStore` and it must be named `default`

#### Scenario: Projects are independent
- **WHEN** project `a` has an `ObjectStore` and one is created in project `b`
- **THEN** it is created in `b`, and the one in `a` is unchanged

### Requirement: Default class is filled in
The system SHALL set `spec.objectStorageClassRef.name` to the default class when an `ObjectStore` is created without one. If more than one class is marked as the default, it MUST use the first by name.

#### Scenario: Class is omitted
- **WHEN** class `a` is the default and an `ObjectStore` is created with an empty `spec`
- **THEN** it is stored with `spec.objectStorageClassRef.name` set to `a`

#### Scenario: Class is given
- **WHEN** class `a` is the default, class `b` exists, and an `ObjectStore` is created that names `b`
- **THEN** it is stored with `b`

#### Scenario: Two classes are marked as the default
- **WHEN** classes `b` and `a` are both marked as the default and an `ObjectStore` is created with an empty `spec`
- **THEN** it is stored with `a`

#### Scenario: Default class isn't ready
- **WHEN** the default class has `Ready` `False` and an `ObjectStore` is created with an empty `spec`
- **THEN** it is stored with the default class

### Requirement: Object store needs a usable class
The system SHALL reject creating an `ObjectStore` that would have no usable class. A class is usable when it exists and isn't being deleted.

#### Scenario: No default class
- **WHEN** no class is the default and an `ObjectStore` is created without a class
- **THEN** the request is rejected with a message saying that there is no default class

#### Scenario: Default class is being deleted
- **WHEN** the only default class is being deleted and an `ObjectStore` is created without a class
- **THEN** the request is rejected with a message saying that there is no default class

#### Scenario: Named class doesn't exist
- **WHEN** an `ObjectStore` is created that names a class that doesn't exist
- **THEN** the request is rejected with a message that names the class

#### Scenario: Named class is being deleted
- **WHEN** an `ObjectStore` is created that names a class that is being deleted
- **THEN** the request is rejected with a message that names the class

#### Scenario: Classes can't be read
- **WHEN** an `ObjectStore` is created and the classes can't be read
- **THEN** the request is rejected with an internal error

### Requirement: Missing default message is safe for customers
The system SHALL NOT name a provider, a class or any provider configuration in the message that rejects an `ObjectStore` for having no default class, because the service catalog shows that message to customers.

#### Scenario: Turning on the service without a default class
- **WHEN** the service catalog creates an `ObjectStore` with an empty `spec` and no class is the default
- **THEN** the rejection message contains no provider, class or configuration name

### Requirement: Class never changes
The system SHALL keep the class an `ObjectStore` was created with for as long as it exists. An update that names another class MUST be rejected.

#### Scenario: Changing the class is rejected
- **WHEN** an `ObjectStore` uses class `a` and an update sets it to class `b`
- **THEN** the request is rejected with a message saying that the class can't be changed

#### Scenario: Default changes later
- **WHEN** an `ObjectStore` uses class `a` and class `b` becomes the default
- **THEN** the `ObjectStore` still uses `a`

### Requirement: Repeating the original request is safe
The system SHALL accept an update that leaves out `spec.objectStorageClassRef`, and MUST keep the stored class. The service catalog repeats its original request, with an empty `spec`, for as long as the service is on.

#### Scenario: Same request after the default changed
- **WHEN** an `ObjectStore` was created with an empty `spec` and got class `a`, class `b` has since become the default, and the same request is applied again
- **THEN** the request is accepted and the `ObjectStore` still uses `a`

#### Scenario: Same request while there is no default
- **WHEN** an `ObjectStore` uses class `a`, no class is the default, and the original request is applied again
- **THEN** the request is accepted and the `ObjectStore` still uses `a`

### Requirement: Provider reports the storage account
The system SHALL let the provider controller report through a `ProviderReady` status condition whether the storage account exists. Only the provider controller named in `spec.provider` of the `ObjectStore`'s class writes it, and every other provider controller MUST ignore that `ObjectStore`. The service itself MUST NOT write `ProviderReady`. The published API MUST define the condition types and the shared reasons.

#### Scenario: Provider reports ready
- **WHEN** a provider controller sets `ProviderReady` to `True` through the status subresource
- **THEN** the condition is stored and `spec` is unchanged

#### Scenario: Two providers are running
- **WHEN** class `a` names provider `x`, class `b` names provider `y`, and an `ObjectStore` uses class `a`
- **THEN** only `x` sets up its storage account and writes its `ProviderReady`, and `y` ignores it

### Requirement: Ready follows the provider
The system SHALL set the `Ready` condition on every `ObjectStore` that isn't being deleted. It MUST be `True` when `ProviderReady` is `True`, whatever generation `ProviderReady` was written for, and `False` otherwise. `Ready` MUST carry the generation it was evaluated for.

#### Scenario: No provider has responded
- **WHEN** an `ObjectStore` is created and has no `ProviderReady` condition
- **THEN** `Ready` is `False` with reason `Pending`

#### Scenario: Provider is ready
- **WHEN** the provider sets `ProviderReady` to `True`
- **THEN** `Ready` becomes `True`

#### Scenario: Provider is not ready
- **WHEN** `ProviderReady` is `False` or `Unknown`
- **THEN** `Ready` is `False` with the reason and message from `ProviderReady`

#### Scenario: Provider stops being ready
- **WHEN** `Ready` is `True` and the provider changes `ProviderReady` to `False`
- **THEN** `Ready` becomes `False` with the provider's reason and message

#### Scenario: Provider reports while Ready is being updated
- **WHEN** the provider changes `ProviderReady` while the system is updating `Ready`
- **THEN** the provider's change is kept and `Ready` ends up matching it

#### Scenario: Class stops being ready
- **WHEN** an `ObjectStore` is `Ready` and its class's `Ready` becomes `False`
- **THEN** the `ObjectStore` stays `Ready`

### Requirement: Storage being deleted isn't ready
The system SHALL set `Ready` to `False` with reason `Deleting` while an `ObjectStore` is being deleted, whatever `ProviderReady` says.

#### Scenario: Provider is still cleaning up
- **WHEN** a ready `ObjectStore` is deleted and the provider's finalizer holds it while it removes the data
- **THEN** `Ready` is `False` with reason `Deleting`

### Requirement: Deletion is never blocked by the service
The system SHALL accept every request to delete an `ObjectStore`, and MUST NOT add a finalizer of its own. Only the provider controller holds the deletion, until its cleanup is done.

#### Scenario: Service is turned off
- **WHEN** a ready `ObjectStore` is deleted
- **THEN** the request is accepted, and the `ObjectStore` is gone once no finalizer remains

### Requirement: Every project is covered
The system SHALL keep `Ready` up to date for the `ObjectStore` of every ready project, including projects created while the service is running. A project that can't be reached MUST NOT stop the others from being updated.

#### Scenario: Project is created later
- **WHEN** a project becomes ready while the service is running and gets an `ObjectStore`
- **THEN** the `ObjectStore` gets a `Ready` condition without a restart

#### Scenario: One project is unreachable
- **WHEN** project `a` can't be reached and the provider reports on the `ObjectStore` of project `b`
- **THEN** `Ready` is updated in `b`

### Requirement: Creation doesn't wait for a connection to the project
The system SHALL handle requests to create or update an `ObjectStore` even when it hasn't connected to that project yet.

#### Scenario: Service is turned on in a new project
- **WHEN** a project was just created and an `ObjectStore` is created in it before the service has connected to it
- **THEN** the request is handled the same way as in any other project

### Requirement: Listing shows class and readiness
The system SHALL show the class, the `Ready` status and the age of an `ObjectStore` in the standard table output.

#### Scenario: Staff list object stores
- **WHEN** a staff user lists `ObjectStore`s in a project with `kubectl get objectstores`
- **THEN** the output has columns for the class, readiness and the age

### Requirement: Object store is a project type
The system SHALL declare `ObjectStore` as visible in the project context, so that the service catalog and controllers can find it there.

#### Scenario: Discovery metadata
- **WHEN** the resource definition is installed
- **THEN** its `discovery.miloapis.com/parent-contexts` annotation is `Project`
