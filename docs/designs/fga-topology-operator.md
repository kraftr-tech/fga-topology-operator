# FGA Topology Operator (`openfga.kraftr.io/v1alpha1`)

*   **Author:** Cedric Moulard
*   **Status:** Approved
*   **Date:** 2026-12-07

--------------------------------------------------------------------------------

## Overview

A Kubernetes operator, written in Go with Kubebuilder and controller-runtime,
that creates and keeps correct the initial state a backend needs on an existing
OpenFGA server: a store, the exact authorization model versions the backend was
written against, and a few dozen bootstrap tuples (administrators, groups,
validators). Teams declare this state as custom resources in Git and apply it
with their GitOps tool (Flux, Argo CD) or `kubectl apply`.

The operator runs once per cluster and serves every namespace. It connects to
OpenFGA servers that already exist; it never deploys or upgrades them. It hands
each backend the store ID and model ID through a ConfigMap, and reports
standard readiness conditions so the backend's own deployment tooling can wait
for them.

The project starts as an internal platform tool and is meant to become an open
source project. It supports OpenFGA only.

## The Problem

A backend that protects its API with OpenFGA cannot serve a single request until
three things exist on the OpenFGA server:

1.  a store;
2.  the authorization model the backend's code was written against;
3.  the bootstrap tuples that let someone administer the API. These are
    configuration, not runtime data: without them, no one can grant anything.

Today this state is created by hand or by ad-hoc scripts, typically Helm hook
Jobs running `curl` or the `fga` CLI. These approaches have four concrete
failures:

*   **No ongoing correction.** A script runs once. If a bootstrap tuple is
    deleted on the server, or the model is overwritten, nothing restores it.
*   **No readable status.** A GitOps tool cannot tell whether the store, model
    and tuples exist and match Git, so it cannot hold the backend until they do.
*   **Unstable identity.** OpenFGA allows several stores with the same name, so a
    backend cannot find its store by name. A script that re-runs after a failure
    or a cluster restore can create a second, empty store and point the backend
    at it, which silently loses every runtime tuple.
*   **Model drift between versions.** If the backend reads "the latest model of
    the store", every model write reaches running pods at once, including pods
    of the previous application version.

The operator replaces the scripts with declared objects that it reconciles
continuously, that keep a stable store identity in Git, and that publish an
exact model ID per version.

## Goals

*   **G1. Declarative bootstrap from Git.** From an empty OpenFGA server and one
    `FGAServer`, `FGAStore`, `FGAModel` and `FGATupleSet` in Git, one sync
    creates the store, publishes the model, writes the tuples and publishes the
    ConfigMaps. The only manual step is copying the new store ID into
    `FGAStore.spec.storeId`, which the operator asks for through the
    `StoreIdNotPinned` condition.
*   **G2. Rebuildable state.** After a cluster restore, a GitOps prune and
    re-create, or a lost `status`, re-syncing Git reaches the same store ID and
    the same model IDs. The operator never creates a second store, and never
    deletes a tuple it cannot prove it wrote.
*   **G3. Readiness consumers can wait on.** Every kind reports kstatus-compliant
    conditions (`Ready` with `observedGeneration`, `Reconciling`, `Stalled`).
    `Ready=True` means the current generation has converged on the server.
    `kubectl wait --for=condition=Ready`, Flux health checks and `dependsOn`,
    and Argo CD health checks work without custom scripts. A server outage is
    reported in a separate `ServerReachable` condition and does not turn an
    already converged object to `Ready=False`.
*   **G4. One exact model ID per version.** Each `FGAModel` is immutable and
    publishes its own ConfigMap with `FGA_API_URL`, `FGA_STORE_ID` and
    `FGA_MODEL_ID`. During an upgrade, pods of the old version keep the old
    model ID and pods of the new version read the new one.
*   **G5. Isolation between namespaces on a shared server object.** A store has
    exactly one owner `FGAStore` in the cluster, enforced by an `FGAStoreClaim`
    keyed on the server object and the store ID. A `ClusterFGAServer` is usable
    only from its `allowedNamespaces`, and adopting an existing store through it
    requires a claim pre-created by the cluster admin. The threat model states
    what this does not cover.
*   **G6. Safe deletion by default.** `FGAStore` and `FGATupleSet` default to
    `deletionPolicy: Retain`. `Delete` is refused at `kubectl apply` on a store
    the operator cannot prove it created. A tuple that existed on the server before the operator first
    wrote it is never deleted by the operator.
*   **G7. Validation without webhooks.** Schema rules use CEL in the CRDs.
    Business rules on tuples (for example lowercase identifiers) are written by
    the cluster admin as a `ValidatingAdmissionPolicy`. Errors found only by the
    server appear as conditions with the server's message.
*   **G8. Stated support matrix.** Kubernetes 1.33 or later, OpenFGA server
    v1.10.0 or later with the default write limit of 100 tuples. An older
    server is detected and reported before any tuple is written.

## Non-Goals

*   Deploying, upgrading or configuring OpenFGA servers. The official Helm chart
    covers this.
*   Ordering the backend's startup, or restarting its pods when a model changes.
    The operator publishes the conditions and ConfigMaps; the consumer's GitOps
    layout and Deployment decide how to use them.
*   Network topology between the operator and the servers (network policies,
    firewalls). This is the installer's concern.
*   Protecting an OpenFGA server from callers that can reach it. A tenant can
    point a namespaced `FGAServer` at any URL the operator can reach; the target
    server's authentication and the network must refuse it.
*   Isolation against anyone who holds a preshared key of an OpenFGA server.
*   Sharing a store between namespaces. A store is used only in the namespace of
    its owner `FGAStore`.
*   Runtime tuples written by applications.
*   Checking a new model against existing tuples. The operator relies on the
    server's validation of the tuples it declares.
*   Modular models (`fga.mod`) and models read from a ConfigMap. v1 accepts
    inline DSL or JSON only.
*   An admin UI.
*   SpiceDB or any other engine, and any generic multi-engine API.

## Open Questions

None. The facts the design depends on were checked against the upstream
sources on 2026-12-07 (`openfga/openfga` at `main` `d6e52d4`, tags `v1.9.5` and
`v1.10.0`; `openfga/go-sdk` at `main` `31726ba`; `openfga/api` at `main`;
`grpc-ecosystem/grpc-gateway` `v2.27.1`). The results are listed under
"Verified upstream behaviour" below.

## Verified upstream behaviour

