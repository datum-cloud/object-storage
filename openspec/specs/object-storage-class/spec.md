# object-storage-class Specification

## Purpose

Lets platform operators register a storage provider with the Object Storage service, choose which one new projects use by default, and see whether the provider is ready, without the service holding provider-specific fields.

## Requirements

### Requirement: Class identifies a provider and its configuration
The system SHALL provide a cluster-scoped `ObjectStorageClass` resource in `objectstorage.datumapis.com/v1alpha1`. It MUST require a non-empty `spec.provider` and a `spec.parametersRef` with non-empty `group`, `kind` and `name`.

#### Scenario: Complete class is accepted
- **WHEN** an operator creates a class with `provider` and a `parametersRef` that has `group`, `kind` and `name`
- **THEN** the class is created

#### Scenario: Missing spec is rejected
- **WHEN** an operator creates a class with no `spec`
- **THEN** the request is rejected with an error that names `spec`

#### Scenario: Missing or empty provider is rejected
- **WHEN** an operator creates a class whose `spec.provider` is missing or empty
- **THEN** the request is rejected with an error that names `spec.provider`

#### Scenario: Incomplete parameters reference is rejected
- **WHEN** an operator creates a class whose `spec.parametersRef` is missing, or lacks a non-empty `group`, `kind` or `name`
- **THEN** the request is rejected with an error that names the missing field

### Requirement: Referenced configuration is not checked at admission
The system SHALL accept a class whether or not the resource in `spec.parametersRef` exists. Reporting a missing or invalid configuration is left to the provider controller, through `ProviderReady`.

#### Scenario: Configuration doesn't exist yet
- **WHEN** an operator creates a class whose `parametersRef` names a resource that doesn't exist
- **THEN** the class is created

### Requirement: Provider and configuration reference are immutable
The system SHALL reject any update that changes `spec.provider` or `spec.parametersRef`. `spec.default`, labels, annotations, finalizers and status MUST remain editable.

#### Scenario: Changing the provider is rejected
- **WHEN** an operator changes `spec.provider` on an existing class
- **THEN** the request is rejected with a message saying the field is immutable and to create a new class instead

#### Scenario: Changing the parameters reference is rejected
- **WHEN** an operator changes any field of `spec.parametersRef` on an existing class
- **THEN** the request is rejected with a message saying the field is immutable and to create a new class instead

#### Scenario: Changing other fields is allowed
- **WHEN** an operator changes `spec.default` from `true` to `false`, or adds an annotation
- **THEN** the update is accepted

### Requirement: Each configuration belongs to one class
The system SHALL reject creating a class whose `spec.parametersRef` has the same `group`, `kind` and `name` as an existing class, whatever its `provider`. The message MUST name the existing class.

#### Scenario: Duplicate reference is rejected
- **WHEN** class `a` exists and an operator creates class `b` with the same `parametersRef`
- **THEN** the request is rejected with a message that names `a`

#### Scenario: Different provider, same reference
- **WHEN** class `a` exists and an operator creates class `b` with a different `provider` and the same `parametersRef`
- **THEN** the request is rejected with a message that names `a`

#### Scenario: Different reference is accepted
- **WHEN** class `a` exists and an operator creates class `b` whose `parametersRef` differs in `group`, `kind` or `name`
- **THEN** class `b` is created

### Requirement: Default class is marked by a field
The system SHALL treat a class as the default only when `spec.default` is `true`. When the field is omitted, the system MUST store it as `false`.

#### Scenario: Field is omitted
- **WHEN** an operator creates a class without `spec.default`
- **THEN** the class is created with `spec.default` set to `false` and is not the default

#### Scenario: Value is not a boolean
- **WHEN** an operator creates a class with `spec.default` set to the text `"yes"`
- **THEN** the request is rejected

### Requirement: Only one class can become the default
The system SHALL reject a create or update that makes a class the default while another class is already the default. The message MUST name the current default and say to set its `spec.default` to `false` first.

#### Scenario: First default is accepted
- **WHEN** no class is the default and an operator creates a class with `spec.default: true`
- **THEN** the class is created as the default

#### Scenario: Creating a second default is rejected
- **WHEN** class `a` is the default and an operator creates class `b` with `spec.default: true`
- **THEN** the request is rejected with a message that names `a`

