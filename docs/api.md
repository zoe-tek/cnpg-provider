# v1alpha1 API and feature matrix

The versioned [XRD](../configuration/definition.yaml) and [generated CRDs](../package/crds)
are the machine-readable contracts. The table distinguishes the current implementation
from the proposed RDS roadmap.

| Feature | Current interface | Scope |
|---|---|---|
| RDS-style database | database.cnpg.zoe-tek.io/v1alpha1 PostgreSQLInstance | Namespaced XR |
| Instance classes | x-small, small, medium, large, x-large | 500m/2Gi, 2/8Gi, 4/16Gi, 8/32Gi, 16/64Gi with static PostgreSQL tuning |
| HA | multiAZ, instanceCount | Required zone anti-affinity with three instances by default for HA, otherwise one |
| Physical replication, PITR, import | cnpg.cluster.replica, externalClusters, bootstrap | Native creation and recovery rules |
| Data, WAL and tablespaces | allocatedStorage, walStorage, storageType, walStorageClass, cnpg.cluster.tablespaces | GiB, defaults 20 and 5, storage class names |
| Engine and bootstrap | engineVersion, imageCatalogRefName, dbName, masterUsername, postInitTemplateSQL | Required integer major and owner, catalog postgresql, database app |
| Tuning | min_wal_size (MB), max_wal_size and max_slot_wal_keep_size (GB) | Native postgresql.parameters overrides preset keys |
| S3 backup | backupRetentionPeriod, destinationPath, endpointURL, backup.credentialsSecret, backup.endpointCA | Default seven days, dedicated s3:// prefix required when positive |
| Scheduling | backup.schedule, immediate, suspend | Six-field cron, daily at 01:00 by default, flags false |
| Application Secret | spec.writeConnectionSecretToRef.name | Optional, local namespace only |
| Users, databases, extensions | DatabaseRole, Database, cluster.managed | Native fields |
| PgBouncer, logical replication | Pooler, Publication, Subscription | Native fields |
| TLS, metrics, services, probes, scheduling | cnpg.cluster | Native fields, external integrations must be installed separately |
| Backup on demand and snapshots | Backup, ScheduledBackup | Native method and plugin configuration, CSI support depends on environment |
| Remote targets, ProviderConfig, selectors, adoption, standard managementPolicies | Planned | Current controller uses local service account and exact names |
| Profiles, secret generation for additional roles, scheduled rotation, deletion protection, final backups | Planned | No lifecycle guarantees for these features |
| Maintenance orchestration, autoscaling, performance dashboards, storage encryption verification | Planned | No RDS-equivalent automation yet |

## Direct managed resources

Use group `postgresql.cnpg.zoe-tek.io/v1alpha1`. Each managed object targets a
native object of the same name, namespace and kind. Use fully qualified resource
names with kubectl. The controller wraps the upstream spec as `spec.forProvider`
and reports observed status under `status.atProvider` plus Ready and Synced.
It uses a 30-second polling interval and server-side apply. Field conflicts surface
as errors. The pause annotation is `crossplane.io/paused: "true"`.

| Kinds | Readiness |
|---|---|
| Cluster | CNPG Ready condition and requested Secret published |
| Backup | completed phase |
| ScheduledBackup | Accepted without a reported scheduling error |
| Database, DatabaseRole, Publication, Subscription | Applied status for the observed generation |
| Pooler | Reported instance count equals desired count |
| ImageCatalog, ClusterImageCatalog, ObjectStore | Object observed after creation |
| FailoverQuorum | Observe only, use an empty spec |

ClusterImageCatalog is cluster-scoped. ObjectStore uses barmancloud.cnpg.io/v1.
The rest use postgresql.cnpg.io/v1. Use `spec.mode: Observe` with a schema-valid
forProvider to inspect an existing object without writing it. Manage is the default.
The mode is immutable. No automatic takeover of existing resources is performed.

## Composite overrides

Under `spec.parameters`, the Composition applies class presets, explicit RDS fields,
then merges `cnpg.cluster`, `cnpg.objectStore` and `cnpg.scheduledBackup` by map key.
Arrays replace defaults. An explicit bootstrap replaces initdb. imageName replaces
the generated imageCatalogRef. With positive retention the composition owns the
Barman WAL archiver. An additional WAL archiver is rejected. Use a direct native
resource for independent archiving policies.

Use `cnpg.resources[]` with kind, name suffix and native spec. Each child gets
`<instance>-<suffix>` and a stable identity by kind and suffix. The composition
injects the local cluster name for cluster-bound children. Reserved generated names
are `<instance>-barman` and `<instance>-plugin-backup`. Keep names short enough for
CNPG and service suffixes. Children reconcile concurrently and may retry while
the operator or their dependencies become available.

The published Secret maps CNPG's controlled `<name>-app` Secret to username,
password, endpoint, port, dbName, host, dbname, readerEndpoint and optional uri
and jdbc-uri. Source changes are copied on reconciliation. Use a distinct output
name. Omit publication for bootstrap modes without a CNPG-managed application
Secret. Never use the same destination as Kyverno. The composite reports
clusterName, endpoint, dbInstanceStatus, currentPrimary, readyInstances and
lastSuccessfulBackup when available.

## Lifecycle

Default `spec.deletionPolicy: Orphan` retains native objects, except composed
ScheduledBackup objects which use Delete to stop scheduling when removed.
CNPG backupOwnerReference defaults to self, so deleting a schedule can garbage
collect its owned Backup CRs. Review retention and external archives first.
Zero retention omits the generated schedule, plugin and ObjectStore. It does
not request deletion of archived data. Removing the plugin also stops that
WAL archive. Use backup.suspend to pause only scheduled base backups.

Orphaned objects keep their ownership annotation. Reusing the same name, including
re-enabling an orphaned store, will encounter an ownership conflict. Plan a manual
migration or choose a fresh name. Published Secrets follow their managed resource
via Kubernetes garbage collection. Delete explicitly requests removal of owned
native resources, without a final backup. Never change ownership annotations
or enable Delete without verifying the target and testing recovery.

For existing installations inventory native resource names and current owners,
test with Observe, stage a separate database and verify restore plus application
connections. Retire the old Secret writer and backup generator only after cutover.
This API does not automatically migrate legacy claims or existing clusters.