*   **V1. Conflict options in the Go SDK.** `openfga/go-sdk` supports
    `ClientWriteOptions.Conflict{OnDuplicateWrites, OnMissingDeletes}` since
    v0.7.3 (CHANGELOG, PR #229), with values `error` and `ignore`. In the
    default transaction mode (`Transaction` unset or `Disable: false`),
    `client.Write` sends one HTTP request holding all writes and deletes
    (`client/client.go`, `WriteExecute`). Consequence: the operator requires
    go-sdk v0.7.3 or later and never sets `Transaction.Disable`, which would
    split the request into non-atomic chunks of 1.
*   **V2. Older servers silently ignore the conflict options over HTTP.**
    OpenFGA v1.9.5 has no `on_duplicate`/`on_missing` field
    (`pkg/server/commands/write.go` has no reference to them; they appear in
    v1.10.0). Its HTTP gateway uses grpc-gateway's default marshaler
    (`cmd/run/run.go` sets no marshaler option), whose `UnmarshalOptions` has
    `DiscardUnknown: true` (grpc-gateway v2.27.1,
    `runtime/marshaler_registry.go`). So a v1.9.5 server accepts the request
    and drops the fields without error. Also, on v1.10.0 the `Write` handler
    resolves the store's model (`resolveTypesystem`) before reading the
    options, so a request to a store that does not exist fails the same way on
    both versions. Consequence: the version probe must target a real store
    with a model, and must use an option value that only v1.10+ rejects (see
    the `FGATupleSet` reconcile).
*   **V3. The same tuple cannot be in `deletes` and `writes` of one `Write`.**
    `validateNoDuplicatesAndCorrectSize` puts deletes and writes in one set
    keyed by user, relation and object, and returns `DuplicateTupleInWrite` on
    any repeat. Consequence: a condition change on a tuple needs two calls (a
    delete, then a write), as planned.
*   **V4. Write limit.** `DefaultMaxTuplesPerWrite = 100` in v1.9.5, v1.10.0
    and `main` (`pkg/server/config/config.go`). The limit applies to the
    number of distinct tuple keys across deletes and writes together, and is
    configurable per server (`--max-tuples-per-write`,
    `OPENFGA_MAX_TUPLES_PER_WRITE`); above it the server returns
    `ExceededEntityLimit`. Consequence: `maxItems: 50` fits the default; a
    server configured below 100 is reported with reason `WriteLimitExceeded`
    and the documentation states the requirement.
*   **V5. Models are stored and returned unchanged.**
    `WriteAuthorizationModelCommand` only fills `schema_version` when empty and
    assigns a new ID; it stores `schema_version`, `type_definitions` and
    `conditions` as sent. SQL backends store the whole model as one
    deterministically marshalled protobuf (`sqlcommon.WriteAuthorizationModel`)
    and read it back with `proto.Unmarshal`; the memory backend keeps the
    message itself. Consequence: a model read back from the server hashes the
    same as the compiled input, provided both sides go through the same
    `openfgav1` types. The operator therefore reads and writes models with
    `openfgav1` messages and `protojson` over HTTP, not with go-sdk's
    generated structs, which could drop a field the SDK does not model.

## Critical User Journeys (CUJs)

### CUJ 1: First install of a backend

*   **Given**: an OpenFGA v1.10+ server reachable from the operator; a
    namespace `shop`. Git holds two GitOps units for the application:
    *   `shop-authz`: an `FGAServer` (preshared key in a Secret), an `FGAStore`
        `shop` without `spec.storeId`, an `FGAModel` `shop-v1` publishing
        ConfigMap `shop-fga-v1`, an `FGATupleSet` `shop-admins` with
        `modelRef: shop-v1`;
    *   `shop-app`: the backend Deployment, reading `FGA_STORE_ID` and
        `FGA_MODEL_ID` from `shop-fga-v1` through `configMapKeyRef`. It
        depends on `shop-authz` (Flux `dependsOn` with health checks on the
        CRs, or an earlier Argo CD sync wave).
*   **When**: the GitOps tool syncs.
*   **Then**: `shop-authz` is applied first. The operator creates the store,
    publishes the model, writes the tuples and the ConfigMaps, and every CR
    reaches `Ready=True`. Only then does the GitOps tool apply `shop-app`, and
    the backend pods start with the store ID and model ID. `FGAStore` reports
    `StoreIdNotPinned` with the new ID; the author copies it into
    `spec.storeId` and commits.

### CUJ 2: Model upgrade with a rolling update

*   **Given**: CUJ 1 completed; backend v1 running on model ID `M1`.
*   **When**: one commit adds `FGAModel` `shop-v2` (ConfigMap `shop-fga-v2`)
    and changes `shop-admins.spec.modelRef` to `shop-v2` in `shop-authz`, and
    changes the Deployment image and its ConfigMap reference to `shop-fga-v2`
    in `shop-app`.
*   **Then**: the GitOps tool applies `shop-authz` and waits until
    `shop-v2` and `shop-admins` are `Ready`; then it applies `shop-app`. v2
    pods start with `M2`. v1 pods that restart during the rollout still read
    `shop-fga-v1` and `M1`. The bootstrap tuples are re-sent against `M2`; any
    tuple `M2` rejects puts `shop-admins` in `Ready=False`, reason
    `InvalidTuple`, and `shop-app` is not applied. `shop-v1` is removed in a
    later commit, after the rollout.

### CUJ 3: Cluster rebuilt from Git

*   **Given**: CUJ 1 completed with `spec.storeId` pinned and
    `deletionPolicy: Retain`; the cluster is lost and rebuilt; Git is
    re-synced. No `status` survives.
*   **When**: the operator reconciles.
*   **Then**: `FGAStore` adopts the pinned ID and re-creates its
    `FGAStoreClaim`. `FGAModel` finds its model on the server by hash and
    reuses `M1`. `FGATupleSet` finds every declared tuple already present,
    records them as observed (not owned) and reports `LedgerRebuilt`. No store,
    model or tuple is created or deleted. Known limit: an `FGAStore` with
    `deletionPolicy: Delete` is refused at admission after a rebuild, because
    nothing proves any more that the operator created its store; the sync of
    that object fails until `Delete` is removed from Git
    (`docs/operations.md`).

### CUJ 4: Tenant on a shared cluster server

*   **Given**: a `ClusterFGAServer` `shared` with
    `allowedNamespaces: [shop, billing]`; store `S` already exists on it.
*   **When**: `billing` creates an `FGAStore` with `spec.storeId: S`.
*   **Then**: the operator refuses the adoption (`Ready=False`, reason
    `AdoptionNotAllowed`) until the cluster admin creates an `FGAStoreClaim`
    for `shared` and `S` reserved for `billing`. If `shop` already owns `S`,
    `billing` gets `ClaimConflict`.

### CUJ 5: Teardown with the server down

*   **Given**: an `FGATupleSet` with `deletionPolicy: Delete`; the OpenFGA
    server is unreachable.
*   **When**: the namespace is deleted.
*   **Then**: the `FGATupleSet` finalizer waits and reports `Ready=False`,
    reason `RemoteCleanupBlocked`; the namespace stays `Terminating`. When the
    server comes back the tuples are deleted and the namespace goes away. If an
    admin sets `openfga.kraftr.io/skip-remote-cleanup: "true"`, the finalizer
    is removed at once and an Event records what was left on the server.

### CUJ 6: Namespace deleted with `Delete` policies

*   **Given**: namespace `preview-42` with an `FGAServer` whose preshared key is
    in Secret `fga`, an operator-created `FGAStore` and an `FGATupleSet`, both
    with `deletionPolicy: Delete`; the server is up.
*   **When**: the namespace is deleted; Kubernetes deletes every object in it at
    once, including Secret `fga`.
*   **Then**: Secret `fga` stays readable (in `Terminating`) because the
    operator holds a finalizer on it. The `FGATupleSet` deletes its owned
    tuples, then the `FGAStore` deletes the store and releases its claim, then
    the operator removes its finalizer from `fga`, and the namespace goes away.
    No admin action, and nothing is left on the server.

## Technical Plan (Architecture)

### Components

One controller-runtime manager runs five reconcilers. `FGAStoreClaim` has no
reconciler: it is a lock object that the store reconciler creates, binds and
releases.

```text
            ┌──────────────────────────── operator (1 Deployment, leader-elected) ───────────────────────────┐
            │                                                                                                 │
 Git ──►    │  ServerReconciler ──► StoreReconciler ──► ModelReconciler ──► TupleSetReconciler               │
 kube-API   │  (FGAServer +          │   │                 │                   │                              │
            │   ClusterFGAServer)    │   └─ FGAStoreClaim   │                   │                              │
            │        │               │      (create/bind/   │                   │                              │
            │        │               │       release)       │                   │                              │
            │        ▼               ▼                      ▼                   ▼                              │
            │   ┌────────────── internal/openfga.Client (narrow interface, go-sdk behind it) ──────────────┐   │
            │   └───────────────────────────────────────────┬───────────────────────────────────────────────┘   │
            └───────────────────────────────────────────────┼───────────────────────────────────────────────────┘
                                                            ▼  HTTP(S), auth: none | preshared key | OIDC client credentials
                                                     existing OpenFGA server(s) ≥ v1.10.0

 Published to the namespace:  ConfigMap (FGAStore)  : FGA_API_URL, FGA_STORE_ID
                              ConfigMap (FGAModel)  : FGA_API_URL, FGA_STORE_ID, FGA_MODEL_ID
```

Internal packages keep Kubernetes plumbing apart from the OpenFGA client:

*   `api/v1alpha1`: the six kinds, with CEL rules as kubebuilder markers.
*   `internal/controller`: one reconciler per kind (servers share one).
*   `internal/openfga`: a narrow `Client` interface used by the reconcilers, its
    go-sdk implementation, the version probe, and an in-memory fake for tests.
    No multi-engine abstraction.
*   `internal/model`: compiles DSL (`openfga/language` transformer) or JSON
    (`protojson.Unmarshal`) into an `openfgav1.AuthorizationModel`, and computes
    its hash.
*   `internal/claims`: claim naming, create, bind and release.
*   `internal/status`: kstatus condition helpers (`Ready`, `Reconciling`,
    `Stalled`, `ServerReachable`), built on `github.com/fluxcd/pkg/runtime` if
    its dependency weight is acceptable, otherwise written locally.
*   `internal/publish`: ConfigMap publication with server-side apply.

### Common behaviour of every kind

*   **Conditions.** `Ready` (with `observedGeneration`), `Reconciling`,
    `Stalled`, and `ServerReachable` on every kind except `FGAStoreClaim`.
    *   `Ready=True`: the current generation has converged on the server.
    *   `Reconciling=True`: work on the current generation is in progress or
        will be retried after a transient error.
    *   `Stalled=True`: a human must act (conflict, invalid input, refused
        adoption). The reason is the same as `Ready`'s.
    *   `ServerReachable=False`: the last call failed on transport or
        authentication. It does **not** set `Ready=False` when the current
        generation had already converged, so an OpenFGA outage does not block
        unrelated deploys that wait on `Ready`.
*   **Resync.** Every object is requeued at `--resync-interval` (default 5 min)
    to detect drift. Transient errors use controller-runtime's exponential
    backoff.
*   **Server-side effect first, then status.** Every call is idempotent or
    preceded by a read, so a crash between a call and the status write is
    repaired on the next pass.
*   **Credentials.** Secrets are read through the uncached `APIReader`, so the
    operator does not cache every Secret in the cluster. OpenFGA clients are
    cached per server object, keyed by its UID, `generation` and the Secret's
    `resourceVersion`.
*   **ConfigMap publication.** Opt-in through
    `spec.publishConnection.configMap.name`. Written with server-side apply
    (field manager `fga-topology-operator`), an `ownerReference` to the CR (so it is
    deleted with the CR, whatever the `deletionPolicy`) and the label
    `openfga.kraftr.io/managed-by: fga-topology-operator`. The ConfigMap cache is
    restricted to that label. If a ConfigMap with that name exists without the
    CR's `ownerReference`, the operator does not touch it: `Ready=False`, reason
    `ConfigMapConflict`. A published ConfigMap is never emptied on error.
*   **Remote-cleanup finalizer.** Objects whose deletion needs the server
    (`FGAStore` and `FGATupleSet` with `deletionPolicy: Delete`) block until the
    server answers, reason `RemoteCleanupBlocked`. The annotation
    `openfga.kraftr.io/skip-remote-cleanup: "true"` removes the finalizer
    without the remote call and emits a Warning Event `RemoteCleanupSkipped`
    naming what was left on the server. Documentation: delete the CRs before
    uninstalling the operator; otherwise finalizers can only be removed by hand.
*   **Credential Secret protection.** Remote cleanup must still be possible when
    the Secrets it needs are deleted in the same prune or namespace deletion.
    While at least one object with an effective `Delete` (an `FGATupleSet` with
    `Delete`, or an `FGAStore` with `Delete` and `createdByOperator: true`)
    depends on a server, the operator adds the finalizer
    `openfga.kraftr.io/credentials-in-use` to that server's credential and CA
    Secrets. A deleted Secret then stays readable in `Terminating`. When the
    last such object has finished its cleanup, the operator removes the
    finalizer. The server reconciler computes the set: list the stores of the
    server (index `spec.serverRef`), then the tuple sets of those stores
    (index `status.storeRef`). Cost: the operator needs `patch` on Secrets
    cluster-wide, and if the operator is down a deleted Secret stays
    `Terminating` until it returns or someone removes the finalizer by hand.
*   **Dependency chain on deletion.** `FGAServer` waits for its `FGAStore`
    objects; `FGAStore` waits for its `FGAModel` and `FGATupleSet` objects. A
    tuple set therefore always finds its store, server and credentials when it
    cleans up, whatever order the deletions arrive in.

### `FGAServer` and `ClusterFGAServer`

A connection to an existing OpenFGA server. Both kinds share one Go spec type
and one reconciler.

```yaml
spec:
  endpoint: https://openfga.authz.svc:8080     # required; http or https
  clientEndpoint: https://openfga.example.com  # optional; published as FGA_API_URL, defaults to endpoint
  tls:
    caSecretRef: {name: openfga-ca, key: ca.crt}        # optional
  auth:                                                 # exactly one of:
    none: {}
    presharedKey: {secretRef: {name: fga, key: token}}
    clientCredentials:
      tokenIssuer: https://issuer.example.com
      audience: openfga
      clientId: operator
      clientSecretRef: {name: fga-oidc, key: secret}
      scopes: [ ]                                       # optional
  allowedNamespaces: [shop, billing]                    # ClusterFGAServer only; required
```

*   On `ClusterFGAServer`, every Secret reference carries a `namespace`
    (required). On `FGAServer` it is always the object's namespace.
*   CEL: `endpoint` and `clientEndpoint` are URLs with scheme `http` or `https`;
    exactly one auth method.
*   **Reconcile.** Build the client, then:
    1.  call `ListStores` with page size 1 to check reachability and
        authentication (`ServerReachable`, reason `Unauthenticated` on 401/403);
    2.  `Ready=True` when it passes for the current generation.

    The server version cannot be checked here: a probe needs an existing store
    with a model (V2). It runs in the `FGATupleSet` reconcile, the only place
    that depends on v1.10 features.
*   **Deletion.** The finalizer waits while any `FGAStore` references the
    server (field index on `spec.serverRef`), reason `ServerHasDependents`. No
    remote call.

### `FGAStore`

The owner of one OpenFGA store.

```yaml
spec:
  serverRef: {kind: FGAServer, name: openfga}   # or kind: ClusterFGAServer; immutable
  name: shop                                    # store name on the server; immutable
  storeId: 01HV...                              # optional; unset→set allowed, then immutable
  deletionPolicy: Retain                        # Retain (default) | Delete
  publishConnection: {configMap: {name: shop-fga}}
status:
  storeId: 01HV...
  createdByOperator: true
  claimName: 01hv....a1b2c3d4e5
  conditions: [...]
```

*   CEL: `serverRef` and `name` immutable; `storeId` follows
    `!has(oldSelf.storeId) || self.storeId == oldSelf.storeId`, and matches the
    ULID pattern `^[0-9A-HJKMNP-TV-Z]{26}$`.
*   **Reconcile:**
    1.  Resolve the server. With a `ClusterFGAServer`, the namespace must be in
        `allowedNamespaces`, else `NamespaceNotAllowed`.
    2.  Target ID = `spec.storeId`, else `status.storeId`.
    3.  **Target ID known.** `GetStore`; a 404 gives `StoreNotFound` (the
        operator never recreates a store for a known ID). Then take the claim
        (below). If `spec.storeId` differs from `status.storeId`, this is an
        adoption: `createdByOperator` becomes false.
    4.  **No target ID.** `ListStores` with the `name` filter, and compare names
        on the client side too. Any store with that name gives
        `StoreNameConflict`, listing the IDs found. Otherwise `CreateStore`,
        write `status.storeId` and `createdByOperator: true` at once, then take
        the claim. A crash between `CreateStore` and the status write leads, on
        the next pass, to `StoreNameConflict` naming the new store: the author
        pins it, and it is then treated as adopted (the safe direction, since
        `Delete` is refused on adopted stores).
    5.  If `spec.storeId` is empty, set condition `StoreIdNotPinned`
        (status True, Warning; does not affect `Ready`) with the ID to copy.
    6.  Fallback for clusters where the admission policy below is not
        installed: if `deletionPolicy: Delete` and `createdByOperator` is
        false, set `DeletePolicyIgnored` (Warning); deletion behaves as
        `Retain`.
    7.  Publish the ConfigMap (`FGA_API_URL`, `FGA_STORE_ID`). `Ready=True`.
*   **`Delete` refused at admission.** The default install ships a
    `ValidatingAdmissionPolicy` and its binding (no webhook) on `FGAStore`:
    *   on CREATE, deny when `spec.storeId` is set and `deletionPolicy` is
        `Delete` (an adoption);
    *   on UPDATE, deny when the new `deletionPolicy` is `Delete` and either
        `oldObject.status.createdByOperator` is not `true`, or `spec.storeId`
        is set to a value different from `oldObject.status.storeId` (an
        adoption of another store).
    *   Message: "deletionPolicy Delete is not allowed on a store the operator
        did not create; use Retain".
    *   Pinning the ID of a store the operator created (`spec.storeId` set to
        `status.storeId`) with `Delete` already in place is allowed.
    *   After a crash between `CreateStore` and the status write, or after a
        status loss, the store counts as adopted, so `Delete` is refused.
*   **Claim** (`internal/claims`):
    *   Name: `<lowercase store ID>.<first 10 hex chars of sha256(server key)>`,
        where the server key is `<kind>/<namespace>/<name>` of the server
        object (namespace empty for `ClusterFGAServer`).
    *   Create with `spec.owner = {namespace, name}` of the `FGAStore`.
        `AlreadyExists` means someone holds it: if `spec.owner` is this
        `FGAStore`, continue. If `spec.owner` is empty and
        `spec.reservedFor` equals this namespace, bind it (an update guarded by
        `resourceVersion`, so two binders cannot both win). Otherwise
        `ClaimConflict`, naming the owner.
    *   On a `ClusterFGAServer`, adopting an existing store (step 3 with
        `createdByOperator` false) requires a claim that already exists, owned by
        or reserved for this namespace; otherwise `AdoptionNotAllowed`. A claim
        is never created for an adoption on a `ClusterFGAServer`. On an
        `FGAServer`, adoption is free: the tenant already holds the credentials.
    *   The owner is recorded by namespace and name, not UID, so a GitOps prune
        and re-create of the same object takes its claim back.
*   **Deletion.** The finalizer waits while any `FGAModel` (field index on
    `spec.storeRef.name`) or `FGATupleSet` (field index on
    `status.storeRef`) references the store, reason `StoreHasDependents`. Then, if
    `deletionPolicy: Delete` and `createdByOperator`, `DeleteStore` (404
    accepted), subject to the remote-cleanup rule. Then release the claim:
    delete it, or clear `spec.owner` if it has `spec.reservedFor` (an admin
    reservation outlives its owner).

### `FGAModel`

One immutable model version.

```yaml
spec:                        # whole spec immutable (CEL: self == oldSelf)
  storeRef: {name: shop}     # an FGAStore in the same namespace
  dsl: |                     # exactly one of dsl | json (CEL)
    model
      schema 1.1
    type user
    ...
  publishConnection: {configMap: {name: shop-fga-v1}}
status:
  storeId: 01HV...
  modelId: 01HW...
  modelHash: sha256:...
  conditions: [...]
```

*   `dsl` and `json` are strings with `maxLength` 262144 (256 KiB), well under
    the etcd object limit.
*   **Reconcile:**
    1.  Wait for the `FGAStore` to be `Ready` (`StoreNotReady` otherwise).
    2.  Compile: DSL through `openfga/language`, JSON through
        `protojson.Unmarshal`. A compile error gives `InvalidModel` with the
        parser's message.
    3.  Hash: `proto.Marshal` with `Deterministic: true` on a message holding
        only `schema_version`, `type_definitions` and `conditions`, then
        SHA-256. Never hash `protojson` output, which varies between library
        versions.
    4.  If `status.modelId` is set and `status.modelHash` matches, check the ID
        still exists with `ReadAuthorizationModel` and stop.
    5.  Otherwise page through `ReadAuthorizationModels`, hash each, and reuse
        the ID of a match (Event `ModelReused`). If none matches,
        `WriteAuthorizationModel`; a server rejection gives `ModelRejected` with
        the server's message (Event `ModelPublished` on success, with the ID).
    6.  Publish the ConfigMap (`FGA_API_URL`, `FGA_STORE_ID`, `FGA_MODEL_ID`).
        `Ready=True`.
*   **Deletion.** No finalizer. The ConfigMap is removed by garbage collection
    through its `ownerReference`. The model stays on the server: OpenFGA has no
    delete API for models.

### `FGATupleSet`

Bootstrap tuples, written against one model version.

```yaml
spec:
  modelRef: {name: shop-v1}          # an FGAModel in the same namespace; mutable
  deletionPolicy: Retain             # Retain (default) | Delete
  tuples:                            # maxItems: 50
    - user: user:alice@example.com
      relation: admin
      object: api:shop
    - user: group:ops#member
      relation: validator
      object: api:shop
      condition:                     # optional
        name: in_office_hours
        context: {tz: Europe/Paris}
status:
  storeRef: shop                     # FGAStore name, kept for cleanup after the model is gone
  storeId: 01HV...
  modelId: 01HW...
  owned:    [{user, relation, object, conditionHash}]   # written by the operator
  observed: [{user, relation, object}]                  # existed before; never deleted
  conditions: [...]
```

*   **CEL:** `maxItems: 50`; `object` matches `^[^\s:#@]+:[^\s#@]+$`;
    `relation` matches `^[^\s:#@]+$`; `user` matches `type:id`, `type:*` or
    `type:id#relation`; no two entries with the same `user`, `relation` and
    `object`. Business rules (lowercase, allowed domains) are not here: the
    project ships an example `ValidatingAdmissionPolicy` instead.
*   **Why 50.** Every reconcile re-sends all declared tuples, so one `Write`
    holds up to 50 writes plus up to 50 deletes (the tuples removed since the
    last pass), within the server's default limit of 100 operations (V4). This
    keeps one atomic `Write` per reconcile. More than 50 bootstrap tuples are
    split across several `FGATupleSet` objects.
*   **Reconcile:**
    1.  Wait for the `FGAModel` to be `Ready` (`ModelNotReady` otherwise). The
        store comes from the model.
    2.  **Version probe**, once per server object (cached in the client
        factory, keyed by server UID, generation and Secret `resourceVersion`):
        send a `Write` to this store, pinned to the model's ID, with only
        `deletes` holding the tuple
        `fga-topology-operator-probe:probe#probe@fga-topology-operator-probe:probe`
        and `on_missing: "probe-unsupported-value"`.
        *   v1.10+: the server rejects the option before touching storage
            (`invalid on_missing option`, HTTP 400, code `validation_error`).
            The probe passes.
        *   Older: the option is dropped (V2) and the delete of a tuple that
            does not exist fails with `cannot delete a tuple which does not
            exist`. Nothing is changed on the server. `Ready=False`,
            `Stalled=True`, reason `UnsupportedServerVersion`.
        *   Any other answer (transport, 401/403, 5xx) is not a verdict: the
            probe is retried with backoff and `ServerReachable` is updated.
        The probe tuple uses a reserved type name that a model would have to
        declare on purpose; deletes are not validated against the model, so
        the request is well formed on every store.
    3.  **Overlap.** List the other `FGATupleSet` objects on the same store
        (field index on `status.storeId`). For a tuple declared by several,
        the oldest object (creation time, then namespace/name) owns it. The
        others skip it and report `TupleOwnershipConflict`, listing the
        tuples.
    4.  **Classify new tuples.** For each declared tuple in neither `owned` nor
        `observed`, `Read` it by its full key. If it exists, add it to
        `observed`; otherwise it will be written and added to `owned`. If
        `owned` and `observed` are both empty in status and at least one
        declared tuple already exists, report `LedgerRebuilt` (Warning): those
        tuples will not be deleted when removed from the list.
    5.  **Build one `Write`,** pinned to `authorization_model_id` = the model's
        `status.modelId`:
        *   `writes`: every declared tuple, with `on_duplicate: ignore`. The
            server validates each one against the model before applying
            `ignore`, so a `modelRef` change re-validates them all, and a tuple
            deleted on the server by hand is written again (drift healing).
        *   `deletes`: tuples in `owned` that are no longer declared, with
            `on_missing: ignore`. Tuples in `observed` that are no longer
            declared are only dropped from `observed`.
    6.  A server validation error gives `InvalidTuple` with the server's
        message; nothing is applied (the `Write` is atomic). An
        `ExceededEntityLimit` error gives `WriteLimitExceeded` (Stalled): the
        server's `max-tuples-per-write` is below 100 (V4).
    7.  **Condition change** on an owned tuple: `ignore` only skips identical
        tuples, so the operator first sends a `Write` deleting it, then the
        normal `Write` (V3). This is the one non-atomic case.
    8.  Update `owned`, `observed`, `modelId`. `Ready=True`. Event
        `TuplesApplied` with counts written and deleted.
*   **Deletion.** `Retain`: remove the finalizer, nothing on the server.
    `Delete`: one `Write` deleting every tuple in `owned` (`on_missing:
    ignore`), subject to the remote-cleanup rule. `observed` tuples are never
    deleted.

### `FGAStoreClaim`

Cluster-scoped lock: one per (server object, store ID).

```yaml
apiVersion: openfga.kraftr.io/v1alpha1
kind: FGAStoreClaim
metadata:
  name: 01hv....a1b2c3d4e5
spec:
  server: {kind: ClusterFGAServer, name: shared}   # namespace for FGAServer
  storeId: 01HV...
  owner: {namespace: shop, name: shop}             # empty when only reserved
  reservedFor: billing                             # optional; set by the cluster admin
```

*   Written only by the operator (create, bind, release) and by the cluster
    admin (reservations). The shipped aggregated roles give tenants no access.
*   CEL: `server` and `storeId` immutable; `owner`, once set, can only be
    cleared, not changed to another owner.
*   Deleting the CRD deletes every claim; the documentation says so.

### Security model

*   **What the operator guarantees.** Through one server object, a store has
    one owner namespace. Tenants cannot use a `ClusterFGAServer` outside
    `allowedNamespaces`, and cannot adopt an existing store through it without
    an admin reservation. Tenants never see `ClusterFGAServer` credentials: no
    Secret is published.
*   **What it does not guarantee.**
    *   A tenant can point a namespaced `FGAServer` at any URL the operator can
        reach, including another tenant's OpenFGA server. The operator does not
        filter endpoints. That server's authentication and the network must
        refuse the call. The documentation recommends authentication on every
        server reachable by the operator.
    *   Two server objects pointing at the same physical server have separate
        claims, so two owners are possible through them. Creating the second
        object requires valid credentials for that server.
    *   Anyone holding a preshared key can act on every store of that server.
    *   `StoreNameConflict` reveals that a store with that name exists on the
        server.
*   **Operator RBAC.** Cluster-wide: read the kinds, write their status and
    finalizers; create/update/delete `FGAStoreClaim`; create/update/delete
    ConfigMaps; get and patch Secrets (no list/watch; patch only to add and
    remove the `credentials-in-use` finalizer); create Events. Leader election in
    its own namespace.
*   **Shipped tenant roles.** Aggregated ClusterRoles `openfga-edit` and
    `openfga-view` (labels `rbac.authorization.k8s.io/aggregate-to-edit` and
    `-view`) cover `FGAServer`, `FGAStore`, `FGAModel`, `FGATupleSet`. Not
    `ClusterFGAServer`, not `FGAStoreClaim`.

### Observability

*   **Events:** `StoreCreated`, `StoreAdopted`, `ModelPublished` and
    `ModelReused` (with the ID), `TuplesApplied` (counts), `RemoteCleanupSkipped`,
    and one Warning Event per error reason.
*   **Printer columns:** `FGAStore`: store ID, Ready, age. `FGAModel`: store ID,
    model ID, Ready. `FGATupleSet`: model, owned count, Ready.
    `FGAStoreClaim`: store ID, owner, reserved for.
*   **Short names and category:** `fgasrv`, `cfgasrv`, `fgastore`, `fgamodel`,
    `fgatuples`, `fgaclaim`; all in `categories: [openfga]`.
*   **Metrics** (controller-runtime registry):
    `fga_topology_operator_requests_total{server, method, code}` and
    `fga_topology_operator_last_success_timestamp_seconds{kind, namespace, name}`.
    The documentation suggests an alert on `StoreNameConflict` and on a last
    success older than 3 × the resync interval.

### Versioning

*   `v1alpha1`, no conversion webhook. A shape change between alpha versions is
    a breaking change with a documented manual migration.
*   Kept stable from the first release: `FGAStore.spec.storeId`,
    `deletionPolicy` on both kinds, the ConfigMap keys, the claim naming rule.
*   Support: Kubernetes 1.33 or later (CEL features used: transition rules,
    `oldSelf`); OpenFGA server v1.10.0 or later, with `max-tuples-per-write`
    at 100 or more (the default).

## Alternatives Considered

### Approach: why an operator

#### Alternative A1: An idempotent CLI run as a Helm hook or Job

The `fga` CLI, or a small program that compares the model with the server
before writing, run as a pre-install/pre-upgrade hook.

*   **Pros**: ordering for free through hook semantics; no long-running
    component; little code.
*   **Cons**: runs once per deploy, so nothing corrects drift between deploys;
    no status a GitOps tool can read; no isolation between namespaces, since
    each Job carries its own credentials; Argo CD and Flux handle Helm hooks
    differently.
*   **Reason for Rejection**: Rejected by author: no continuous drift
    correction, no status readable by GitOps tools, no namespace isolation.

#### Alternative A2: The official OpenFGA Terraform provider, through a Terraform controller

*   **Pros**: store, model and tuple resources already exist, with plan and
    diff.
*   **Cons**: Terraform state to store, lock and protect; a second
    reconciliation engine in the cluster; namespace isolation depends on how
    the Terraform controller is set up, not on the resources.
*   **Reason for Rejection**: Rejected by author: Terraform state and weak
    namespace isolation.

#### Alternative A3: The backend bootstraps itself at startup

*   **Pros**: no ordering problem and no model-pickup problem for that backend;
    no extra component.
*   **Cons**: every backend needs write credentials on the store and its own
    copy of the bootstrap logic; concurrent replicas race on the first start
    (two stores, duplicate models) unless they coordinate; nothing corrects
    drift while the backend runs.
*   **Reason for Rejection**: Rejected by author: write credentials in every
    backend and duplicated bootstrap code, against one audited component.

#### Alternative A4: Ad-hoc scripts (Helm hook Jobs with `curl`)

*   **Pros**: already in use; no new component.
*   **Cons**: the four failures listed in The Problem.
*   **Reason for Rejection**: Rejected by author: replacing them is the purpose
    of the project.

#### Alternative A5: Reuse or extend an existing community operator

`bonial-international-gmbh/fga-operator`, `zeiss/openfga-operator`,
`platform-mesh/security-operator`.

*   **Pros**: existing code and users.
*   **Cons**: not audited. A quick search found none with a declarative tuple
    resource or namespace isolation.
*   **Reason for Rejection**: Excluded from consideration by author. Open source
    reviewers may still ask; the README should name them and state the
    differences once they have been checked.

### Scope

#### Alternative S1: Managed mode, where the operator also deploys OpenFGA

*   **Pros**: one tool for the server and its content.
*   **Cons**: duplicates the official Helm chart; adds upgrades, storage and
    migrations of OpenFGA to the operator's scope.
*   **Reason for Rejection**: Rejected by author: not a need; existing
    deployment tools cover it.

#### Alternative S2: A generic multi-engine API (`fga.kraftr.io` with `spec.openfga` blocks)

*   **Pros**: room for SpiceDB later without a new API group.
*   **Cons**: one implementation only, so the abstraction would be guesswork;
    SpiceDB has no stores and does not version schemas.
*   **Reason for Rejection**: Rejected by author: an API designed from a single
    engine carries that engine's assumptions. A separate generic project may
    come later.

#### Alternative S3: One operator instance per tenant namespace

*   **Pros**: each instance's network reach and credentials match one tenant.
*   **Cons**: N deployments to run and upgrade; CRDs are cluster-wide anyway,
    so all instances must agree on one version.
*   **Reason for Rejection**: Rejected by author: the operator is central;
    network reach is the installer's concern.

#### Alternative S4: Sharing a store between namespaces

Either read-only references from other namespaces (through a mode on
`FGAStore` or a separate kind, with a cross-namespace `modelRef`), or a
cluster-scoped store kind.

*   **Pros**: one store for several applications.
*   **Cons**: cross-namespace references need an authorization rule, a
    cross-namespace index and watch; a cluster-scoped store moves model and
    tuple ownership of an application to the cluster admin; several namespaces
    driving one store fight over its model and tuples.
*   **Reason for Rejection**: Rejected by author: cross-namespace references
    are not wanted. A store is used only in the namespace of its owner.

### Store identity

#### Alternative I1: The backend looks up its store by name

*   **Pros**: no store ID to distribute.
*   **Cons**: OpenFGA allows several stores with the same name.
*   **Reason for Rejection**: Rejected by author: names are not unique.

#### Alternative I2: Store ID kept in an annotation (Crossplane `external-name` style)

*   **Pros**: no manual commit after creation.
*   **Cons**: lost on a GitOps prune and re-create; GitOps tools may remove
    fields that are not in Git.
*   **Reason for Rejection**: Rejected by author: does not survive the cases it
    is meant to cover.

#### Alternative I3: An intent marker before `CreateStore`

`status.pendingCreate: {name, startedAt}` written before the call, so that
after a crash the operator takes back the single store of that name created
after `startedAt`.

*   **Pros**: recovers from a crash without a human; the store keeps
    `createdByOperator: true`, so `Delete` stays possible.
*   **Cons**: lost with the rest of the status; ambiguous when another store of
    the same name appears in the window; extra code, and depends on the
    store's `created_at` (unchecked).
*   **Reason for Rejection**: Rejected by author: the crash window is
    milliseconds wide; `StoreNameConflict` and a manual pin cover it.

#### Alternative I4: Accept `Delete` on an adopted store with a warning only

*   **Pros**: never blocks a sync, including after a cluster rebuild.
*   **Cons**: Git says `Delete` while the operator does `Retain`; only a
    condition says so.
*   **Reason for Rejection**: Rejected by author: Git must not hold an intent
    the operator will not carry out. The controller keeps the warning only as
    a fallback when the admission policy is not installed.

### Isolation and claims

#### Alternative C1: Only cluster-scoped servers, written by the cluster admin

*   **Pros**: tenants cannot choose the endpoint the operator calls, which
    closes the confused-deputy path.
*   **Cons**: a multi-tenant cluster needs one `ClusterFGAServer` per tenant
    managed by the admin.
*   **Reason for Rejection**: Rejected by author: protecting a server from
    callers is the server's and the network's job, as with SQL servers reached
    by database operators.

#### Alternative C2: Claim checks read from the informer cache

*   **Pros**: no extra kind.
*   **Cons**: check-then-act race: two reconcilers can both see "free" and both
    take the store.
*   **Reason for Rejection**: Rejected by author: the API server's
    `AlreadyExists` on a named object is the only atomic lock available without
    webhooks.

#### Alternative C3: A `Lease` in the operator namespace as the claim

*   **Pros**: no new CRD to version.
*   **Cons**: misuses an object meant for leader election; no place for admin
    reservations; every lock is lost if the operator namespace is deleted.
*   **Reason for Rejection**: Rejected by author.

#### Alternative C4: Claim keyed on the normalized endpoint, or on the store ID alone

*   **Pros**: endpoint key: two server objects with the same URL share claims.
    Store ID key: no dependence on server objects at all.
*   **Cons**: endpoint key: several DNS names reach one server, and changing a
    server's URL moves every key. Store ID key: a database restored to a second
    server in the same cluster blocks one of two legitimate stores.
*   **Reason for Rejection**: Rejected by author in favour of the server object
    key, which is stable; its gap (two server objects for one server) requires
    valid credentials to exploit.

### Models

#### Alternative M1: Fold the model into `FGAStore`, or one combined kind

*   **Pros**: one object per application.
*   **Cons**: a store holds many model versions; one field cannot express
    several versions live at once during a rollout.
*   **Reason for Rejection**: Rejected by author.

#### Alternative M2: A mutable `FGAModel` that republishes under the same name

*   **Pros**: one object per application; `modelRef` never changes.
*   **Cons**: when the ConfigMap changes, any pod of the old version that
    restarts during a rollout reads the new model ID.
*   **Reason for Rejection**: Rejected by author in favour of one immutable CR
    per version.

#### Alternative M3: Content-addressed ConfigMaps generated by the operator

Each model version publishes a ConfigMap named after its hash.

*   **Pros**: ordering on install and upgrade without depending on the GitOps
    tool.
*   **Cons**: generated names must be copied into the Deployment; ConfigMap
    churn and garbage collection.
*   **Reason for Rejection**: Rejected by author: ordering is the consumer's
    job. Immutable `FGAModel` objects with author-chosen ConfigMap names give
    the same effect.

#### Alternative M4: Model source from a ConfigMap, and modular models (`fga.mod`)

*   **Pros**: model files kept outside the CR.
*   **Cons**: a ConfigMap change does not change the CR's `generation`, so
    `Ready` with a current `observedGeneration` would be reported before the
    new model is published; extra watch, index and RBAC. Modular support in Go
    and its minimum server version are unchecked.
*   **Reason for Rejection**: Rejected by author for v1. Both can be added later
    as optional fields without a breaking change.

#### Alternative M5: Local semantic validation with `openfga/openfga/pkg/typesystem`

*   **Pros**: errors found before any call to the server.
*   **Cons**: heavy dependency; must track the server version.
*   **Reason for Rejection**: Rejected by author for v1: the server validates
    every written tuple and model.

### Tuples

#### Alternative T1: A reserved `bootstrap` type in the model

Owned tuples form a partition the operator can read back from the server, with
no ledger in status.

*   **Pros**: ownership survives any loss of status.
*   **Cons**: imposes a convention on every model; adds one resolution step to
    every check.
*   **Reason for Rejection**: Rejected by author.

#### Alternative T2: The ledger in a separate object

*   **Pros**: survives a status reset by Velero.
*   **Cons**: does not survive a prune and re-create; one more object.
*   **Reason for Rejection**: Rejected by author.

#### Alternative T3: Business rules in the operator

A rules field on `FGATupleSet` or `FGAStore`, or automatic lowercasing.

*   **Pros**: rules travel with the data.
*   **Cons**: a rules field is written by the same author it should constrain;
    lowercasing is a hidden transformation, breaks case-sensitive identifiers
    and makes the server content differ from Git.
*   **Reason for Rejection**: Rejected by author: the cluster admin writes a
    `ValidatingAdmissionPolicy`; the project ships an example.

#### Alternative T4: 100 tuples per set, with chunked or diff-only writes

*   **Pros**: a higher cap per object.
*   **Cons**: chunked writes are not atomic: a failure between chunks can
    remove admins before their replacements are written. Diff-only writes still
    reach 200 operations in the worst case and lose re-validation when
    `modelRef` changes.
*   **Reason for Rejection**: Rejected by author in favour of a cap of 50 and
    one atomic `Write`.

### Operations

#### Alternative O1: Document the minimum server version, detect it from errors

*   **Pros**: no probe code; diagnosis from a real error.
*   **Cons**: an old server looks healthy on an empty store and fails on the
    second reconcile.
*   **Reason for Rejection**: Rejected by author in favour of a probe. The
    probe first planned at connection time cannot work (V2); it runs before
    the first tuple write on each server instead, which still catches an old
    server before any tuple is written.

#### Alternative O2: Finalizers that give up after a timeout, or skip cleanup in a terminating namespace

*   **Pros**: a namespace never stays `Terminating`.
*   **Cons**: a timeout leaves stores or admin rights on the server, reported
    only by an Event that expires. Skipping in a terminating namespace means
    `Delete` never applies to ephemeral environments, which leak stores.
*   **Reason for Rejection**: Rejected by author: nothing is left on the server
    without a human decision; an annotation unblocks.

#### Alternative O2b: One GitOps unit, with pods held by a required ConfigMap

Everything in one sync; the Deployment's `configMapKeyRef` (non-optional) keeps
pods from starting until the operator publishes the ConfigMap.

*   **Pros**: works with any tool, including plain `kubectl apply`; one unit per
    application.
*   **Cons**: pods sit in `CreateContainerConfigError` while waiting; past
    `progressDeadlineSeconds` the Deployment is marked failed and the GitOps
    tool reports the application as broken.
*   **Reason for Rejection**: Rejected by author as the documented layout: the
    CRs go in their own unit that the backend's unit depends on.

#### Alternative O2c: When credentials are gone at deletion, block or give up

*   **Pros**: block: nothing is left on the server without a human. Give up:
    teardown never hangs, and the operator only reads Secrets.
*   **Cons**: a namespace deletion removes the credential Secret together with
    the objects, so blocking makes almost every namespace deletion with
    `Delete` wait for an admin annotation, and giving up makes `Delete` almost
    never apply on namespace deletion (ephemeral environments leak stores).
*   **Reason for Rejection**: Rejected by author in favour of a finalizer on the
    credential Secrets while a `Delete` cleanup depends on them.

#### Alternative O3: Publish credentials in a Secret (`allowSecretProjection`)

*   **Pros**: the backend gets everything from one place.
*   **Cons**: copying a `ClusterFGAServer` key into an application namespace
    breaks isolation; on an `FGAServer` the credentials are already in the
    namespace.
*   **Reason for Rejection**: Rejected by author: consumer credentials are the
    consumer's concern.

#### Alternative O4: Store-scoped access control in OpenFGA itself

*   **Pros**: isolation enforced by the server, not by the operator.
*   **Cons**: reported as experimental (not verified); needs OIDC.
*   **Reason for Rejection**: Not in v1: a possible later hardening, outside the
    operator.

--------------------------------------------------------------------------------

## Non-Functional Requirements

*   **Security & Privacy**: covered in "Security model". The operator reads
    every credential Secret referenced by a server and patches their
    finalizers; it is the most privileged component of the design and runs
    once per cluster. No credential is copied to another namespace.
*   **Performance & Load**: per resync interval (5 min by default), each
    `FGATupleSet` sends one `Write` of at most 100 operations and each `FGAModel`
    one `ReadAuthorizationModel`; a status loss triggers one paginated
    `ReadAuthorizationModels` per model. For a few hundred CRs this is a few
    requests per second at most on the OpenFGA server.
*   **Rollout & Rollback**: `v1alpha1` without conversion; a downgrade of the
    operator keeps working as long as the CRD schema is unchanged. Uninstall:
    delete the CRs first, then the operator; the documented manual steps cover
    finalizers left behind.

--------------------------------------------------------------------------------

### Additional Resources

*   OpenFGA server source, `pkg/server/commands/write.go` (tuple validation
    before `on_duplicate`, v1.10.0) and PR #2103 (`ListStores` name filter,
    v1.8.3).