#### Scenario: Promoting a second class is rejected
- **WHEN** class `a` is the default and an operator sets `spec.default: true` on existing class `b`
- **THEN** the request is rejected with a message that names `a`

#### Scenario: Default can be switched
- **WHEN** class `a` is the default, and an operator sets it to `false` and immediately sets class `b` to `true`
- **THEN** both updates are accepted and `b` is the only default

### Requirement: Checks against other classes fail closed
The system SHALL reject a request that needs to be compared with other classes when those classes can't be read.

#### Scenario: Existing classes can't be read
- **WHEN** an operator creates a class, or makes one the default, and the existing classes can't be read
- **THEN** the request is rejected with an internal error

### Requirement: Existing defaults stay editable
The system SHALL check for another default only when a class becomes the default. An update to a class that was already the default MUST NOT be rejected because another default exists.

#### Scenario: Updating the current default
- **WHEN** an operator adds an annotation to the default class
- **THEN** the update is accepted

#### Scenario: Recovering from two defaults
- **WHEN** two classes are both the default and an operator sets one of them to `false`
- **THEN** the update is accepted and one default remains

### Requirement: Having no default is allowed
The system SHALL allow the default class to stop being the default, or to be deleted when no project uses it, without another class taking its place.

#### Scenario: Removing the only default
- **WHEN** an operator sets `spec.default` to `false` on the only default class
- **THEN** the update is accepted and no class is the default

#### Scenario: Deleting an unused default
- **WHEN** an operator deletes the only default class and no project uses it
- **THEN** the class is deleted and no class is the default

### Requirement: Class in use can't be deleted
The system SHALL reject deleting a class while the `ObjectStore` of any project refers to it, including one that is being deleted. The message MUST name a project that uses the class. A rejected deletion MUST leave the class unchanged and usable.

#### Scenario: Class is used by a project
- **WHEN** the `ObjectStore` of project `a` uses a class and an operator deletes that class
- **THEN** the request is rejected with a message that names `a`, and the class isn't marked for deletion

#### Scenario: Object store is still being removed
- **WHEN** the only `ObjectStore` that uses a class is being deleted but the provider is still cleaning up, and an operator deletes the class
- **THEN** the request is rejected

#### Scenario: Class isn't used
- **WHEN** no `ObjectStore` uses a class and an operator deletes it
- **THEN** the class is deleted

#### Scenario: Project isn't ready
- **WHEN** a project isn't ready, its `ObjectStore` uses a class, and an operator deletes that class
- **THEN** the request is rejected

### Requirement: Uncertain deletions are refused
The system SHALL reject deleting a class when it can't check every project, and the message MUST say so.

#### Scenario: Project can't be read
- **WHEN** an operator deletes a class, no checked project uses it, and one project can't be read
- **THEN** the request is rejected with a message that names the project that couldn't be read

#### Scenario: Check takes too long
- **WHEN** an operator deletes a class and the check doesn't finish in time
- **THEN** the request is rejected and the class is unchanged

### Requirement: Provider reports its readiness
The system SHALL let the provider controller report through a `ProviderReady` status condition, which carries the generation it was evaluated for. The service itself MUST NOT write `ProviderReady`. The published API MUST define the condition types and the shared reasons.

#### Scenario: Provider reports ready
- **WHEN** a provider controller sets `ProviderReady` to `True` through the status subresource
- **THEN** the condition is stored, and `spec` and the `Ready` condition's ownership are unchanged

### Requirement: Ready follows the provider
The system SHALL set the `Ready` condition on every class. It MUST be `True` when `ProviderReady` is `True`, whatever generation `ProviderReady` was written for, and `False` otherwise. `Ready` MUST carry the class's generation at the time the system evaluated it.

#### Scenario: No provider has responded
- **WHEN** a class is created and has no `ProviderReady` condition
- **THEN** `Ready` is `False` with reason `Pending`

#### Scenario: Provider is ready
- **WHEN** the provider sets `ProviderReady` to `True`
- **THEN** `Ready` becomes `True` for the class's current generation

#### Scenario: Provider is not ready
- **WHEN** `ProviderReady` is `False` or `Unknown`
- **THEN** `Ready` is `False` with the reason and message from `ProviderReady`

