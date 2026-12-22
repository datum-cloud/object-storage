# Spec Delta

## MODIFIED Requirements

### Requirement: Having no default is allowed
The system SHALL allow the default class to stop being the default, or to be deleted when no project uses it, without another class taking its place.

#### Scenario: Removing the only default
- **WHEN** an operator sets `spec.default` to `false` on the only default class
- **THEN** the update is accepted and no class is the default

#### Scenario: Deleting an unused default
- **WHEN** an operator deletes the only default class and no project uses it
- **THEN** the class is deleted and no class is the default

## ADDED Requirements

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