### Future Improvements

*   **Modular models and ConfigMap sources.** `fga.mod` and `configMapRef` as
    optional fields on `FGAModel`, once Go support and the minimum server
    version are checked.
*   **Validation CLI for CI.** Expose `internal/model` and the tuple CEL rules
    as a CLI so errors show up before merge, not after.
*   **Local semantic validation** with `openfga/openfga/pkg/typesystem`.
*   **Store-scoped access control in OpenFGA** as a server-enforced isolation
    layer, once it is no longer experimental.
*   **Audit of community operators** (A5), with the result stated in the README.

--------------------------------------------------------------------------------

## Detailed Implementation Plan

Module: `github.com/kraftr/fga-topology-operator`. Scaffolded with Kubebuilder
v4 (`kubebuilder init --domain kraftr.io --repo
github.com/kraftr/fga-topology-operator`, then `kubebuilder create api --group
openfga --version v1alpha1` for each kind, `--namespaced=false` for
`ClusterFGAServer` and `FGAStoreClaim`, `--resource --controller` only for the
five reconciled kinds). Files marked "generated" come from Kubebuilder or
`controller-gen` and are then edited as described. Paths are relative to the
repository root.

Dependencies: Go 1.24 or later; `sigs.k8s.io/controller-runtime` v0.22 with
`k8s.io/{api,apimachinery,client-go}` v0.34; `github.com/openfga/go-sdk`
v0.7.3 or later (V1);
`github.com/openfga/language/pkg/go`; `github.com/openfga/api/proto`
(`openfgav1`); `google.golang.org/protobuf`; Ginkgo/Gomega and envtest for
tests (Kubebuilder defaults).