#### Scenario: Default changes on a ready class
- **WHEN** a ready class has `spec.default` changed and the provider hasn't reported again
- **THEN** `Ready` stays `True` and carries the new generation

#### Scenario: Provider stops being ready
- **WHEN** `Ready` is `True` and the provider changes `ProviderReady` to `False`
- **THEN** `Ready` becomes `False` with the provider's reason and message

#### Scenario: Provider reports while Ready is being updated
- **WHEN** the provider changes `ProviderReady` while the system is updating `Ready`
- **THEN** the provider's change is kept and `Ready` ends up matching it

### Requirement: Default changes can be confirmed
The system SHALL make a change to `spec.default` start a new generation, so operators can confirm that the provider has seen it. The provider has seen the change when the `observedGeneration` of `ProviderReady` equals `metadata.generation`.

#### Scenario: Class stops being the default
- **WHEN** a ready class has `spec.default` changed from `true` to `false`
- **THEN** `ProviderReady` carries the older generation until the provider reports again, and then carries the new one

### Requirement: Default changes don't wait for the provider
The system SHALL apply a change to `spec.default` as soon as it's stored, whatever the class's conditions say.

#### Scenario: Provider is down during a switch
- **WHEN** class `a` is the default, its provider controller isn't running, and an operator sets `a` to `false` and then class `b` to `true`
- **THEN** both updates are accepted and `b` is the only default

### Requirement: On-call is paged when the default class isn't ready
The system SHALL raise a critical alert when the default class hasn't been ready for 5 minutes. A class counts as ready only while `Ready` is `True` for its current generation. The alert MUST name the class and link to a runbook.

#### Scenario: Provider never reports
- **WHEN** a default class has had `Ready` set to `False` with reason `Pending` for 5 minutes
- **THEN** the alert fires and names the class

#### Scenario: Provider reports a failure
- **WHEN** a ready default class changes to `Ready` `False` and stays that way for 5 minutes
- **THEN** the alert fires and names the class

#### Scenario: Ready is missing or out of date
- **WHEN** a default class has no `Ready` condition, or its status is for an older generation, for 5 minutes, even if the service's manager isn't running
- **THEN** the alert fires and names the class

#### Scenario: Class recovers in time
- **WHEN** a default class isn't ready for less than 5 minutes and then becomes ready
- **THEN** the alert doesn't fire

#### Scenario: Default is switched to a ready class
- **WHEN** a ready class becomes the default and its provider takes more than 5 minutes to report again
- **THEN** the alert doesn't fire

#### Scenario: Class isn't the default
- **WHEN** a class that isn't the default is not ready for 5 minutes
- **THEN** the alert doesn't fire

### Requirement: On-call is paged when no class is the default
The system SHALL raise a critical alert when an environment that has had a class in the last 30 days has had no default class for 5 minutes. The alert MUST link to a runbook.

#### Scenario: No class is marked as the default
- **WHEN** classes exist and none has been the default for 5 minutes
- **THEN** the alert fires

#### Scenario: Only class is deleted
- **WHEN** the only class is deleted and no other is added for 5 minutes
- **THEN** the alert fires

#### Scenario: Default is switched in time
- **WHEN** an operator switches the default and less than 5 minutes pass without one
- **THEN** the alert doesn't fire

#### Scenario: No class was ever added
- **WHEN** an environment has never had a class
- **THEN** the alert doesn't fire

#### Scenario: Metrics are missing
- **WHEN** the default class exists but the system that reports class metrics is down
- **THEN** the alert doesn't fire

#### Scenario: Another environment has a default
- **WHEN** one environment has no default class and another has one
- **THEN** the alert fires only for the environment without one

### Requirement: Listing shows provider, default and readiness
The system SHALL show each class's provider, whether it's the default, its `Ready` status and its age in the standard table output.

#### Scenario: Operator lists classes
- **WHEN** an operator lists classes with `kubectl get objectstorageclasses`
- **THEN** the output has columns for the provider, the default, readiness and the age

### Requirement: Class is a platform-only type
The system SHALL declare the class as visible only in the platform context, so API discovery can hide it in organization, project and user contexts.

#### Scenario: Discovery metadata
- **WHEN** the resource definition is installed
- **THEN** its `discovery.miloapis.com/parent-contexts` annotation is `Platform`
