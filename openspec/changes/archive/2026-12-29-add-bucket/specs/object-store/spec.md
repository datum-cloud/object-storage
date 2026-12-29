# Spec Delta

## ADDED Requirements

### Requirement: Object store is kept while the project has buckets
The system SHALL refuse to delete an `ObjectStore` while its project has a `Bucket` in any namespace, including one that is being deleted. The message MUST say to delete the buckets first.

#### Scenario: Project has a bucket
- **WHEN** an `ObjectStore` is deleted and its project has a bucket
- **THEN** the request is rejected with a message saying to delete the buckets first, and the `ObjectStore` isn't marked for deletion

#### Scenario: Last bucket is still being deleted
- **WHEN** an `ObjectStore` is deleted and the project's only bucket is being deleted
- **THEN** the request is rejected

#### Scenario: Project has no buckets
- **WHEN** an `ObjectStore` is deleted and its project has no buckets
- **THEN** the request is accepted

#### Scenario: Another project has buckets
- **WHEN** the `ObjectStore` of project `a` is deleted, `a` has no buckets and project `b` has one
- **THEN** the request is accepted

#### Scenario: Buckets can't be read
- **WHEN** an `ObjectStore` is deleted and the system can't find out whether the project has buckets
- **THEN** the request is rejected with an internal error

#### Scenario: Object store is already being deleted
- **WHEN** an `ObjectStore` that is already being deleted is deleted again
- **THEN** the request is accepted

### Requirement: Deleting the project isn't blocked by buckets
The system SHALL accept deleting an `ObjectStore` when its project is being deleted, whatever buckets the project has. Only the project's own record in the platform decides this, and nothing inside the project can.

#### Scenario: Project with buckets is deleted
- **WHEN** a project that has buckets is being deleted and its `ObjectStore` is deleted
- **THEN** the request is accepted

#### Scenario: Project can't be read
- **WHEN** an `ObjectStore` is deleted and the system can't read the project's record
- **THEN** the request is rejected with an internal error

### Requirement: Only the provider holds an accepted deletion
The system SHALL NOT add a finalizer of its own to an `ObjectStore`. Once a deletion is accepted, only the provider controller holds it, until its cleanup is done.

#### Scenario: Deletion is accepted
- **WHEN** a ready `ObjectStore` in a project without buckets is deleted
- **THEN** it is gone once no provider finalizer remains

## REMOVED Requirements

### Requirement: Deletion is never blocked by the service
**Reason**: Deleting the `ObjectStore` erases the project's data, and projects can now have buckets. A mistake in the service catalog could delete every project's data.
**Migration**: Delete the project's buckets before the `ObjectStore`, or delete the project. The rule that the service adds no finalizer is kept in "Only the provider holds an accepted deletion".