### Target Files to Create/Modify

#### Project and build

##### 1. `go.mod`, `go.sum` (Create, generated)

*   **Type / Scope**: Go module definition.
*   **Proposed Changes**: Module path above; the dependencies listed above.

##### 2. `PROJECT` (Create, generated)

*   **Type / Scope**: Kubebuilder project file.
*   **Proposed Changes**: Domain `kraftr.io`, group `openfga`, version
    `v1alpha1`, six kinds. Kept so `kubebuilder` commands keep working.

##### 3. `Makefile` (Create, generated then modified)

*   **Type / Scope**: Build configuration.
*   **Proposed Changes**: Keep the Kubebuilder targets (`manifests`,
    `generate`, `fmt`, `vet`, `lint`, `test`, `test-e2e`, `build`,
    `docker-build`, `build-installer`). Add:
    *   `helm-crds`: copy `config/crd/bases/*.yaml` into
        `charts/fga-topology-operator/crds/`.
    *   `helm-lint`: `helm lint` on the chart.
    *   `helm-check`: run `hack/check-helm-sync.sh`; fails when the chart's
        CRDs or RBAC rules differ from `config/`.
    *   `api-docs`: generate `docs/api-reference.md` with `crd-ref-docs`.

##### 4. `Dockerfile`, `.dockerignore` (Create, generated)

