# FGA Topology Operator

A Kubernetes operator that creates and keeps the initial state a backend needs
on an existing [OpenFGA](https://openfga.dev) server: a **store**, the exact
**authorization model versions** the backend was written against, and its
**bootstrap tuples** (administrators, groups, validators). You declare that
state as custom resources in Git; the operator reconciles it continuously,
publishes the store and model IDs in ConfigMaps, and reports standard
readiness conditions that GitOps tools and `kubectl wait` understand.

API group: `openfga.kraftr.io/v1alpha1`. Kinds: `FGAServer`, `FGAStore`,
`FGAModel`, `FGATupleSet`.

## Why

A backend protected by OpenFGA cannot serve a request until its store, its
model and its bootstrap tuples exist. Creating them by hand or with Helm hook
scripts has four failures:

- **No ongoing correction.** A script runs once; a deleted bootstrap tuple or
  an overwritten model is never restored.
- **No readable status.** A GitOps tool cannot hold the backend until the
  store, model and tuples exist and match Git.
- **Unstable identity.** OpenFGA allows several stores with the same name. A
  script that re-runs after a failure or a restore can create a second, empty
  store and point the backend at it.
- **Model drift between versions.** A backend that reads "the latest model"
  sees every model write at once, including pods of the previous version.

The operator replaces these scripts with declared objects. It keeps a stable
store ID in Git, publishes one exact model ID per model version, and deletes
only the tuples you removed from Git.

## What it does not do

- Deploy, upgrade or configure OpenFGA servers. Use the
  [official Helm chart](https://github.com/openfga/helm-charts).
- Delete anything on the server when a custom resource is deleted. Stores,
  models and tuples stay (`Retain` only).
- Manage runtime tuples written by applications, conditional tuples, or
  modular models (`fga.mod`).
- Isolate namespaces that share an OpenFGA server, or share a store between
  namespaces. See [docs/security.md](docs/security.md).
- Order the backend's startup or restart its pods. It publishes conditions and
  ConfigMaps; your GitOps layout decides how to use them.
- Support engines other than OpenFGA.

## Support matrix

| Component | Supported |
| --- | --- |
| Kubernetes | 1.30 or later |
| OpenFGA server | v1.10.0 or later, with `max-tuples-per-write` at 100 or more (the default) |
| GitOps | Flux, Argo CD, or plain `kubectl` |

## Install

With Helm (the CRDs are part of the chart, so `helm upgrade` updates them):

```sh
helm install fga-topology-operator oci://ghcr.io/kraftr-tech/charts/fga-topology-operator \
  --version <version> --namespace fga-topology-operator-system --create-namespace
```

Or with the YAML bundle attached to each release:

```sh
kubectl apply -f https://github.com/kraftr-tech/fga-topology-operator/releases/download/<tag>/install.yaml
```

The operator runs once per cluster and serves every namespace. Namespace
admins and editors get access to the four kinds through the aggregated
ClusterRoles `openfga-edit` and `openfga-view`.

To try it locally on kind, with an OpenFGA server and every example below,
follow [docs/getting-started-kind.md](docs/getting-started-kind.md).

## Quick start

The objects below give the namespace `shop` a store, model v1 and two
administrators on an OpenFGA server that requires a preshared key. The same
files are in [config/samples](config/samples).

```yaml
apiVersion: openfga.kraftr.io/v1alpha1
kind: FGAServer
metadata: {name: openfga, namespace: shop}
spec:
  endpoint: http://openfga.openfga.svc.cluster.local:8080
  auth:
    presharedKey:
      secretRef: {name: openfga-preshared-key, key: key}
---
apiVersion: openfga.kraftr.io/v1alpha1
kind: FGAStore
metadata: {name: shop, namespace: shop}
spec:
  serverRef: {name: openfga}
  name: shop
  publishConnection:
    configMap: {name: shop-fga}
---
apiVersion: openfga.kraftr.io/v1alpha1
kind: FGAModel
metadata: {name: shop-v1, namespace: shop}
spec:
  storeRef: {name: shop}
  publishConnection:
    configMap: {name: shop-fga-v1}
  dsl: |
    model
      schema 1.1
    type user
    type api
      relations
        define admin: [user]
        define viewer: [user, user:*] or admin
---
apiVersion: openfga.kraftr.io/v1alpha1
kind: FGATupleSet
metadata: {name: shop-admins, namespace: shop}
spec:
  modelRef: {name: shop-v1}
  tuples:
  - {user: "user:alice@example.com", relation: admin, object: "api:shop"}
  - {user: "user:bob@example.com", relation: admin, object: "api:shop"}
```

```sh
kubectl -n shop create secret generic openfga-preshared-key --from-literal=key=<key>
kubectl apply -f shop-authz.yaml
kubectl -n shop wait --for=condition=Ready fgastore/shop fgamodel/shop-v1 fgatupleset/shop-admins --timeout=2m
kubectl get openfga -n shop
```

The operator creates the store and reports its ID in the `StoreIdNotPinned`
condition. **Copy that ID into `spec.storeId` and commit it**: a rebuilt
cluster then adopts the same store instead of creating a new one.

```sh
kubectl -n shop get fgastore shop -o jsonpath='{.status.storeId}'
```

## Consumer contract

Each `FGAModel` publishes a ConfigMap with three keys; each `FGAStore`
publishes the first two:

| Key | Value |
| --- | --- |
| `FGA_API_URL` | `spec.clientEndpoint` of the `FGAServer`, or its `endpoint` |
| `FGA_STORE_ID` | the store ID |
| `FGA_MODEL_ID` | the ID of this model version (`FGAModel` only) |

The backend reads them from the ConfigMap of the model version it was written
for, and pins `FGA_MODEL_ID` in every OpenFGA call:

```yaml
envFrom:
- configMapRef:
    name: shop-fga-v1
```

Apply the custom resources in a GitOps unit that the backend's unit depends
on, so the backend starts only once they are `Ready`. The
[consumer guide](docs/consumer-guide.md) shows the Flux, Argo CD and `kubectl`
layouts, model upgrades and tuple revocation.

## Uninstall

```sh
helm uninstall fga-topology-operator -n fga-topology-operator-system
# or: kubectl delete -f install.yaml
```

Nothing is removed from the OpenFGA servers: stores, models and tuples stay.
Helm leaves the CRDs and every custom resource in place unless you delete the
CRDs yourself, which also deletes the custom resources and their ConfigMaps.

## Documentation

- [Getting started on kind](docs/getting-started-kind.md): a local cluster with
  OpenFGA, the operator and every user journey, step by step.
- [Consumer guide](docs/consumer-guide.md): layouts, upgrades, revocation,
  more than 50 tuples, business rules.
- [Operations guide](docs/operations.md): conditions and actions, pinning,
  restore, cleanup, metrics and alerts.
- [Security model](docs/security.md).
- [API reference](docs/api-reference.md).
- [Design document](docs/designs/fga-topology-operator.md).

## Related projects

Audited on 2026-12-07. None of them publishes the store and model IDs to a
ConfigMap per model version, and none covers stable store identity, readiness
conditions and Git-driven tuple deletion together.

| Project | Differences |
| --- | --- |
| [ZEISS/openfga-operator](https://github.com/ZEISS/openfga-operator) | Stores and models; no tuples; injects IDs into Deployments through annotations; a `Phase` field instead of conditions. |
| [nico151999/openfga-operator](https://github.com/nico151999/openfga-operator) | Fork of the ZEISS operator that adds tuples and conditions; no ConfigMap publication. |
| [3schwartz/fga-operator](https://github.com/3schwartz/fga-operator) | Stores and models; writes the model ID into labelled Deployments; no tuples; a `State` field. |
| [Sathiyaraman-M/OpenFGA-Operator](https://github.com/Sathiyaraman-M/OpenFGA-Operator) | C# (KubeOps); stores, models and tuples; no ConfigMap publication. |
| [canonical/openfga-operator](https://github.com/canonical/openfga-operator) | A Juju charm that deploys the server itself. |

## Development

Tool versions are pinned in [mise.toml](mise.toml) and tasks are in
[Taskfile.yml](Taskfile.yml):

```sh
mise install          # Go, task, kubebuilder, controller-gen, kind, helm, ...
mise exec -- task --list
mise exec -- task test coverage lint
mise exec -- task test-e2e   # kind cluster, OpenFGA v1.10.0, CUJ 1 to 5
```

After changing `api/` or `config/`, run `task check-clean` and commit the
regenerated files (CRDs, RBAC, chart, API reference).

## License

Copyright 2026 The FGA Topology Operator Authors. Licensed under the
[Apache License, Version 2.0](LICENSE).
