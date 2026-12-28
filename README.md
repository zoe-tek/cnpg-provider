# cnpg-provider

An experimental Crossplane v2 provider and companion Configuration for CloudNativePG.
Use [PostgreSQLInstance](examples/orders.yaml) for a database with sizing, scheduled
backups and connection details, or [Cluster](examples/native.yaml) for direct access
to the CNPG spec. Both run against the Kubernetes cluster hosting the provider.

Read the [API contract and feature matrix](docs/api.md) before using this alpha.
The API groups under `zoe-tek.io` are provisional. No public OCI release is assumed.

## Build

Use Go 1.25+, Python 3.12, Helm, Docker, Make and the Crossplane v2 CLI.
The generated CRDs are checked in. Only run `make generate` to refresh them.

```sh
python3 -m pip install -r hack/requirements.txt
make test
make packages
crossplane xpkg push -f _output/provider-cnpg.xpkg registry.example.com/zoe-tek/provider-cnpg:v0.1.0
```

Replace the example registry in the push command and [install file](deploy/install.yaml).
The Configuration can be published separately or installed as two manifests below.

## Try on a disposable cluster

1. Install Crossplane v2 and CloudNativePG. The schema baseline is
   [CNPG 1.31.0](https://github.com/cloudnative-pg/cloudnative-pg/tree/v1.31.0/config/crd/bases).
   For plugin backups install [Barman Cloud 0.12.0](https://github.com/cloudnative-pg/plugin-barman-cloud/tree/v0.12.0)
   and its prerequisites. Confirm those CRDs are served before using them.
2. Review the cluster-wide privileges in `deploy/install.yaml`. Adapt the
   service account namespace if Crossplane runs outside crossplane-system.
   Grant access to these APIs only to trusted administrators. Native specs
   can select images, run bootstrap SQL and reference namespace Secrets.
3. Install the provider and functions. Skip the functions manifest if both
   functions already exist under the same names.

```sh
kubectl apply -f deploy/install.yaml
kubectl apply -f deploy/functions.yaml
kubectl wait --for=condition=Healthy provider.pkg.crossplane.io/provider-cnpg --timeout=5m
kubectl apply -f configuration/definition.yaml
kubectl wait --for=condition=Established xrd/postgresqlinstances.database.cnpg.zoe-tek.io --timeout=2m
kubectl apply -f configuration/composition.yaml
kubectl create namespace ecommerce
kubectl apply -f examples/native.yaml
kubectl get clusters.postgresql.cnpg.io -n ecommerce
kubectl describe secret inventory-connection -n ecommerce
```

For the composite example, supply a ClusterImageCatalog named `postgresql` with
major 17, a default storage class, three schedulable zones, a private bucket
prefix and an `orders-s3` Secret with `username` and `password` keys. Replace the
example destination. For a small test set multiAZ to false and retention to 0.

```sh
kubectl apply -f examples/orders.yaml
kubectl get postgresqlinstances.database.cnpg.zoe-tek.io -n ecommerce
kubectl get scheduledbackups.postgresql.cnpg.io,backups.postgresql.cnpg.io -n ecommerce
kubectl describe secret orders-credentials -n ecommerce
```

Verify a completed backup and an independent restore before relying on this setup.
Cluster readiness alone does not establish recoverability. The default deletion
policy leaves native data resources behind. See [lifecycle](docs/api.md#lifecycle).

## Development

The Go tests exercise ownership and Secret publication using a fake client.
The Python tests use Helm as a local Sprig renderer and check the results against
generated schemas. They do not run Kubernetes admission, CEL, the Crossplane
function protocol or a live database. CI also builds the runtime container.
Upstream CRD descriptions and schemas are derived from the Apache-2.0 licensed
CNPG and Barman sources linked above.