*   **Type / Scope**: Container build.
*   **Proposed Changes**: Kubebuilder default (distroless, non-root). No change.

##### 5. `.golangci.yml` (Create, generated)

*   **Type / Scope**: Linter configuration.
*   **Proposed Changes**: Kubebuilder default; add `depguard` rule forbidding
    imports of `github.com/openfga/go-sdk` outside `internal/openfga`, so the
    OpenFGA client stays behind its interface.

##### 6. `hack/boilerplate.go.txt` (Create, generated)

*   **Type / Scope**: License header for generated code.
*   **Proposed Changes**: Apache-2.0 header, matching `LICENSE`.

##### 7. `hack/check-helm-sync.sh` (Create)

*   **Type / Scope**: CI check script.
*   **Proposed Changes**: Render `config/default` with `kustomize build` and the
    chart with `helm template` (default values); extract CRDs and
    ClusterRole/Role rules from both; normalize with `yq` (sort keys and rule
    lists); exit non-zero with a diff when they differ. Prevents the
    hand-written chart from drifting from `config/`.

##### 8. `LICENSE` (Create)

*   **Type / Scope**: License.
*   **Proposed Changes**: Apache License 2.0 text.

#### API types (`api/v1alpha1`)

##### 9. `api/v1alpha1/groupversion_info.go` (Create, generated)

*   **Type / Scope**: Go API package.
*   **Proposed Changes**: Group `openfga.kraftr.io`, version `v1alpha1`.

##### 10. `api/v1alpha1/common_types.go` (Create)

*   **Type / Scope**: Shared API types and constants.
*   **Proposed Changes**:
    *   `SecretKeySelector{Name, Key}` and
        `NamespacedSecretKeySelector{Namespace, Name, Key}`.
    *   `LocalObjectReference{Name}`.
    *   `DeletionPolicy` enum `Retain | Delete`, default `Retain`.
    *   `PublishConnection{ConfigMap *ConfigMapTarget{Name}}`.
    *   `ServerAuth` union (`None *struct{}`, `PresharedKey`,
        `ClientCredentials{TokenIssuer, Audience, ClientID, ClientSecretRef,
        Scopes}`) with CEL "exactly one".
    *   `ServerConnection{Endpoint, ClientEndpoint, TLS{CASecretRef}, Auth}`,
        embedded by both server kinds; the secret selector type is a type
        parameter of the embedding struct so `ClusterFGAServer` requires a
        namespace and `FGAServer` forbids it (two concrete structs if
        `controller-gen` does not accept generics).
    *   Condition types: `Ready`, `Reconciling`, `Stalled`, `ServerReachable`,
        `StoreIdNotPinned`, `DeletePolicyIgnored`, `LedgerRebuilt`,
        `TupleOwnershipConflict`.
    *   Reason constants: `Unauthenticated`, `UnsupportedServerVersion`,
        `NamespaceNotAllowed`, `StoreNameConflict`, `StoreNotFound`,
        `ClaimConflict`, `AdoptionNotAllowed`, `ConfigMapConflict`,
        `StoreNotReady`, `ModelNotReady`, `InvalidModel`, `ModelRejected`,
        `InvalidTuple`, `WriteLimitExceeded`, `ServerHasDependents`, `StoreHasDependents`,
        `RemoteCleanupBlocked`, `Succeeded`, `Progressing`.
    *   Annotation constant `openfga.kraftr.io/skip-remote-cleanup`; finalizer
        `openfga.kraftr.io/finalizer`; label
        `openfga.kraftr.io/managed-by`.

##### 11. `api/v1alpha1/fgaserver_types.go` (Create, generated then edited)

*   **Type / Scope**: CRD type, namespaced.
*   **Proposed Changes**: `FGAServerSpec` embeds `ServerConnection` with local
    secret selectors. `FGAServerStatus{ObservedGeneration, Conditions}`.
    Markers: short name `fgasrv`, category `openfga`, printer columns
    (endpoint, Ready, age), CEL on URL scheme.

##### 12. `api/v1alpha1/clusterfgaserver_types.go` (Create, generated then edited)

*   **Type / Scope**: CRD type, cluster-scoped.
*   **Proposed Changes**: Same as `FGAServer` with namespaced secret selectors
    and required `AllowedNamespaces []string` (`minItems: 1`). Short name
    `cfgasrv`.

##### 13. `api/v1alpha1/fgastore_types.go` (Create, generated then edited)

*   **Type / Scope**: CRD type, namespaced.
*   **Proposed Changes**: `FGAStoreSpec{ServerRef{Kind enum FGAServer |
    ClusterFGAServer, Name}, Name, StoreID *string, DeletionPolicy,
    PublishConnection}`. `FGAStoreStatus{ObservedGeneration, StoreID,
    CreatedByOperator, ClaimName, Conditions}`. CEL: `serverRef` and `name`
    immutable; `storeId` set-once and ULID pattern. Short name `fgastore`;
    printer columns store ID, Ready, age.

##### 14. `api/v1alpha1/fgamodel_types.go` (Create, generated then edited)

*   **Type / Scope**: CRD type, namespaced.
*   **Proposed Changes**: `FGAModelSpec{StoreRef LocalObjectReference, DSL
    *string, JSON *string, PublishConnection}`; CEL exactly one of `dsl` and
    `json`, `maxLength: 262144` each, whole `spec` immutable
    (`self == oldSelf`). `FGAModelStatus{ObservedGeneration, StoreID, ModelID,
    ModelHash, Conditions}`. Short name `fgamodel`; printer columns store ID,
    model ID, Ready.

##### 15. `api/v1alpha1/fgatupleset_types.go` (Create, generated then edited)

*   **Type / Scope**: CRD type, namespaced.
*   **Proposed Changes**: `FGATupleSetSpec{ModelRef LocalObjectReference,
    DeletionPolicy, Tuples []Tuple}` with `maxItems: 50`.
    `Tuple{User, Relation, Object, Condition *TupleCondition{Name, Context
    *apiextensionsv1.JSON}}`. CEL patterns and uniqueness rule from the
    Technical Plan. `FGATupleSetStatus{ObservedGeneration, StoreRef, StoreID, ModelID,
    Owned []OwnedTuple{User, Relation, Object, ConditionHash}, Observed
    []TupleKey, Conditions}`. Short name `fgatuples`; printer columns model,
    owned count, Ready.

##### 16. `api/v1alpha1/fgastoreclaim_types.go` (Create)

*   **Type / Scope**: CRD type, cluster-scoped, no controller.
*   **Proposed Changes**: `FGAStoreClaimSpec{Server{Kind, Namespace, Name},
    StoreID, Owner *ClaimOwner{Namespace, Name}, ReservedFor string}`. CEL:
    `server` and `storeId` immutable; `owner` may go from set to unset but not
    to a different value. No status. Short name `fgaclaim`; printer columns
    store ID, owner, reserved for.

##### 17. `api/v1alpha1/zz_generated.deepcopy.go` (Create, generated)

*   **Type / Scope**: Generated deep-copy code.
*   **Proposed Changes**: Output of `make generate`.

#### Entry point

##### 18. `cmd/main.go` (Create, generated then modified)

*   **Type / Scope**: Manager entry point.
*   **Proposed Changes**: Flags `--resync-interval` (default 5m),
    `--leader-elect`, metrics and probe addresses (Kubebuilder defaults).
    Cache options: Secrets excluded from the cache (`DisableFor`), ConfigMaps
    restricted to the `openfga.kraftr.io/managed-by` label. Register field
    indexes (`internal/controller/indexes.go`) and the five reconcilers. Build
    one `openfga.Factory` shared by all reconcilers. Register the two metrics
    from `internal/openfga/metrics.go`.

#### Controllers (`internal/controller`)

##### 19. `internal/controller/indexes.go` (Create)

*   **Type / Scope**: Field index registration.
*   **Proposed Changes**: Indexes `spec.serverRef` on `FGAStore`
    (`<kind>/<name>`), `spec.storeRef.name` on `FGAModel`,
    `spec.modelRef.name` on `FGATupleSet`, `status.storeId` and
    `status.storeRef` on `FGATupleSet`.
    Exported constants for index names.

##### 20. `internal/controller/server_controller.go` (Create, generated then edited)

*   **Type / Scope**: Reconciler for `FGAServer` and `ClusterFGAServer`.
*   **Proposed Changes**: One generic reconciler instantiated twice. Reads
    credentials through `APIReader`, builds the client through the factory,
    runs the reachability check, sets conditions, handles the
    `ServerHasDependents` finalizer. Watches Secrets referenced by servers
    through a map function on the index of secret names (metadata-only watch).

##### 21. `internal/controller/store_controller.go` (Create, generated then edited)

*   **Type / Scope**: Reconciler for `FGAStore`.
*   **Proposed Changes**: Steps 1 to 7 of the `FGAStore` reconcile in the
    Technical Plan; claim handling through `internal/claims`; ConfigMap through
    `internal/publish`; deletion with `StoreHasDependents` wait, conditional
    `DeleteStore`, claim release. Watches `FGAServer`/`ClusterFGAServer`
    (through the `spec.serverRef` index) and owned ConfigMaps.

##### 22. `internal/controller/model_controller.go` (Create, generated then edited)

*   **Type / Scope**: Reconciler for `FGAModel`.
*   **Proposed Changes**: Steps 1 to 6 of the `FGAModel` reconcile; uses
    `internal/model`. No finalizer. Watches `FGAStore` through the
    `spec.storeRef.name` index and owned ConfigMaps.

##### 23. `internal/controller/tupleset_controller.go` (Create, generated then edited)

*   **Type / Scope**: Reconciler for `FGATupleSet`.
*   **Proposed Changes**: Steps 1 to 8 of the `FGATupleSet` reconcile; the pure
    logic (classification, overlap, write building) lives in
    `internal/tuples`. Watches `FGAModel` through the `spec.modelRef.name` index
    and other `FGATupleSet` objects on the same store through the
    `status.storeId` index, so a newer set takes over a tuple when the older
    owner is deleted.

##### 24. `internal/controller/cleanup.go` (Create)

*   **Type / Scope**: Shared finalizer helper.
*   **Proposed Changes**: `RunRemoteCleanup(ctx, obj, fn)`: if the skip
    annotation is set, emit `RemoteCleanupSkipped` with a description of what
    is left and return done; otherwise call `fn`; on a transport error set
    `Ready=False`, reason `RemoteCleanupBlocked`, and requeue with backoff.

##### 24a. `internal/controller/secretguard.go` (Create)

*   **Type / Scope**: Credential Secret protection.
*   **Proposed Changes**: `SyncSecretFinalizers(ctx, server)`: compute whether
    any dependent has an effective `Delete`; add or remove
    `openfga.kraftr.io/credentials-in-use` on the server's Secrets with a
    JSON merge patch on `metadata.finalizers`. Called by the server reconciler,
    and triggered by store and tuple set changes of `deletionPolicy`,
    `createdByOperator` and deletion completion (through the indexes).

##### 25. `internal/controller/suite_test.go` (Create, generated then edited)

*   **Type / Scope**: envtest suite setup.
*   **Proposed Changes**: Start envtest with the CRDs, register reconcilers
    with `openfga/fake` as the client factory.

##### 26. `internal/controller/server_controller_test.go`, `store_controller_test.go`, `model_controller_test.go`, `tupleset_controller_test.go` (Create)

*   **Type / Scope**: envtest integration tests.
*   **Proposed Changes**: One test per condition reason listed in item 10, plus:
    store creation then `StoreIdNotPinned`; crash simulation between
    `CreateStore` and status write leading to `StoreNameConflict`; claim
    conflict between two namespaces; adoption on a `ClusterFGAServer` with and
    without reservation; claim taken back after delete and re-create under the
    same name; model reuse after status wipe; ledger rebuild after status wipe
    (no delete issued); overlap between two sets and takeover after the older
    one is deleted; `Delete` blocked while the fake server is down, then
    unblocked by the annotation; credential Secret finalizer added when a
    `Delete` dependent appears, kept while the Secret is deleted during
    cleanup, removed afterwards; store waits for tuple sets even after their
    model is gone; `Ready` stays True when the fake server goes
    down after convergence.

#### OpenFGA client (`internal/openfga`)

##### 27. `internal/openfga/client.go` (Create)

*   **Type / Scope**: Interface and value types.
*   **Proposed Changes**:

    ```go
    type Client interface {
        ListStoresByName(ctx, name string) ([]Store, error)   // filter + client-side match
        GetStore(ctx, id string) (Store, error)
        CreateStore(ctx, name string) (Store, error)
        DeleteStore(ctx, id string) error
        ReadAuthorizationModel(ctx, storeID, modelID string) (*openfgav1.AuthorizationModel, error)
        ListAuthorizationModels(ctx, storeID string, fn func(*openfgav1.AuthorizationModel) bool) error
        WriteAuthorizationModel(ctx, storeID string, m *openfgav1.AuthorizationModel) (string, error)
        TupleExists(ctx, storeID string, k TupleKey) (bool, error)
        Write(ctx, storeID, modelID string, writes []Tuple, deletes []TupleKey) error // on_duplicate=ignore, on_missing=ignore
        Ping(ctx) error
        ProbeConflictOptions(ctx, storeID, modelID string) (supported bool, err error) // V2; err = no verdict
    }
    ```

##### 28. `internal/openfga/sdk.go` (Create)

*   **Type / Scope**: go-sdk implementation.
*   **Proposed Changes**: Implements `Client` with `openfga/go-sdk` v0.7.3 or
    later; preshared key and client-credentials auth; custom CA through an
    `http.Client` transport. `Write` uses `ClientWriteOptions.Conflict` with
    `ignore` on both sides and leaves `Transaction` unset (one request, V1).
    The three model methods do not use go-sdk structs: they send and parse
    `openfgav1` messages with `protojson` over the same authenticated
    `http.Client` (V5). `ProbeConflictOptions` builds the raw request body
    itself, since the SDK only accepts the two valid option values.

##### 29. `internal/openfga/errors.go` (Create)

*   **Type / Scope**: Error classification.
*   **Proposed Changes**: `Classify(err) Kind` with kinds `NotFound`,
    `Unauthenticated`, `Validation` (carries the server message and code),
    `LimitExceeded`, `Transport`. Reconcilers map kinds to condition reasons.

##### 30. `internal/openfga/factory.go` (Create)

*   **Type / Scope**: Client cache.
*   **Proposed Changes**: `Factory.For(serverUID, generation,
    secretResourceVersion, conn, creds) (Client, error)`, caching one client
    per key, evicting older keys of the same server. Also caches the version
    probe verdict per key.

##### 31. `internal/openfga/metrics.go` (Create)

*   **Type / Scope**: Prometheus metrics.
*   **Proposed Changes**: `fga_topology_operator_requests_total{server, method,
    code}` incremented by a wrapper around `Client`;
    `fga_topology_operator_last_success_timestamp_seconds{kind, namespace, name}`
    set by reconcilers on `Ready=True`.

##### 32. `internal/openfga/fake/fake.go` (Create)

*   **Type / Scope**: In-memory test double.
*   **Proposed Changes**: Implements `Client` with stores, models and tuples
    in maps; ULID IDs; validates tuples against declared types only (enough to
    exercise `InvalidTuple`); switches for "down", "unauthenticated",
    "old server" (drops conflict options, as v1.9.5 does), "write limit N"
    and "fail after N calls".

##### 33. `internal/openfga/sdk_test.go` (Create)

*   **Type / Scope**: Unit tests.
*   **Proposed Changes**: `httptest` server checking request bodies:
    `on_duplicate`/`on_missing` present, model ID pinned, name filter sent,
    CA and auth headers applied.

#### Domain logic

##### 34. `internal/model/compile.go`, `internal/model/hash.go` (Create)

*   **Type / Scope**: Model compilation and hashing.
*   **Proposed Changes**: `Compile(dsl, json *string)
    (*openfgav1.AuthorizationModel, error)`; `Hash(m) string` = `sha256:` +
    hex of deterministic `proto.Marshal` over `schema_version`,
    `type_definitions`, `conditions`.

##### 35. `internal/model/model_test.go` (Create)

*   **Type / Scope**: Unit tests.
*   **Proposed Changes**: Same model in DSL and JSON gives the same hash; hash
    ignores `id`; whitespace and comment changes in DSL do not change the
    hash; golden hashes in `testdata/` catch unintended changes after a
    library upgrade.

##### 36. `internal/tuples/plan.go`, `internal/tuples/plan_test.go` (Create)

*   **Type / Scope**: Pure tuple logic and tests.
*   **Proposed Changes**: `ResolveOverlap(sets) map[TupleKey]Owner`;
    `Classify(declared, ledger, exists func) (toWrite, observed)`;
    `BuildWrite(declared, ledger) (writes, deletes, conditionChanges)`;
    `ConditionHash(c)`. Table tests for every ledger transition, including
    the "observed then removed from spec" and "ledger lost" cases, and a
    property test that `len(writes)+len(deletes) <= 100` for any input within
    `maxItems: 50`.

##### 37. `internal/claims/claims.go`, `internal/claims/claims_test.go` (Create)

*   **Type / Scope**: Claim operations and tests.
*   **Proposed Changes**: `Name(serverKey, storeID)`; `Acquire(ctx, c,
    serverKey, storeID, owner, adoptionOnCluster bool) (Result, error)` with
    results `Owned`, `Conflict(owner)`, `AdoptionNotAllowed`; `Release(ctx,
    c, name, owner)`. Tests with a fake client, including two concurrent
    binders on a reservation where exactly one wins.

##### 38. `internal/status/conditions.go`, `internal/status/conditions_test.go` (Create)

*   **Type / Scope**: kstatus helpers and tests.
*   **Proposed Changes**: `MarkReady`, `MarkReconciling`, `MarkStalled`,
    `MarkServerReachable(bool)`, keeping `Ready=True` on transport errors when
    `observedGeneration == generation` and the last pass had converged. Tests
    check the output with `sigs.k8s.io/cli-utils/pkg/kstatus/status.Compute`.

##### 39. `internal/publish/configmap.go`, `internal/publish/configmap_test.go` (Create)

*   **Type / Scope**: ConfigMap publication and tests.
*   **Proposed Changes**: `Publish(ctx, c, owner, name, data) error` with
    server-side apply, owner reference and label; returns `ErrConflict` when
    an existing ConfigMap lacks the owner reference.

#### Kubernetes manifests (`config/`)

##### 40. `config/crd/bases/*.yaml` (Create, generated)

*   **Type / Scope**: CRD manifests.
*   **Proposed Changes**: Output of `make manifests` for the six kinds.

##### 41. `config/rbac/role.yaml` (Create, generated)

*   **Type / Scope**: Operator ClusterRole.
*   **Proposed Changes**: Generated from `+kubebuilder:rbac` markers in the
    controllers: the rules listed under "Operator RBAC" in the Technical Plan
    (Secrets: `get` and `patch`).

##### 42. `config/rbac/aggregate_roles.yaml`, `config/rbac/kustomization.yaml` (Create / Modify)

*   **Type / Scope**: Tenant ClusterRoles.
*   **Proposed Changes**: `openfga-edit` and `openfga-view` with aggregation
    labels, covering the four namespaced kinds only. Added to the
    kustomization. Kubebuilder's per-kind editor/viewer roles are removed.

##### 43. `config/manager/manager.yaml` (Modify, generated)

*   **Type / Scope**: Operator Deployment.
*   **Proposed Changes**: Add `--resync-interval=5m`; keep leader election.

##### 44. `config/samples/*.yaml`, `config/samples/kustomization.yaml` (Create)

*   **Type / Scope**: Examples.
*   **Proposed Changes**: The CUJ 1 objects: `FGAServer`, `FGAStore`,
    `FGAModel` (`shop-v1`), `FGATupleSet`; plus a `ClusterFGAServer` and an
    `FGAStoreClaim` reservation (CUJ 4).

##### 45. `config/policies/tuple-rules.yaml` (Create)

*   **Type / Scope**: Example `ValidatingAdmissionPolicy` and binding.
*   **Proposed Changes**: Rejects an `FGATupleSet` whose `user` IDs of type
    `user` are not lowercase or not in an allowed email domain given as a
    parameter (`paramKind: ConfigMap`). Not part of the default install.

##### 45a. `config/admission/fgastore-delete-guard.yaml`, `config/admission/kustomization.yaml`, `config/default/kustomization.yaml` (Create / Create / Modify)

*   **Type / Scope**: Default-installed `ValidatingAdmissionPolicy` and
    binding.
*   **Proposed Changes**: The CREATE and UPDATE rules from "`Delete` refused at
    admission" in the Technical Plan, `failurePolicy: Fail`,
    `validationActions: [Deny]`, matching `fgastores` in all namespaces.
    Added to `config/default`.

#### Helm chart (`charts/fga-topology-operator`)

##### 46. `charts/fga-topology-operator/Chart.yaml`, `values.yaml` (Create)

*   **Type / Scope**: Helm chart metadata and values.
*   **Proposed Changes**: `values.yaml`: `image.{repository (default `ghcr.io/kraftr/fga-topology-operator`), tag, pullPolicy}`,
    `replicaCount` (default 1), `resyncInterval` (5m), `leaderElection`
    (true), `resources`, `nodeSelector`, `tolerations`, `affinity`,
    `podSecurityContext`, `metrics.{enabled, serviceMonitor.enabled}`,
    `aggregateRoles.enabled` (true).

##### 47. `charts/fga-topology-operator/templates/{_helpers.tpl, deployment.yaml, serviceaccount.yaml, clusterrole.yaml, clusterrolebinding.yaml, leader-election-role.yaml, aggregate-roles.yaml, fgastore-delete-guard.yaml, metrics-service.yaml, servicemonitor.yaml}` (Create)

*   **Type / Scope**: Helm templates.
*   **Proposed Changes**: Same objects and rules as `config/default`, with the
    values above. `hack/check-helm-sync.sh` checks the rules.

##### 48. `charts/fga-topology-operator/crds/*.yaml` (Create, copied)

*   **Type / Scope**: CRDs shipped with the chart.
*   **Proposed Changes**: Copied by `make helm-crds`; `helm-check` fails if they
    differ from `config/crd/bases`.

#### End-to-end tests

##### 49. `test/e2e/e2e_suite_test.go`, `test/e2e/e2e_test.go` (Create, generated then edited)

*   **Type / Scope**: e2e tests on kind.
*   **Proposed Changes**: Install OpenFGA v1.10.x with the official Helm chart
    (memory datastore), install the operator from the chart, run CUJ 1 to
    CUJ 6 (CUJ 3 simulated by deleting and re-applying every CR with
    `Retain`, and by wiping status through the status subresource), plus the
    admission policy cases (adoption with `Delete` refused; pin of an
    operator-created store with `Delete` allowed; `Delete` refused after a
    status wipe). A second
    job installs OpenFGA v1.9.5 and expects `UnsupportedServerVersion` on the
    first `FGATupleSet`, with no tuple written. Regression checks of V3 to V5
    against the real server: condition change in two calls, a 101-key write
    refused, a model re-applied after status loss reuses its ID.

##### 50. `test/e2e/testdata/*` (Create)

*   **Type / Scope**: e2e fixtures.
*   **Proposed Changes**: Manifests for the CUJs, a consumer Deployment
    (`busybox` printing its env) and OpenFGA Helm values.

#### CI

##### 51. `.github/workflows/ci.yaml` (Create)

*   **Type / Scope**: CI pipeline.
*   **Proposed Changes**: On pull request: `make lint test`, `make
    manifests generate` with a clean-tree check, `make helm-lint helm-check`.

##### 52. `.github/workflows/e2e.yaml` (Create)

*   **Type / Scope**: e2e pipeline.
*   **Proposed Changes**: Matrix over OpenFGA v1.10.x and v1.9.5 on kind with
    Kubernetes 1.33.

##### 53. `.github/workflows/release.yaml` (Create)

*   **Type / Scope**: Release pipeline.
*   **Proposed Changes**: On tag: build and push the image `ghcr.io/kraftr/fga-topology-operator`, `make
    build-installer` (attach `dist/install.yaml`), package and push the chart
    `fga-topology-operator` (OCI, `ghcr.io/kraftr/charts`).

#### Documentation

##### 54. `README.md` (Create)

*   **Type / Scope**: Project documentation.
*   **Proposed Changes**: Purpose (The Problem in short); what it does not do
    (Non-Goals); install with Helm or `install.yaml`; quick start (CUJ 1);
    consumer contract (ConfigMap keys, pin `FGA_MODEL_ID`, apply the CRs in a
    unit that the backend's unit depends on); support matrix; uninstall order (delete CRs first);
    related projects (the three community operators, named without claims
    about them until audited).

##### 55. `docs/consumer-guide.md` (Create)

*   **Type / Scope**: User guide.
*   **Proposed Changes**: Recommended layout: the CRs in their own GitOps unit,
    the backend in a second unit that depends on it (Flux `dependsOn` with
    health checks, Argo CD sync waves and health); with plain `kubectl`,
    `kubectl wait --for=condition=Ready` on the CRs before applying the
    backend; model upgrade procedure
    (CUJ 2) and when to delete an old `FGAModel`; splitting more than 50
    tuples; business rules through the example policy; OpenFGA identifiers are
    case-sensitive.

##### 56. `docs/security.md` (Create)

*   **Type / Scope**: Threat model.
*   **Proposed Changes**: The Security model section, plus the recommendation
    to enable authentication on every reachable OpenFGA server.

##### 57. `docs/operations.md` (Create)

*   **Type / Scope**: Operations guide.
*   **Proposed Changes**: Condition and reason reference with the action for
    each; pinning the store ID; adoption and admin reservations; restore
    procedure (CUJ 3) and `LedgerRebuilt`; removing `Delete` from Git when an `FGAStore` is refused after a rebuild; the skip-remote-cleanup annotation;
    emergency removal of a bootstrap tuple through Git; metrics and suggested
    alerts; deleting the CRDs deletes every claim.

##### 58. `docs/api-reference.md` (Create, generated)

*   **Type / Scope**: API reference.
*   **Proposed Changes**: Output of `make api-docs`.

### Verification Plan

*   **Compilation/Build**: `make build docker-build`; `make manifests generate`
    leaves the tree clean.
*   **Unit Tests**: `make test` (unit and envtest).
*   **Static Analysis & Linting**: `make lint` (golangci-lint with the
    `depguard` rule), `make helm-lint`, `make helm-check`.
*   **Test Coverage Requirement**: 85% line coverage on `internal/model`,
    `internal/tuples`, `internal/claims`, `internal/status`; every condition
    reason covered by at least one envtest case.
*   **E2E/Integration**: `make test-e2e` on kind (Kubernetes 1.33) against
    OpenFGA v1.10.x (CUJ 1 to 6, V3 to V5) and v1.9.5 (version probe).

--------------------------------------------------------------------------------

*Drafted with EGM*
