# FGA Topology Operator (`openfga.kraftr.io/v1alpha1`)

*   **Author:** Cedric Moulard
*   **Status:** Approved (2026-12-07), after review: scope reduced for v1 and
    implementation-readiness re-audit findings fixed.
*   **Date:** 2026-12-07

--------------------------------------------------------------------------------

## Overview

A Kubernetes operator, written in Go with Kubebuilder and controller-runtime,
that creates and reconciles the initial state a backend needs on an existing
OpenFGA server: a store, the exact authorization model versions the backend was
written against, and up to 50 bootstrap tuples per `FGATupleSet`
(administrators, groups, validators). Teams declare this state as custom
resources in Git and apply it with their GitOps tool (Flux, Argo CD) or
`kubectl apply`.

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
Jobs running `curl` or the `fga` CLI. These approaches have four failures:

*   **No ongoing correction.** A script runs once. If a bootstrap tuple is
    deleted on the server, or the model is overwritten, nothing restores it.
*   **No readable status.** A GitOps tool cannot tell whether the store, model
    and tuples exist and match Git, so it cannot hold the backend until they do.
*   **Unstable identity.** OpenFGA allows several stores with the same name, so a
    backend cannot find its store by name. A script that re-runs after a failure
    or a cluster restore can create a second, empty store and point the backend
    at it; the backend then no longer sees any runtime tuple of the original
    store.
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
    the same model IDs. The operator never creates a second store.
*   **G3. Readiness consumers can wait on.** Every kind reports kstatus-compliant
    conditions (`Ready` with `observedGeneration`, `Reconciling`, `Stalled`;
    see the [kstatus conventions](https://github.com/kubernetes-sigs/cli-utils/blob/master/pkg/kstatus/README.md)).
    `Ready=True` means the current generation has converged on the server.
    `kubectl wait --for=condition=Ready`, Flux health checks and `dependsOn`,
    and Argo CD health checks work without custom scripts. A server outage is
    reported in a separate `ServerReachable` condition and does not turn an
    already converged object to `Ready=False` or `Reconciling=True`.
*   **G4. One exact model ID per version.** Each `FGAModel` is immutable and
    publishes its own ConfigMap with `FGA_API_URL`, `FGA_STORE_ID` and
    `FGA_MODEL_ID`. During an upgrade, pods of the old version keep the old
    model ID and pods of the new version read the new one.
*   **G5. One owner per store within a namespace.** Two `FGAStore` objects in
    one namespace that use the same `FGAServer` cannot resolve to the same
    store ID: the newer one is refused with `StoreIdConflict`. Isolation
    between namespaces that share an OpenFGA server is not in v1 (see Future
    Improvements); the Security model states what follows from that.
*   **G6. Deletes only what Git removed.** The operator never deletes a store or
    a model. It deletes a tuple only when that tuple was declared in an
    `FGATupleSet`, was applied by it, and was later removed from that set's
    spec while no other `FGATupleSet` on the same store still declares it.
    Deleting a custom resource leaves the server unchanged.
*   **G7. Validation without webhooks.** Schema rules use CEL in the CRDs.
    Business rules on tuples (for example lowercase identifiers) are written by
    the cluster admin as a `ValidatingAdmissionPolicy`. Errors found only by the
    server appear as conditions with the server's message.
*   **G8. Stated support matrix.** Kubernetes 1.30 or later, OpenFGA server
    v1.10.0 or later with the default write limit of 100 tuple keys per
    `Write`. An older server is reported as `UnsupportedServerVersion` on the
    first tuple write that fails because it ignored the conflict options (V2).
    A tuple set on such a server can report `Ready=True` once before that.

## Non-Goals

*   Deploying, upgrading or configuring OpenFGA servers. The official Helm chart
    covers this.
*   Ordering the backend's startup, or restarting its pods when a model changes.
    The operator publishes the conditions and ConfigMaps; the consumer's GitOps
    layout and Deployment decide how to use them.
*   Network topology between the operator and the servers (network policies,
    firewalls). This is the installer's concern.
*   Protecting an OpenFGA server from callers that can reach it. A tenant can
    point an `FGAServer` at any URL the operator can reach; the target server's
    authentication and the network must refuse it.
*   Isolation between namespaces that use the same OpenFGA server, and
    isolation against anyone who holds credentials for that server.
*   Removing anything from the server when a custom resource is deleted. v1
    keeps everything (`Retain` only).
*   Sharing a store between namespaces. A store is used only in the namespace of
    its `FGAStore`.
*   Runtime tuples written by applications.
*   Conditional tuples (tuples with a `condition`) in `FGATupleSet`.
*   Checking a new model against existing tuples. The operator relies on the
    server's validation of the tuples it declares.
*   Modular models (`fga.mod`) and models read from a ConfigMap. v1 accepts
    inline DSL or JSON only.
*   An admin UI.
*   SpiceDB or any other engine, and any generic multi-engine API.

## Open Questions

None. Scope deferred from v1 is listed under "Future Improvements".

## Verified upstream behaviour

Checked against the upstream sources on 2026-12-07. Each item names its
source.

*   **V1. Conflict options in the Go SDK.** `openfga/go-sdk` exposes
    `ClientWriteOptions.Conflict{OnDuplicateWrites, OnMissingDeletes}` since
    v0.7.3 (CHANGELOG, PR #229), with values `error` and `ignore`; at v0.8.4
    the types are in `client/client.go`. In the default transaction mode
    (`Transaction` unset or `Disable: false`), `client.Write` sends one HTTP
    request holding all writes and deletes (`client/client.go`,
    `WriteExecute`). Consequence: the operator pins go-sdk v0.8.4 and never
    sets `Transaction.Disable`, which would split the request into non-atomic
    chunks of 1.
*   **V2. Why v1.10.0 is the minimum.** `on_duplicate` and `on_missing` were
    introduced in OpenFGA v1.10.0 (PRs #2663 and #2681;
    `pkg/server/commands/write.go` at v1.10.0 reads them, v1.9.5 does not).
    An older server's HTTP gateway drops unknown fields without error
    (grpc-gateway v2.27.1 default `UnmarshalOptions{DiscardUnknown: true}`),
    so the first `Write` succeeds and the next one fails on a tuple that
    already exists or no longer exists. That failure is how the operator
    detects an older server (G8).
*   **V3. Writes and deletes of one `Write` must be disjoint.**
    `validateNoDuplicatesAndCorrectSize` keys deletes and writes together by
    user, relation and object, and returns `DuplicateTupleInWrite` on any
    repeat. The operator's writes (declared tuples) and deletes (applied
    tuples no longer declared) are disjoint by construction.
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
    message itself. Consequence, checked by source reading and to be confirmed
    by the e2e check in item 43 (Postgres datastore): a model read back from the
    server is expected to hash
    the same as the compiled input, provided both sides go through the same
    `openfgav1` types and `schema_version` is filled before hashing. The
    operator therefore reads and writes models with `openfgav1` messages and
    `protojson` over HTTP, not with go-sdk's generated structs, which could
    drop a field the SDK does not model.
*   **V6. go-sdk accepts a custom HTTP client together with credentials.**
    Fixed in go-sdk v0.8.2 ("process credentials when custom HTTPClient is
    provided", #276). At v0.8.4 (commit `6d1d4ac`), `api_client.go` keeps the
    custom `HTTPClient` and adds an API token as a default header;
    `credentials/credentials.go` puts the custom client in the context under
    `oauth2.HTTPClient`, so the client-credentials token request also goes
    through it and a custom CA applies to the token issuer.
*   **V7. Store metadata and name filter.** The `Store` message has `id`,
    `name`, `created_at` (required), `updated_at` and `deleted_at`
    (`openfga/api` commit `c0650ce`, `openfga/v1/openfga.proto`). `ListStores`
    accepts an optional exact-match `name` filter since OpenFGA v1.8.3
    (PR #2103).
*   **V8. Kubebuilder v4.16.0 scaffold.** Released 2026-09-10 (commit
    `4d01fcd`); evidence in `testdata/project-v4`. `init` generates
    `cmd/main.go`, `go.mod`, `Makefile`, `Dockerfile`, `.dockerignore`,
    `.gitignore`, `README.md`, `AGENTS.md`, `.golangci.yml`, `.custom-gcl.yml`,
    `hack/boilerplate.go.txt`, `PROJECT`, `test/e2e/{e2e_suite_test,e2e_test}.go`,
    `test/utils/utils.go`, `.github/workflows/{lint,test,test-e2e}.yml`,
    `.devcontainer/`, `config/{default,manager,network-policy,prometheus,rbac}`
    (including `metrics_auth_role`, its binding and `metrics_reader_role`).
    `create api --resource --controller` adds `api/v1alpha1/<kind>_types.go`,
    `groupversion_info.go`, `zz_generated.deepcopy.go`,
    `internal/controller/<kind>_controller.go` and `_controller_test.go`,
    `suite_test.go`, `config/crd/`, `config/rbac/<kind>_{admin,editor,viewer}_role.yaml`
    and `config/samples/openfga_v1alpha1_<kind>.yaml`.
*   **V9. Kubebuilder Helm plugin.** `helm/v2-alpha` exists at v4.16.0
    (`pkg/plugins/optional/helm/v2alpha`; `helm/v1-alpha` is deprecated). It
    builds `dist/chart/` from `dist/install.yaml`, puts CRDs in
    `templates/crd/` so `helm upgrade` updates them, includes the metrics-auth
    RBAC, and can be re-run; `Chart.yaml`, `values.yaml` and a few helper files
    are kept unless `--force` is passed. Both Helm plugins are alpha.
*   **V10. controller-gen does not support generic types.** controller-tools
    v0.23.0 (`pkg/crd/schema.go`, `typeToSchema`) has no case for type
    parameters; issues #756 and #844 were closed as not planned.
*   **V11. Store-scoped access control is experimental.** Introduced in
    OpenFGA v1.7.0 (#1913), still behind `--experimentals enable-access-control`
    at v1.23.0, OIDC only, and documented as not recommended for production
    ([docs](https://openfga.dev/docs/getting-started/setup-openfga/access-control)).
    Without it, a preshared key or client credential can act on every store of
    the server.
*   **V12. Modular models.** `openfga/language` `pkg/go` v0.3.2 provides
    `transformer.TransformModuleFilesToModel` and `transformer.TransformModFile`.
    Schema 1.2 models are accepted by default since OpenFGA v1.5.3 (#1520).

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

*   **Given**: CUJ 1 completed with `spec.storeId` pinned; the cluster is lost
    and rebuilt; Git is re-synced. No `status` survives.
*   **When**: the operator reconciles.
*   **Then**: `FGAStore` finds the pinned ID with `GetStore`. `FGAModel` finds
    its model on the server by hash and reuses `M1`. `FGATupleSet` re-sends
    every declared tuple with `on_duplicate: ignore`, which changes nothing,
    and records them in `status.applied`. No store, model or tuple is created
    or deleted. Limit: a tuple removed from Git in the same sync that rebuilds
    the cluster is not in any `status.applied`, so it stays on the server
    (`docs/operations.md`, item 52, gives the manual removal).

### CUJ 4: Revoking a bootstrap administrator

*   **Given**: CUJ 1 completed; `shop-admins` declares `user:alice` as `admin`
    of `api:shop`; no other `FGATupleSet` on the store declares it.
*   **When**: a commit removes that entry from `shop-admins`.
*   **Then**: the next reconcile sends one `Write` that re-sends the remaining
    tuples and deletes `user:alice admin api:shop` (`on_missing: ignore`).
    `shop-admins` returns to `Ready=True`; Event `TuplesApplied` reports one
    delete. If another `FGATupleSet` on the store still declares the tuple,
    it is not deleted.

### CUJ 5: Application removed

*   **Given**: namespace `preview-42` with an `FGAServer`, an `FGAStore`, an
    `FGAModel` and an `FGATupleSet`; the OpenFGA server is up or down.
*   **When**: the namespace is deleted.
*   **Then**: the CRs are deleted at once: no kind carries a finalizer, and the
    operator makes no call to the server. The published ConfigMaps go with
    their CRs (owner references). The store, its models and its tuples stay
    on the server. An operator who wants them gone deletes the store by hand
    (`fga store delete --store-id <id>`), as `docs/operations.md` describes.

## Technical Plan (Architecture)

### Components

One controller-runtime manager runs four reconcilers, one per kind.

```text
            ┌──────────────────────── operator (1 Deployment, leader-elected) ───────────────────────┐
            │                                                                                          │
 Git ──►    │  FGAServer ──► FGAStore ──► FGAModel ──► FGATupleSet      (one reconciler each)         │
 kube-API   │      │            │            │              │                                         │
            │      ▼            ▼            ▼              ▼                                         │
            │   ┌──────────── internal/openfga.Client (narrow interface, go-sdk behind it) ─────────┐  │
            │   └──────────────────────────────────────┬─────────────────────────────────────────────┘  │
            └──────────────────────────────────────────┼────────────────────────────────────────────────┘
                                                       ▼  HTTP(S), auth: none | preshared key | OIDC client credentials
                                                existing OpenFGA server(s) ≥ v1.10.0

 Published to the namespace:  ConfigMap (FGAStore)  : FGA_API_URL, FGA_STORE_ID
                              ConfigMap (FGAModel)  : FGA_API_URL, FGA_STORE_ID, FGA_MODEL_ID
```

Internal packages keep Kubernetes plumbing apart from the OpenFGA client:

*   `api/v1alpha1`: the four kinds, with CEL rules as kubebuilder markers.
*   `internal/controller`: one reconciler per kind, and the field indexes.
*   `internal/openfga`: a narrow `Client` interface used by the reconcilers, its
    go-sdk implementation, error classification, the client cache, and an
    in-memory fake for tests. No multi-engine abstraction.
*   `internal/model`: compiles DSL (`openfga/language` transformer) or JSON
    (`protojson.Unmarshal`) into an `openfgav1.AuthorizationModel`, and computes
    its hash.
*   `internal/tuples`: pure tuple logic (which tuples to write and delete).
*   `internal/status`: kstatus condition helpers (`Ready`, `Reconciling`,
    `Stalled`, `ServerReachable`), written locally on
    `k8s.io/apimachinery/pkg/api/meta` (`SetStatusCondition` and related).
    `github.com/fluxcd/pkg/runtime` is not used: it brings 26 direct
    dependencies, including its own controller-runtime version.
*   `internal/publish`: ConfigMap publication with server-side apply.

### Common behaviour of every kind

*   **Conditions.** `Ready` (with `observedGeneration`), `Reconciling`,
    `Stalled`, and `ServerReachable` on every kind.
    *   `Ready=True`: the current generation has converged on the server.
    *   `Reconciling=True`: work on the current generation is in progress or
        will be retried after a transient error, and the generation has not
        converged yet.
    *   `Stalled=True`: a human must act (conflict, invalid input, unsupported
        server). The reason is the same as `Ready`'s.
    *   `ServerReachable=False`: the operator got no usable answer from the
        server: a transport error or timeout, a 429 or 5xx, a 401 or 403, or
        a missing or unreadable credential Secret. When the object had already
        converged (`Ready` True with `observedGeneration` equal to
        `metadata.generation`), only `ServerReachable` changes: `Ready` stays
        True and `Reconciling` stays False, so an OpenFGA outage does not block
        unrelated deploys that wait on `Ready` or on kstatus. The full mapping
        is in "Condition reasons".
    *   `StoreIdNotPinned` (on `FGAStore` only) is informational and never
        affects `Ready`.
*   **Resync.** Every reconcile returns `RequeueAfter: --resync-interval`
    (default 5 min) to detect drift. Transient errors use controller-runtime's
    exponential backoff.
*   **Server-side effect first, then status.** Every call is idempotent or
    preceded by a read, so a crash between a call and the status write is
    repaired on the next pass.
*   **Credentials.** Secrets are read through the uncached `APIReader` on
    every reconcile that needs a client. The operator neither caches nor
    watches Secrets, has no `list` or `watch` permission on them, and never
    writes them. OpenFGA clients are cached per server object, keyed by its
    UID, its `generation` and the `resourceVersion` of every Secret it
    references (credentials and CA). A rotated Secret is therefore used from
    the next reconcile of any object on that server, at most one
    `--resync-interval` after the rotation.
*   **Server resolution.** The store, model and tuple-set reconcilers resolve
    their `FGAServer` through one shared helper: read the server, read its
    Secrets through `APIReader`, get the client from the factory. A missing
    server gives `ServerNotFound`.
*   **ConfigMap publication.** Opt-in through
    `spec.publishConnection.configMap.name`. Written with server-side apply
    (field manager `fga-topology-operator`), a controller `ownerReference` to
    the CR (so it is deleted with the CR) and the label
    `openfga.kraftr.io/managed-by: fga-topology-operator`. The ConfigMap
    cache is restricted to that label, so a cache miss does not prove the
    name is free: it is confirmed with one uncached `APIReader` GET.
    *   Not found: created with a non-forced apply. If another writer
        created it in between, the apply conflict is reported as
        `ConfigMapApplyConflict` and retried.
    *   Found with a controller `ownerReference` to this CR (same UID):
        applied with `force: true`, so manual edits are overwritten.
    *   Found without it, labeled or not: not touched, `Ready=False`,
        reason `ConfigMapConflict`. Deleting the CR never deletes it.

    Residual case: a ConfigMap created by someone else between the GET and
    the first apply, with exactly the same keys and values, is shared
    rather than refused. A published ConfigMap is never emptied on error.
*   **Deletion.** No kind carries a finalizer. Deleting a CR makes no call to
    the server: stores, models and tuples stay. Published ConfigMaps are
    removed by garbage collection through their `ownerReference`. Objects
    whose `FGAServer`, `FGAStore` or `FGAModel` is gone report
    `ServerNotFound`, `StoreNotReady` or `ModelNotReady`.

### Condition reasons

Every status write sets `Ready`, `Reconciling`, `Stalled` and
`ServerReachable`. "Converged" means `Ready` is True and its
`observedGeneration` equals `metadata.generation` when the pass starts.

*   When `Ready` is True, `Reconciling` and `Stalled` are False with reason
    `Succeeded`.
*   When `Reconciling` is True, `Stalled` is False with the same reason as
    `Ready`, and the reverse.
*   `ServerReachable` is True with reason `Succeeded` after a successful
    server call. A pass that makes no server call leaves it unchanged; it
    starts as Unknown with reason `Progressing`.
*   A Warning Event (reason = the condition reason) is emitted when an
    object enters a reason marked "yes", not on every pass.
*   "error" means the reconciler returns an error (controller-runtime
    exponential backoff); "resync" means `RequeueAfter: --resync-interval`.
*   `StoreIdNotPinned` (`FGAStore` only) is True with reason
    `StoreIdNotPinned` while `spec.storeId` is empty, never affects the
    other conditions, and is removed once the ID is pinned.

| Reason | Kinds | Ready | Reconciling | Stalled | ServerReachable | Return | Warning |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `Succeeded` | all | True | False | False | True | resync | no |
| `Progressing` (start of a pass on a new generation; replaced by the pass result) | all | False | True | False | unchanged | none | no |
| `ServerUnreachable` (transport error, timeout, 429 or 5xx) | all | False, unchanged if converged | True, False if converged | False | False | error | yes |
| `Unauthenticated` (401 or 403) | all | False, unchanged if converged | True, False if converged | False | False | error | yes |
| `SecretUnavailable` (Secret or key missing, CA does not parse) | all | False, unchanged if converged | True, False if converged | False | False | error | yes |
| `UnexpectedResponse` (response outside the rules of item 26) | all | False | True | False | unchanged | error | yes |
| `ServerNotFound` | `FGAStore`, `FGAModel`, `FGATupleSet` | False | True | False | unchanged | resync (watches requeue earlier) | no |
| `StoreNotReady` | `FGAModel` | False | True | False | unchanged | resync (watch on `FGAStore`) | no |
| `ModelNotReady` | `FGATupleSet` | False | True | False | unchanged | resync (watch on `FGAModel`) | no |
| `ConfigMapApplyConflict` (another writer created the ConfigMap between the read and the first apply) | `FGAStore`, `FGAModel` | False | True | False | unchanged | error | no |
| `ConfigMapConflict` (a ConfigMap with that name lacks this CR's controller `ownerReference`) | `FGAStore`, `FGAModel` | False | False | True | unchanged | resync | yes |
| `StoreNameConflict` | `FGAStore` | False | False | True | True | resync | yes |
| `StoreNotFound` | `FGAStore` | False | False | True | True | resync | yes |
| `StoreIdConflict` | `FGAStore` | False | False | True | unchanged | resync (watch on `FGAStore`) | yes |
| `InvalidModel` | `FGAModel` | False | False | True | unchanged | resync | yes |
| `ModelRejected` | `FGAModel` | False | False | True | True | resync | yes |
| `ModelNotFound` | `FGAModel` | False | False | True | True | resync | yes |
| `InvalidTuple` | `FGATupleSet` | False | False | True | True | resync | yes |
| `WriteLimitExceeded` | `FGATupleSet` | False | False | True | True | resync | yes |
| `UnsupportedServerVersion` | `FGATupleSet` | False | False | True | True | resync | yes |

### `FGAServer`

A connection to an existing OpenFGA server.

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
status:
  observedGeneration: 3
  conditions: [...]
```

*   Every Secret reference is in the object's namespace.
*   **CEL:** `endpoint` and `clientEndpoint` are URLs with scheme `http` or
    `https`; exactly one auth method.
*   **Reconcile:** build the client, then:
    1.  call `ListStores` with page size 1 to check reachability and
        authentication (`ServerReachable`, reason `Unauthenticated` on 401/403);
    2.  `Ready=True` when it passes for the current generation.

    The server version is not checked here (G8, V2).

### `FGAStore`

The owner of one OpenFGA store.

```yaml
spec:
  serverRef: {name: openfga}                    # an FGAServer in the same namespace; immutable
  name: shop                                    # store name on the server; immutable
  storeId: 01HV...                              # optional; unset→set allowed, then immutable
  publishConnection: {configMap: {name: shop-fga}}
status:
  observedGeneration: 2
  storeId: 01HV...
  conditions: [...]
```

*   **CEL:** `serverRef` and `name` immutable (`self == oldSelf` on each);
    `storeId` set-once through the spec rule `!has(oldSelf.storeId) ||
    (has(self.storeId) && self.storeId == oldSelf.storeId)`, which also
    refuses removing it; `storeId` matches the ULID pattern
    `^[0-9A-HJKMNP-TV-Z]{26}$`.
*   **Reconcile:**
    1.  Resolve the server (`ServerNotFound` if it is missing).
    2.  Target ID = `spec.storeId`, else `status.storeId`.
    3.  **Target ID known.** `GetStore`; a 404 gives `StoreNotFound` (the
        operator never recreates a store for a known ID). If `spec.storeId`
        differs from `status.storeId`, emit Event `StoreAdopted`.
    4.  **No target ID.** `ListStores` with the `name` filter (V7), paging
        through every result, and compare names on the client side too. Any
        store with that name gives `StoreNameConflict`, listing the IDs found.
        Otherwise `CreateStore`, write `status.storeId` at once, and emit Event
        `StoreCreated`. A crash between `CreateStore` and the status write
        leads, on the next pass, to `StoreNameConflict` naming the new store:
        the author pins it.
    5.  **One owner per namespace.** List the `FGAStore` objects of the
        namespace with the same server and resolved store ID (field index
        `storeKey` = `<serverRef.name>/<spec.storeId or status.storeId>`). If an
        older one exists (creation time, then name), this object gets
        `Ready=False`, `Stalled=True`, reason `StoreIdConflict`, naming it, and
        publishes nothing.
    6.  If `spec.storeId` is empty, set condition `StoreIdNotPinned`
        (status True; never affects `Ready`) with the ID to copy.
    7.  Publish the ConfigMap (`FGA_API_URL`, `FGA_STORE_ID`). `Ready=True`.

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
  observedGeneration: 1
  storeId: 01HV...
  modelId: 01HW...
  modelHash: sha256:...
  conditions: [...]
```

*   `dsl` and `json` are strings with `maxLength` 262144 (256 KiB), under the
    default etcd request limit of 1.5 MiB.
*   **Reconcile:**
    1.  Wait for the `FGAStore` to be `Ready` (`StoreNotReady` otherwise).
    2.  Compile: DSL through `openfga/language`, JSON through
        `protojson.Unmarshal`; an empty `schema_version` is set to `1.1`, as
        the server does (V5). A compile error gives `InvalidModel` with the
        parser's message.
    3.  Hash: `proto.Marshal` with `Deterministic: true` on a message holding
        only `schema_version`, `type_definitions` and `conditions`, then
        SHA-256.
    4.  If `status.storeId` differs from the store's current ID (the store was
        pinned to another ID), clear `status.modelId` and `status.modelHash`,
        emit Event `StoreChanged`, and continue at step 5. Otherwise, if
        `status.modelId` is set, check the ID still exists with
        `ReadAuthorizationModel` and stop. For a given store, the published
        model ID never changes, even if a library upgrade changes the hash.
    5.  Otherwise page through `ReadAuthorizationModels`, hash each, and reuse
        the ID of a match (Event `ModelReused`). If none matches,
        `WriteAuthorizationModel`; a server rejection gives `ModelRejected` with
        the server's message (Event `ModelPublished` on success, with the ID).
        At worst, a hash change between library versions after a status loss
        writes one duplicate model with the same meaning.
    6.  Publish the ConfigMap (`FGA_API_URL`, `FGA_STORE_ID`, `FGA_MODEL_ID`).
        `Ready=True`.
*   A 404 on `status.modelId` in step 4 gives `Ready=False`, `Stalled=True`,
    reason `ModelNotFound`: the published ID must not change silently.
*   The model stays on the server after deletion: OpenFGA has no delete API for
    models.

### `FGATupleSet`

Bootstrap tuples, written against one model version.

```yaml
spec:
  modelRef: {name: shop-v1}          # an FGAModel in the same namespace; mutable
  tuples:                            # maxItems: 50; list map keyed on user, relation, object
    - user: user:alice@example.com
      relation: admin
      object: api:shop
    - user: group:ops#member
      relation: validator
      object: api:shop
status:
  observedGeneration: 4
  storeId: 01HV...
  modelId: 01HW...
  applied: [{user, relation, object}]   # declared tuples at the last successful Write
  appliedCount: 12                      # len(applied), for the printer column
  conditions: [...]
```

*   **Schema:** `maxItems: 50`; `x-kubernetes-list-type: map` with keys
    `user`, `relation` and `object`, so the API server rejects duplicates at no
    CEL cost; `maxLength: 512` on each field (an upper bound; the server
    enforces its own limits and reports `InvalidTuple`). **Patterns**
    (OpenAPI `pattern`, no CEL cost): `object` matches
    `^[^\s:#@]+:[^\s#@]+$`; `relation` matches `^[^\s:#@]+$`; `user`
    matches `^[^\s:#@]+:(\*|[^\s#]+(#[^\s:#@]+)?)$` (`type:id`, `type:*` or
    `type:id#relation`). Business rules
    (lowercase, allowed domains) are not here: the project ships an example
    `ValidatingAdmissionPolicy` instead.
*   **Why 50.** Every reconcile re-sends all declared tuples, so one `Write`
    holds up to 50 writes plus up to 50 deletes (the applied tuples removed
    since the last pass), within the server's default limit of 100 tuple keys
    (V4). This keeps one atomic `Write` per reconcile. More than 50 bootstrap
    tuples are split across several `FGATupleSet` objects.
*   **Reconcile:**
    1.  Wait for the `FGAModel` to be `Ready` (`ModelNotReady` otherwise). The
        store comes from the model.
    2.  **Other sets on the store.** List the `FGAModel` objects of the store
        (index `spec.storeRef.name`), then the `FGATupleSet` objects that
        reference them (index `spec.modelRef.name`). This covers sets that have
        no status yet. Their declared tuples form the "declared elsewhere" set.
    3.  **Build one `Write`,** pinned to `authorization_model_id` = the model's
        `status.modelId`:
        *   `writes`: every declared tuple, with `on_duplicate: ignore`. The
            server validates each one against the model before applying
            `ignore`, so a `modelRef` change re-validates them all, and a tuple
            deleted on the server by hand is written again (drift healing).
        *   `deletes`: tuples in `status.applied` that are no longer declared
            and are not declared elsewhere, with `on_missing: ignore`. If
            `status.storeId` differs from the model's store ID, `status.applied`
            is treated as empty, so no delete is sent to the new store.
        *   If both lists are empty, no `Write` is sent (OpenFGA rejects an
            empty one) and the pass continues at step 5.
    4.  Errors: a server validation error gives `InvalidTuple` with the
        server's message; nothing is applied (the `Write` is atomic). An
        `ExceededEntityLimit` error gives `WriteLimitExceeded` (Stalled): the
        server's `max-tuples-per-write` is below 100 (V4). A "tuple already
        exists" or "tuple does not exist" error means the server ignored the
        conflict options: `UnsupportedServerVersion` (Stalled, V2).
    5.  Set `status.applied` to the declared tuples, `status.appliedCount` to
        their number, `status.storeId` and `status.modelId`.
        `Ready=True`. Event `TuplesApplied` with counts written and deleted.
*   **Limits.** A tuple removed from Git at the same time as `status` is lost
    is not deleted (CUJ 3). Deleting the `FGATupleSet` itself leaves its
    tuples on the server; to revoke a tuple, remove it from the spec first
    (CUJ 4). A tuple that an application also wrote at runtime is deleted when
    it is removed from the spec, because the operator cannot tell the two
    apart.

### Security model

*   **What the operator guarantees.** Within one namespace and one
    `FGAServer`, a store has one `FGAStore` (G5). The operator never copies a
    credential to another namespace, and never deletes a store or a model.
*   **What it does not guarantee.**
    *   OpenFGA preshared keys and client credentials are server-wide: anyone
        who holds them can act on every store of that server, with or without
        this operator. Store-scoped access control exists only as an
        experimental OIDC-only server feature (V11) and is not used by v1.
    *   Two namespaces with credentials for the same server can both reference
        the same store ID. The operator does not detect this across
        namespaces.
    *   A tenant can point an `FGAServer` at any URL the operator can reach,
        including another tenant's OpenFGA server. The operator does not
        filter endpoints. That server's authentication and the network must
        refuse the call. The documentation recommends authentication on every
        server reachable by the operator.
    *   `StoreNameConflict` reveals that a store with that name exists on the
        server.
*   **Operator RBAC.** One ClusterRole, generated from `+kubebuilder:rbac`
    markers (item 38), with exactly these rules:

    | API group | Resources | Verbs |
    | --- | --- | --- |
    | `openfga.kraftr.io` | `fgaservers`, `fgastores`, `fgamodels`, `fgatuplesets` | get, list, watch |
    | `openfga.kraftr.io` | the same four, `/status` | get, update, patch |
    | `openfga.kraftr.io` | the same four, `/finalizers` | update |
    | `""` | `configmaps` | get, list, watch, create, update, patch, delete |
    | `""` | `secrets` | get |
    | `""` | `events` | create, patch |
    | `events.k8s.io` | `events` | create, patch |

    `/finalizers` is needed only to set `blockOwnerDeletion` on the
    `ownerReference` of published ConfigMaps; the operator adds no finalizer.
    Secrets have no `list`, `watch` or write verb. Events are granted in both API groups so either recorder API of item 16 works. Leader election uses a
    namespaced Role on `coordination.k8s.io/leases` in the operator's
    namespace.
*   **Shipped tenant roles.** Aggregated ClusterRoles `openfga-edit` and
    `openfga-view` (labels `rbac.authorization.k8s.io/aggregate-to-edit` and
    `-view`) cover the main resources of the four kinds, not their `/status`.

### Observability

*   **Events:** `StoreCreated`, `StoreAdopted`, `ModelPublished` and
    `ModelReused` (with the ID), `StoreChanged`, `TuplesApplied` (counts), and
    one Warning Event when an object enters a reason marked "yes" in
    "Condition reasons".
*   **Printer columns:** `FGAServer`: endpoint, Ready, age. `FGAStore`: store
    ID, Ready, age. `FGAModel`: store ID, model ID, Ready. `FGATupleSet`:
    model, applied count, Ready.
*   **Short names and category:** `fgasrv`, `fgastore`, `fgamodel`,
    `fgatuples`; all in `categories: [openfga]`.
*   **Metrics** (controller-runtime registry):
    `fga_topology_operator_requests_total{server, method, code}` (`server` =
    `<namespace>/<name>` of the `FGAServer`) and
    `fga_topology_operator_last_success_timestamp_seconds{kind, namespace, name}`.
    The documentation gives two alerts: any object with reason
    `StoreNameConflict` or `StoreIdConflict` for 15 minutes, and a last success
    older than 3 × the resync interval.

### Versioning

*   `v1alpha1`, no conversion webhook. A shape change between alpha versions is
    a breaking change with a documented manual migration.
*   Kept stable from the first release: `FGAStore.spec.storeId` and the
    ConfigMap keys.
*   Support: Kubernetes 1.30 or later (CRD validation rules with `oldSelf` are
    GA since 1.29; the example `ValidatingAdmissionPolicy` needs the GA API of
    1.30); OpenFGA server v1.10.0 or later, with `max-tuples-per-write` at 100
    or more (the default).

## Alternatives Considered

### Approach: why an operator

#### Alternative A1: An idempotent CLI run as a Helm hook or Job

The `fga` CLI, or a small program that compares the model with the server
before writing, run as a pre-install/pre-upgrade hook.

*   **Pros**: ordering for free through hook semantics; no long-running
    component; little code.
*   **Cons**: runs once per deploy, so nothing corrects drift between deploys;
    no status a GitOps tool can read; Argo CD and Flux handle Helm hooks
    differently.
*   **Reason for Rejection**: Rejected by author: no continuous drift
    correction and no status readable by GitOps tools.

#### Alternative A2: The official OpenFGA Terraform provider, through a Terraform controller

*   **Pros**: store, model and tuple resources already exist, with plan and
    diff.
*   **Cons**: Terraform state to store, lock and protect; a second
    reconciliation engine in the cluster.
*   **Reason for Rejection**: Rejected by author: Terraform state and a second
    engine for a few objects per application.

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
*   **Cons**: the four failures listed in "The Problem".
*   **Reason for Rejection**: Rejected by author: they have the four failures
    listed in "The Problem".

#### Alternative A5: Reuse or extend an existing community operator

Audited on 2026-12-07 from each repository's source:

| Repository | Language | Last commit | Stars | License | Stores | Models | Tuples | IDs to ConfigMap | Conditions |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| [ZEISS/openfga-operator](https://github.com/ZEISS/openfga-operator) | Go | 2026-11-30 | 3 | Apache-2.0 | yes | yes | no | no (Deployment env through annotations) | no (Phase field) |
| [nico151999/openfga-operator](https://github.com/nico151999/openfga-operator) | Go (fork of ZEISS) | 2026-09-02 | 0 | Apache-2.0 | yes | yes | yes | no | yes |
| [3schwartz/fga-operator](https://github.com/3schwartz/fga-operator) | Go | 2024-12-11 | 9 | MIT | yes | yes | no | no (model ID into labelled Deployments) | no (State field) |
| [Sathiyaraman-M/OpenFGA-Operator](https://github.com/Sathiyaraman-M/OpenFGA-Operator) | C# (KubeOps) | 2026-06-23 | 1 | MIT | yes | yes | yes | no | yes |
| [canonical/openfga-operator](https://github.com/canonical/openfga-operator) | Juju charm | 2026-12-07 | 5 | Apache-2.0 | no (deploys the server) | no | no | no | n/a |

The yes/no values come from source searches; only the ConfigMap writes and the
ZEISS environment injection were confirmed by reading the code.

*   **Pros**: existing code and users.
*   **Cons**: none publishes the store and model IDs to a ConfigMap per model
    version (G4), and none covers G1-G6 together. The closest in features,
    `nico151999/openfga-operator`, is a fork with no users; the other one with
    tuples is written in C#.
*   **Reason for Rejection**: Rejected by author: extending any of them means
    replacing its model-publication approach (G4) and its identity handling
    (G2), which is most of this design. The README names them and states the
    differences.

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
    are not wanted. A store is used only in the namespace of its `FGAStore`.

#### Alternative S5: Isolation between namespaces on a shared server in v1

A cluster-scoped `ClusterFGAServer` restricted to `allowedNamespaces`, and a
cluster-scoped `FGAStoreClaim` lock per (server object, store ID), with admin
reservations for adoption.

*   **Pros**: one store has one owner namespace through a shared server
    object; tenants never see the shared server's credentials.
*   **Cons**: two more kinds and a lock protocol (create, bind, release,
    reserve). The protection covers only what the operator does: OpenFGA
    credentials are server-wide (V11), so a tenant with credentials can still
    act on any store. No tenant on a shared server exists today.
*   **Reason for Rejection**: Rejected by author for v1; recorded under
    Future Improvements. Both kinds can be added later without a breaking
    change.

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
after `startedAt` (the `Store` message carries `created_at`, V7).

*   **Pros**: recovers from a crash without a human.
*   **Cons**: lost with the rest of the status; ambiguous when another store of
    the same name appears in the window; extra code.
*   **Reason for Rejection**: Rejected by author: the window lies between one
    `CreateStore` response and one status update; `StoreNameConflict` and a
    manual pin cover it.

### Models

#### Alternative M1: Fold the model into `FGAStore`, or one combined kind

*   **Pros**: one object per application.
*   **Cons**: a store holds many model versions; one field cannot express
    several versions live at once during a rollout.
*   **Reason for Rejection**: Rejected by author: it breaks G4 during a
    rollout.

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
    new model is published; extra watch, index and RBAC. Modular models are
    supported in Go (`openfga/language` `pkg/go` v0.3.2,
    `TransformModuleFilesToModel`) and by servers since v1.5.3 (V12), but no
    current user needs them.
*   **Reason for Rejection**: Rejected by author for v1. Both can be added later
    as optional fields without a breaking change.

#### Alternative M5: Local semantic validation with `openfga/openfga/pkg/typesystem`

*   **Pros**: errors found before any call to the server.
*   **Cons**: heavy dependency; must track the server version.
*   **Reason for Rejection**: Rejected by author for v1: the server validates
    every written tuple and model.

### Tuples

#### Alternative T1: A reserved `bootstrap` type in the model

Applied tuples form a partition the operator can read back from the server,
with no list in status.

*   **Pros**: the applied set survives any loss of status.
*   **Cons**: imposes a convention on every model; adds one resolution step to
    every check.
*   **Reason for Rejection**: Rejected by author: with every declared tuple
    applied, a status loss only matters for a tuple removed from Git in the
    same sync (CUJ 3), which a manual removal covers.

#### Alternative T2: The applied list in a separate object

*   **Pros**: survives a status reset by a backup tool such as Velero.
*   **Cons**: does not survive a prune and re-create; one more object.
*   **Reason for Rejection**: Rejected by author: it covers the same narrow
    case as T1 and adds an object.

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
    reach 200 tuple keys in the worst case and lose re-validation when
    `modelRef` changes.
*   **Reason for Rejection**: Rejected by author in favour of a cap of 50 and
    one atomic `Write`.

#### Alternative T5: Keep tuples that existed before the operator wrote them

Split status into `owned` (written by the operator) and `observed` (already on
the server), and never delete `observed` tuples.

*   **Pros**: a runtime tuple equal to a bootstrap tuple survives its removal
    from Git.
*   **Cons**: after a status loss every declared tuple becomes `observed`, so
    removing an admin from Git no longer revokes it; one `Read` per new tuple.
*   **Reason for Rejection**: Rejected by author: revocation through Git
    matters more for an authorization system than keeping a runtime duplicate
    of a bootstrap tuple.

### Operations

#### Alternative O1: Probe the server version before the first tuple write

A `Write` with an out-of-range `on_missing` value that only v1.10+ rejects,
cached per server.

*   **Pros**: an old server is reported before any tuple is written.
*   **Cons**: relies on the server checking options before touching storage and
    on exact error texts; a raw request outside the SDK, a reserved tuple type,
    a cache, and a second e2e job against an old server.
*   **Reason for Rejection**: Rejected by author: the documented minimum
    version plus detection from the first failing write (G8, V2) corrupts
    nothing and needs none of this.

#### Alternative O2: `deletionPolicy: Delete` in v1

Remote cleanup on deletion, with finalizers on the CRs, a finalizer on the
credential Secrets so cleanup survives a namespace deletion, and an admission
policy refusing `Delete` on stores the operator did not create.

*   **Pros**: preview environments leave nothing on the server.
*   **Cons**: cluster-wide `patch` on Secrets; namespaces stuck in
    `Terminating` while the server or the operator is down; an admission
    policy, a skip annotation and a dependency chain between kinds. "The
    Problem" states no need for it.
*   **Reason for Rejection**: Rejected by author for v1; recorded under Future
    Improvements with cheaper designs.

#### Alternative O3: One GitOps unit, with pods held by a required ConfigMap

Everything in one sync; the Deployment's `configMapKeyRef` (non-optional) keeps
pods from starting until the operator publishes the ConfigMap.

*   **Pros**: works with any tool, including plain `kubectl apply`; one unit per
    application.
*   **Cons**: pods sit in `CreateContainerConfigError` while waiting; past
    `progressDeadlineSeconds` the Deployment is marked failed and the GitOps
    tool reports the application as broken.
*   **Reason for Rejection**: Rejected by author as the documented layout: the
    CRs go in their own unit that the backend's unit depends on.

#### Alternative O4: Publish credentials in a Secret (`allowSecretProjection`)

*   **Pros**: the backend gets everything from one place.
*   **Cons**: the `FGAServer` credentials are already in the namespace; the
    backend usually needs different, narrower credentials.
*   **Reason for Rejection**: Rejected by author: consumer credentials are the
    consumer's concern.

#### Alternative O5: Store-scoped access control in OpenFGA itself

*   **Pros**: isolation enforced by the server, not by the operator.
*   **Cons**: experimental since v1.7.0, behind
    `--experimentals enable-access-control`, OIDC only, and documented as not
    for production (V11).
*   **Reason for Rejection**: Rejected by author for v1: a possible later
    hardening, outside the operator.

--------------------------------------------------------------------------------

## Non-Functional Requirements

*   **Security & Privacy**: covered in "Security model". The operator reads
    every credential Secret referenced by an `FGAServer` and writes none; it
    runs once per cluster. No credential is copied to another namespace.
*   **Performance & Load**: at a resync interval of 300 s, N objects cost about
    N / 300 requests per second on the OpenFGA server (each `FGATupleSet` sends
    one `Write` of at most 100 tuple keys, each `FGAModel` one
    `ReadAuthorizationModel`, each `FGAStore` one `GetStore`, each `FGAServer`
    one `ListStores`). 300 objects give about 1 request per second. A status
    loss adds, per model, one paginated `ReadAuthorizationModels` (pages ×
    models).
*   **Rollout & Rollback**: `v1alpha1` without conversion. Downgrades are
    supported between patch releases of the same CRD version. Uninstall:
    nothing blocks; deleting the CRDs deletes every CR and leaves the server
    unchanged.

## Additional Resources

*   [OpenFGA server](https://github.com/openfga/openfga): `pkg/server/commands/write.go`
    (V2, V3), `pkg/server/config/config.go` (V4), PRs #2103 (V7), #2663 and
    #2681 (V2), #1520 (V12), #1913 (V11).
*   [OpenFGA Go SDK](https://github.com/openfga/go-sdk): PR #229 (V1), #276
    (V6).
*   [OpenFGA API](https://github.com/openfga/api): `openfga/v1/openfga.proto`
    (V7).
*   [OpenFGA language](https://github.com/openfga/language): `pkg/go` (V12).
*   [OpenFGA access control](https://openfga.dev/docs/getting-started/setup-openfga/access-control)
    (V11).
*   [Kubebuilder](https://github.com/kubernetes-sigs/kubebuilder) v4.16.0:
    `testdata/project-v4` (V8), `docs/book/src/plugins/available/helm-v2-alpha.md`
    (V9).
*   [controller-tools](https://github.com/kubernetes-sigs/controller-tools)
    v0.23.0, issues #756 and #844 (V10).
*   [kstatus](https://github.com/kubernetes-sigs/cli-utils/tree/master/pkg/kstatus)
    (G3).

## Future Improvements

*   **`deletionPolicy: Delete`**, once a need such as preview environments is
    added to "The Problem". Two designs cheaper than O2: allow `Delete` only on
    stores whose server credentials live outside the tenant namespace, so a
    namespace deletion cannot remove them and no Secret finalizer is needed;
    or record each pending cleanup in a cluster-scoped object processed by the
    operator, with credentials copied into the operator namespace.
*   **Shared-server tenancy** (S5): `ClusterFGAServer` with
    `allowedNamespaces`, and `FGAStoreClaim` locks keyed on the server object
    and the store ID, with admin reservations for adoption. Journey to support:
    a tenant `billing` that wants to adopt store `S` on a shared server is
    refused until the admin reserves `S` for `billing`; if `shop` already owns
    `S`, `billing` gets a conflict.
*   **Conditional bootstrap tuples**: a `condition` on `FGATupleSet` entries.
    Changing a condition needs a delete then a write (V3), which is not atomic.
*   **Modular models and ConfigMap sources**: `fga.mod` and `configMapRef` as
    optional fields on `FGAModel` (V12).
*   **Validation CLI for CI.** Expose `internal/model` and the tuple CEL rules
    as a CLI so errors show up before merge, not after.
*   **Local semantic validation** with `openfga/openfga/pkg/typesystem`.
*   **Store-scoped access control in OpenFGA** (O5) as a server-enforced
    isolation layer, once it is no longer experimental.

--------------------------------------------------------------------------------

## Detailed Implementation Plan

Module: `github.com/kraftr-tech/fga-topology-operator`. Scaffolded with Kubebuilder
v4.16.0 (V8):

```sh
kubebuilder init --domain kraftr.io --repo github.com/kraftr-tech/fga-topology-operator
kubebuilder create api --group openfga --version v1alpha1 --kind FGAServer   --resource --controller
kubebuilder create api --group openfga --version v1alpha1 --kind FGAStore    --resource --controller
kubebuilder create api --group openfga --version v1alpha1 --kind FGAModel    --resource --controller
kubebuilder create api --group openfga --version v1alpha1 --kind FGATupleSet --resource --controller
```

The Helm plugin is added in phase 6 by `make helm-chart` (item 3), once
`dist/install.yaml` exists.

Labels on file headings: "Create" alone means written by hand; "generated"
means the output of a generator (Kubebuilder, the `helm/v2-alpha` plugin,
`controller-gen`, `crd-ref-docs` or `go mod`), kept as is; "generated then
edited" (also written "generated then modified") means generated, then
changed as described. In a heading that lists several files, the label
applies to each file unless the text says otherwise, and a bare file name
is in the directory of the preceding path. Paths are relative to the
repository root.

Dependencies:

*   Go, `sigs.k8s.io/controller-runtime` and `k8s.io/{api,apimachinery,client-go}`
    at the versions pinned by the Kubebuilder v4.16.0 scaffold.
*   `sigs.k8s.io/controller-tools` v0.23.0 (`controller-gen`).
*   `github.com/openfga/go-sdk` v0.8.4 (V1, V6).
*   `github.com/openfga/language/pkg/go` v0.3.2.
*   `github.com/openfga/api/proto` (`openfgav1`) at the version required by
    go-sdk v0.8.4; `google.golang.org/protobuf` likewise.
*   `golang.org/x/oauth2` (client-credentials token source for the raw model
    calls).
*   Tests: Ginkgo/Gomega and envtest (Kubebuilder defaults);
    `sigs.k8s.io/cli-utils` for `kstatus/status.Compute`;
    `github.com/oklog/ulid/v2` in the fake.
*   Tools installed into `bin/` by the Makefile, each pinned in a Makefile
    variable: the Kubebuilder defaults, plus `crd-ref-docs` and `helm`.

### Target Files to Create/Modify

The work is done in seven phases. Each phase ends with the listed `make`
targets passing on a clean tree.

1.  Scaffold, API types and schema tests. Run the commands above. The
    scaffolded `cmd/main.go` (item 16), controllers (items 18-21) and
    `internal/controller/suite_test.go` (item 22) stay as generated until
    phase 4. The scaffolded `*_controller_test.go` files are deleted, because
    their empty objects fail the new schema rules, and are recreated in
    phase 4 (item 23). Write items 1-15, 35 and 36; `make manifests`
    produces items 37 and 38 from the scaffold markers. Checkpoint: `make
    manifests generate build test`.
2.  OpenFGA client and fake (items 24-30): `make test`.
3.  Domain packages (items 31-34): `make test coverage`.
4.  Controllers in order server, store, model, tuple set (items 16-23); the
    RBAC markers move to `cmd/main.go`, so item 38 is regenerated: `make
    manifests test coverage`.
5.  Remaining manifests (items 39-41): `make build-installer`.
6.  Helm chart (item 42): `make helm-chart helm-lint`.
7.  e2e, CI and documentation (items 43-54): `make test-e2e api-docs`.

#### Project and build

##### 1. `go.mod`, `go.sum` (Create, generated)

*   **Type / Scope**: Go module definition.
*   **Proposed Changes**: Module path above; the dependencies listed above.

##### 2. `PROJECT` (Create, generated)

*   **Type / Scope**: Kubebuilder project file.
*   **Proposed Changes**: Domain `kraftr.io`, group `openfga`, version
    `v1alpha1`, four kinds, plugin `helm/v2-alpha`. Required by later
    `kubebuilder` commands.

##### 3. `Makefile` (Create, generated then modified), `hack/check-coverage.sh` (Create)

*   **Type / Scope**: Build configuration.
*   **Proposed Changes**: Keep the Kubebuilder targets (`manifests`,
    `generate`, `fmt`, `vet`, `lint`, `test`, `test-e2e`, `build`,
    `docker-build`, `build-installer`) and the `helm-*` targets added by the
    Helm plugin. Add:
    *   `helm-chart`: `build-installer`, then `kubebuilder edit
        --plugins=helm/v2-alpha` (the `kubebuilder` binary pinned to v4.16.0
        in `bin/`), which regenerates `dist/chart/templates` from
        `dist/install.yaml`.
    *   `helm-lint`: `helm lint dist/chart`.
    *   `api-docs`: generate `docs/api-reference.md` with `crd-ref-docs` and
        `docs/crd-ref-docs.yaml`.
    *   `coverage`: after `test`, runs `hack/check-coverage.sh cover.out 85
        internal/model internal/tuples internal/status internal/publish`. The
        script reads the `cover.out` lines (`file:range statements count`),
        sums statements per package, and fails when a listed package is
        below 85% statement coverage or has no lines. Used from phase 3 on
        and in CI.

##### 4. `Dockerfile`, `.dockerignore` (Create, generated)

*   **Type / Scope**: Container build.
*   **Proposed Changes**: Kubebuilder default (distroless, non-root). No change.

##### 5. `.golangci.yml`, `.custom-gcl.yml` (Create, generated)

*   **Type / Scope**: Linter configuration.
*   **Proposed Changes**: Kubebuilder default, with `depguard` added to
    `linters.enable` and this rule under `linters.settings` (golangci-lint v2
    layout), so the OpenFGA client stays behind its interface; test files
    are checked too:

    ```yaml
    depguard:
      rules:
        openfga-sdk:
          files: ["$all", "!**/internal/openfga/**"]
          deny:
            - pkg: github.com/openfga/go-sdk
              desc: use internal/openfga.Client
    ```

##### 6. `hack/boilerplate.go.txt` (Create, generated)

*   **Type / Scope**: License header for generated code.
*   **Proposed Changes**: Apache-2.0 header, matching `LICENSE`.

##### 7. `LICENSE` (Create)

*   **Type / Scope**: License.
*   **Proposed Changes**: Apache License 2.0 text.

##### 8. `AGENTS.md`, `.devcontainer/devcontainer.json`, `.devcontainer/post-install.sh`, `.gitignore` (Create, generated)

*   **Type / Scope**: Scaffold files.
*   **Proposed Changes**: Kept. `AGENTS.md` gains one paragraph pointing to
    this design document and the `depguard` rule.

#### API types (`api/v1alpha1`)

##### 9. `api/v1alpha1/groupversion_info.go` (Create, generated)

*   **Type / Scope**: Go API package.
*   **Proposed Changes**: Group `openfga.kraftr.io`, version `v1alpha1`.

##### 10. `api/v1alpha1/common_types.go` (Create)

*   **Type / Scope**: Shared API types and constants.
*   **Proposed Changes**:
    *   `SecretKeySelector{Name, Key}` (same namespace as the object).
    *   `LocalObjectReference{Name}`.
    *   `PublishConnection{ConfigMap *ConfigMapTarget{Name}}`.
    *   `ServerAuth` union (`None *NoAuth` with `type NoAuth struct{}`,
        `PresharedKey{SecretRef}`, `ClientCredentials{TokenIssuer, Audience,
        ClientID, ClientSecretRef, Scopes}`) with
        `+kubebuilder:validation:XValidation:rule="[has(self.none),
        has(self.presharedKey), has(self.clientCredentials)].filter(x,
        x).size() == 1"`. In `ClientCredentials`, `TokenIssuer`, `ClientID`
        and `ClientSecretRef` are `+required`; `Audience` and `Scopes` are
        `+optional`.
    *   `TupleKey{User, Relation, Object}`, used by the spec and the status of
        `FGATupleSet`. Each field is `+required` (needed by
        `+listType=map`), `MaxLength=512`, and carries the
        `+kubebuilder:validation:Pattern` of the Technical Plan.
    *   Condition types: `Ready`, `Reconciling`, `Stalled`, `ServerReachable`,
        `StoreIdNotPinned`.
    *   Condition reasons: one constant per row of "Condition reasons" in
        the Technical Plan (`Succeeded`, `Progressing`, `ServerUnreachable`,
        `Unauthenticated`, `SecretUnavailable`, `UnexpectedResponse`,
        `ServerNotFound`, `StoreNotReady`, `ModelNotReady`,
        `ConfigMapApplyConflict`, `ConfigMapConflict`, `StoreNameConflict`,
        `StoreNotFound`, `StoreIdConflict`, `InvalidModel`, `ModelRejected`,
        `ModelNotFound`, `InvalidTuple`, `WriteLimitExceeded`,
        `UnsupportedServerVersion`), plus `StoreIdNotPinned`.
    *   Event reasons: `StoreCreated`, `StoreAdopted`, `StoreChanged`,
        `ModelPublished`, `ModelReused`, `TuplesApplied`. Warning Events use
        the condition reason.
    *   Label constant `openfga.kraftr.io/managed-by`.

##### 11. `api/v1alpha1/fgaserver_types.go` (Create, generated then edited)

*   **Type / Scope**: CRD type, namespaced.
*   **Proposed Changes**: `FGAServerSpec{Endpoint, ClientEndpoint,
    TLS *ServerTLS{CASecretRef *SecretKeySelector}, Auth ServerAuth}`, a
    plain struct, not a generic type (controller-gen does not support them,
    V10). `FGAServerStatus{ObservedGeneration, Conditions}`. Markers: short
    name `fgasrv`, category `openfga`, printer columns (endpoint, Ready,
    age); `Endpoint` and `ClientEndpoint` carry the pattern
    `^https?://\S+$`.

##### 12. `api/v1alpha1/fgastore_types.go` (Create, generated then edited)

*   **Type / Scope**: CRD type, namespaced.
*   **Proposed Changes**: `FGAStoreSpec{ServerRef LocalObjectReference, Name,
    StoreID *string, PublishConnection}`. `FGAStoreStatus{ObservedGeneration,
    StoreID, Conditions}`. `serverRef` and `name` each carry
    `XValidation:rule="self == oldSelf"`; the spec carries the set-once rule
    of the Technical Plan; `storeId` carries the ULID `Pattern`. Short name
    `fgastore`; printer columns store ID,
    Ready, age.

##### 13. `api/v1alpha1/fgamodel_types.go` (Create, generated then edited)

*   **Type / Scope**: CRD type, namespaced.
*   **Proposed Changes**: `FGAModelSpec{StoreRef LocalObjectReference, DSL
    *string, JSON *string, PublishConnection}`; spec CEL
    `[has(self.dsl), has(self.json)].filter(x, x).size() == 1` (exactly one
    of `dsl` and `json`), `maxLength: 262144` each, whole `spec` immutable
    (`self == oldSelf`). `FGAModelStatus{ObservedGeneration, StoreID, ModelID,
    ModelHash, Conditions}`. Short name `fgamodel`; printer columns store ID,
    model ID, Ready.

##### 14. `api/v1alpha1/fgatupleset_types.go` (Create, generated then edited)

*   **Type / Scope**: CRD type, namespaced.
*   **Proposed Changes**: `FGATupleSetSpec{ModelRef LocalObjectReference,
    Tuples []TupleKey}` with `+listType=map`,
    `+listMapKey=user`, `+listMapKey=relation`, `+listMapKey=object`,
    `maxItems: 50`, and the `TupleKey` markers of item 10.
    `FGATupleSetStatus{ObservedGeneration, StoreID,
    ModelID, Applied []TupleKey, AppliedCount int32, Conditions}`
    (`AppliedCount` exists because a printer-column JSONPath cannot compute a
    list length). Short name `fgatuples`; printer columns model, applied
    count (`.status.appliedCount`), Ready.

##### 15. `api/v1alpha1/zz_generated.deepcopy.go` (Create, generated)

*   **Type / Scope**: Generated deep-copy code.
*   **Proposed Changes**: Output of `make generate`.

#### Entry point

##### 16. `cmd/main.go` (Create, generated then modified)

*   **Type / Scope**: Manager entry point.
*   **Proposed Changes**: Flags `--resync-interval` (default 5m),
    `--leader-elect`, metrics and probe addresses (Kubebuilder defaults).
    Cache options: Secrets excluded from the cache (`DisableFor`) and never
    watched; ConfigMaps restricted to the `openfga.kraftr.io/managed-by` label
    (a cache miss is confirmed through `APIReader`, item 34). The manager's
    `APIReader` and an event recorder are passed to every reconciler; the
    `APIReader` also goes to `internal/publish`. The recorder comes from
    `mgr.GetEventRecorderFor`, or from its documented replacement if the
    controller-runtime version pinned by the scaffold deprecates it, so `make
    lint` raises no SA1019. Register
    the field indexes (item 17) and the four reconcilers. Build one
    `openfga.Factory` shared by all reconcilers. Register the two metrics from
    `internal/openfga/metrics.go`. Holds every `+kubebuilder:rbac` marker
    (item 38).

#### Controllers (`internal/controller`)

##### 17. `internal/controller/indexes.go`, `internal/controller/resolve.go` (Create)

*   **Type / Scope**: Field index registration and server resolution.
*   **Proposed Changes**: Indexes, with exported name constants:
    *   `spec.serverRef.name` on `FGAStore`;
    *   `storeKey` on `FGAStore` = `<spec.serverRef.name>/<spec.storeId, else
        status.storeId>` (an empty slice, so no key, when neither is set);
    *   `spec.storeRef.name` on `FGAModel`;
    *   `spec.modelRef.name` on `FGATupleSet`.

    `resolve.go`: `type ServerResolver struct{ Client client.Client;
    APIReader client.Reader; Factory openfga.ClientFactory }` with
    `Resolve(ctx, namespace, name string) (openfga.Client,
    *v1alpha1.FGAServer, error)`. It reads the server through `Client`
    (`ServerNotFound` if missing) and its Secrets through `APIReader`
    (`SecretUnavailable` if a Secret or key is missing or the CA does not
    parse), computes `secretsHash` and calls `Factory.For`. Used by items
    18-21, so the server reconciler and its dependents build clients the
    same way.

##### 18. `internal/controller/fgaserver_controller.go` (Create, generated then edited)

*   **Type / Scope**: Reconciler for `FGAServer`.
*   **Proposed Changes**: Reads credentials through `APIReader`, builds the
    client through the factory, runs the reachability check, sets conditions.
    No finalizer; does not watch Secrets.

##### 19. `internal/controller/fgastore_controller.go` (Create, generated then edited)

*   **Type / Scope**: Reconciler for `FGAStore`.
*   **Proposed Changes**: Steps 1 to 7 of the `FGAStore` reconcile in the
    Technical Plan; ConfigMap through `internal/publish`. Watches:
    *   `FGAServer`, mapped to the stores of its `spec.serverRef.name` index;
    *   other `FGAStore` objects, mapped through the `storeKey` index to the
        objects with the same key, so a newer store clears `StoreIdConflict`
        when the older one is deleted;
    *   owned ConfigMaps.

##### 20. `internal/controller/fgamodel_controller.go` (Create, generated then edited)

*   **Type / Scope**: Reconciler for `FGAModel`.
*   **Proposed Changes**: Steps 1 to 6 of the `FGAModel` reconcile in the
    Technical Plan; uses `internal/model`. Watches `FGAStore`, mapped through
    the `spec.storeRef.name` index, and owned ConfigMaps.

##### 21. `internal/controller/fgatupleset_controller.go` (Create, generated then edited)

*   **Type / Scope**: Reconciler for `FGATupleSet`.
*   **Proposed Changes**: Steps 1 to 5 of the `FGATupleSet` reconcile in the
    Technical Plan; the write building lives in `internal/tuples`. Watches
    `FGAModel`, mapped through the `spec.modelRef.name` index.

##### 22. `internal/controller/suite_test.go` (Create, generated then edited)

*   **Type / Scope**: envtest suite setup.
*   **Proposed Changes**: Start envtest with the CRDs, register the reconcilers
    with the fake client factory from item 29.

##### 23. `internal/controller/fgaserver_controller_test.go`, `fgastore_controller_test.go`, `fgamodel_controller_test.go`, `fgatupleset_controller_test.go` (Create, generated then edited)

*   **Type / Scope**: envtest integration tests.
*   **Proposed Changes**: One test per row of "Condition reasons",
    asserting the four conditions and the Warning Event of the row. Further
    cases:
    *   store creation, then `StoreIdNotPinned`, removed once pinned;
    *   crash between `CreateStore` and the status write
        (`FailAfter(ep, "CreateStore", 1)`), leading to `StoreNameConflict`;
    *   store ID changed by pinning another store: the model clears
        `modelId` and publishes a model on the new store; the tuple set
        sends no delete to the new store;
    *   an empty `spec.tuples` with nothing applied makes no `Write` call
        and reaches `Ready=True`;
    *   two `FGAStore` objects with the same server and store ID:
        `StoreIdConflict` on the newer one, cleared when the older is deleted;
    *   model reuse after a status wipe, and a published model ID unchanged
        when the hash changes;
    *   tuple removed from the spec is deleted; tuple removed from one set but
        declared by another set (including one without status) is kept;
    *   status wipe: no delete issued, `applied` rebuilt;
    *   `UnsupportedServerVersion` with the fake "old server" switch;
    *   `Ready` stays True and `Reconciling` False when the fake server goes
        down after convergence;
    *   deleting any CR makes no call to the fake server.

#### OpenFGA client (`internal/openfga`)

##### 24. `internal/openfga/client.go` (Create)

*   **Type / Scope**: Interface and value types.
*   **Proposed Changes**:

    ```go
    type Store struct{ ID, Name string; CreatedAt time.Time }
    type TupleKey struct{ User, Relation, Object string }

    type Client interface {
        // ListStoresByName pages through ListStores with the name filter and
        // keeps exact name matches.
        ListStoresByName(ctx context.Context, name string) ([]Store, error)
        GetStore(ctx context.Context, id string) (Store, error)
        CreateStore(ctx context.Context, name string) (Store, error)
        ReadAuthorizationModel(ctx context.Context, storeID, modelID string) (*openfgav1.AuthorizationModel, error)
        // ReadAuthorizationModels calls fn for each model, page by page,
        // until fn returns false.
        ReadAuthorizationModels(ctx context.Context, storeID string, fn func(*openfgav1.AuthorizationModel) bool) error
        WriteAuthorizationModel(ctx context.Context, storeID string, m *openfgav1.AuthorizationModel) (string, error)
        // Write sends one request with on_duplicate=ignore and on_missing=ignore.
        Write(ctx context.Context, storeID, modelID string, writes, deletes []TupleKey) error
        // Ping calls ListStores with page size 1.
        Ping(ctx context.Context) error
    }
    ```

    Controllers convert between `v1alpha1.TupleKey` and `openfga.TupleKey`.

##### 25. `internal/openfga/sdk.go` (Create)

*   **Type / Scope**: go-sdk implementation.
*   **Proposed Changes**: Implements `Client` with `openfga/go-sdk` v0.8.4.
    *   One `http.Client` per cache entry (item 27). Its transport trusts the
        CA from `tls.caSecretRef` (system roots otherwise) and adds
        authentication itself, so go-sdk and the raw model calls share one
        auth path. A preshared key is sent as `Authorization: Bearer <key>`
        by a small `http.RoundTripper`. Client credentials use one
        `oauth2.ReuseTokenSource` over `clientcredentials.Config{ClientID,
        ClientSecret, TokenURL, Scopes, EndpointParams: {"audience":
        [audience]}}`, wrapped in an `oauth2.Transport`; the token request
        uses the same CA-trusting transport (context key `oauth2.HTTPClient`).
        `TokenURL` is `tokenIssuer` when it has a path, otherwise
        `tokenIssuer` + `/oauth/token`; the CRD field documents this rule.
        The `http.Client` is passed as `Configuration.HTTPClient` with
        `Credentials` left at method none, so go-sdk runs no token flow of
        its own; it keeps the custom client (V6).
    *   `Write` uses `ClientWriteOptions.Conflict` with `ignore` on both sides
        and leaves `Transaction` unset (one request, V1).
    *   The three model methods do not use go-sdk structs: they send and parse
        `openfgav1` messages with `protojson` over the same `http.Client`
        (V5). `POST /stores/{id}/authorization-models`
        (`WriteAuthorizationModelRequest`/`Response`),
        `GET /stores/{id}/authorization-models/{model_id}`
        (`ReadAuthorizationModelResponse`), and
        `GET /stores/{id}/authorization-models?page_size=50&continuation_token=…`
        (`ReadAuthorizationModelsResponse`). Authentication comes from the
        shared transport above. Responses are parsed with
        `protojson.UnmarshalOptions{DiscardUnknown: true}`, so a field added
        by a newer server does not break model reads; the hash then covers
        only the fields the pinned `openfgav1` knows.

##### 26. `internal/openfga/errors.go`, `internal/openfga/errors_test.go`, `internal/openfga/testdata/v1.9.5-write-duplicate.json`, `internal/openfga/testdata/v1.9.5-delete-missing.json` (Create)

*   **Type / Scope**: Error classification.
*   **Proposed Changes**: `type Error struct{ Kind Kind; HTTPStatus int;
    Code, Message string }`, returned by every `Client` method, real or fake.
    `Classify(err) *Error` reads go-sdk's `FgaApi*Error` types through
    `errors.As` (status code and response code) and decodes the
    `{code, message}` body of the raw model calls into the same fields.
    Rules, first match wins:
    *   no HTTP response (dial, TLS, timeout): `Transport`;
    *   401 or 403: `Unauthenticated`;
    *   404: `NotFound`;
    *   429 or 5xx: `Transport`;
    *   400 with the `ExceededEntityLimit` code (V4): `LimitExceeded`;
    *   400 whose `code` equals a fixture's and whose message starts with
        that fixture's text up to the tuple key: `ConflictOptionsIgnored`;
    *   any other 400, 409 or 422: `Validation`;
    *   anything else: `Unknown`.

    `Transport` maps to `ServerUnreachable`, `Unauthenticated` to
    `Unauthenticated`, `Unknown` to `UnexpectedResponse`; each reconciler
    maps the others as in "Condition reasons". The two fixtures are the HTTP
    error bodies that OpenFGA v1.9.5 returns for a `Write` of an existing
    tuple and for a delete of a missing tuple, captured once with `curl`
    against `openfga/openfga:v1.9.5` (memory datastore) and committed; the
    capture commands are in a comment at the top of `errors_test.go`.
    `errors_test.go` covers every rule with a table.

##### 27. `internal/openfga/factory.go`, `internal/openfga/factory_test.go` (Create)

*   **Type / Scope**: Client cache.
*   **Proposed Changes**:

    ```go
    // Credentials holds the Secret values read for one server.
    type Credentials struct {
        CAPEM        []byte // nil: system roots
        PresharedKey string // auth.presharedKey
        ClientSecret string // auth.clientCredentials
    }

    type ClientFactory interface {
        For(server types.NamespacedName, serverUID types.UID, generation int64,
            secretsHash string, conn v1alpha1.FGAServerSpec, creds Credentials) (Client, error)
    }
    ```

    Implemented by `Factory`. `secretsHash` is a SHA-256 over the sorted
    `namespace/name@resourceVersion` of every referenced Secret (credentials
    and CA). The cache key is (`serverUID`, `generation`, `secretsHash`); one
    entry holds one `http.Client`, its token source and the `Client`. A new
    key for the same `serverUID` evicts the older entry. `server` is used
    only as the `server` metric label. The factory wraps each client with the
    metrics of item 28. `factory_test.go`: the same key returns the same
    client; a changed `secretsHash` or `generation` builds a new one and
    evicts the old one.

##### 28. `internal/openfga/metrics.go`, `internal/openfga/metrics_test.go` (Create)

*   **Type / Scope**: Prometheus metrics.
*   **Proposed Changes**: `fga_topology_operator_requests_total{server, method,
    code}` (`server` = `<namespace>/<name>` of the `FGAServer`; `code` = the
    HTTP status, or `transport`), incremented by a wrapper around `Client`,
    and `fga_topology_operator_last_success_timestamp_seconds{kind,
    namespace, name}` with a `RecordSuccess(kind, namespace, name)` helper
    that reconcilers call on `Ready=True`, and `Forget(kind, namespace,
    name)`, which calls `DeleteLabelValues`. Each reconciler calls `Forget`
    when its object is NotFound, so deleted objects do not trigger the
    staleness alert. `metrics_test.go` covers both.

##### 29. `internal/openfga/fake/fake.go` (Create)

*   **Type / Scope**: In-memory test double.
*   **Proposed Changes**: `fake.NewFactory() *Factory` implements
    `ClientFactory`; state is kept per endpoint and protected by a mutex.
    Stores, models and tuples live in maps; IDs are ULIDs; tuples are validated
    against declared types only (enough to exercise `InvalidTuple`). Every
    failure is an `*openfga.Error` (item 26). Setters on `*Factory`:
    *   `SetDown(endpoint string, down bool)`: every call fails with
        `Transport`;
    *   `SetUnauthenticated(endpoint string, v bool)`: every call fails with
        `Unauthenticated`;
    *   `SetOldServer(endpoint string, v bool)`: drops the conflict options,
        as servers before v1.10.0 do, and returns the fixture errors of item
        26;
    *   `SetWriteLimit(endpoint string, n int)`: a `Write` above `n` keys
        fails with `LimitExceeded`;
    *   `RejectModels(endpoint string, v bool)`: `WriteAuthorizationModel`
        fails with `Validation`;
    *   `DeleteModel(endpoint, storeID, modelID string)`: removes a model, so
        the next read gives `NotFound`;
    *   `FailAfter(endpoint, method string, n int)`: the `n`th call of
        `method` applies its effect, then returns `Transport`. With
        `FailAfter(ep, "CreateStore", 1)` the store exists but the
        reconciler never writes `status.storeId`: the crash case of item 23.

    `Calls(endpoint string) []Call` returns the recorded calls.

##### 30. `internal/openfga/sdk_test.go` (Create)

*   **Type / Scope**: Unit tests.
*   **Proposed Changes**: `httptest` TLS servers checking request bodies:
    `on_duplicate`/`on_missing` present, model ID pinned, name filter sent,
    preshared-key header applied; a client-credentials case in which the token
    endpoint is served only with the custom CA, so the test fails if the token
    request does not use it. A second client-credentials case sends a tuple
    `Write` and a model read and checks that the token endpoint is called
    once, with `audience`. A model response with an extra unknown field
    parses.

#### Domain logic

##### 31. `internal/model/compile.go`, `internal/model/hash.go` (Create)

*   **Type / Scope**: Model compilation and hashing.
*   **Proposed Changes**: `Compile(dsl, json *string)
    (*openfgav1.AuthorizationModel, error)` (DSL through
    `transformer.TransformDSLToProto`, JSON through `protojson.Unmarshal`),
    which sets an empty
    `schema_version` to `1.1`; `Hash(m) string` = `sha256:` + hex of
    deterministic `proto.Marshal` over `schema_version`, `type_definitions`,
    `conditions`.

##### 32. `internal/model/model_test.go` (Create)

*   **Type / Scope**: Unit tests.
*   **Proposed Changes**: Same model in DSL and JSON gives the same hash; JSON
    without `schema_version` hashes like JSON with `1.1`; hash ignores `id`;
    whitespace and comment changes in DSL do not change the hash; golden hashes
    in `internal/model/testdata/golden.json` (inputs `shop.fga`, `shop.json`
    and `shop-no-schema-version.json` in the same directory) catch unintended
    changes after a library upgrade.

##### 33. `internal/tuples/plan.go`, `internal/tuples/plan_test.go` (Create)

*   **Type / Scope**: Pure tuple logic and tests.
*   **Proposed Changes**: `BuildWrite(declared, applied []TupleKey,
    declaredElsewhere func(TupleKey) bool) (writes, deletes []TupleKey)`.
    Table tests: first apply, tuple removed, tuple removed but declared
    elsewhere, empty `applied` after a status loss, `modelRef` change, empty
    `declared` and `applied` (both lists empty; the caller sends no `Write`).
    Tests over generated inputs with `testing/quick`: `writes` and `deletes`
    are disjoint (V3), and `len(writes) +
    len(deletes) <= 100` for any input within `maxItems: 50`.

##### 34. `internal/publish/configmap.go`, `internal/publish/configmap_test.go`, `internal/publish/suite_test.go` (Create)

*   **Type / Scope**: ConfigMap publication and tests.
*   **Proposed Changes**: `Publish(ctx, c client.Client, apiReader
    client.Reader, owner client.Object, name string, data map[string]string)
    error`: cached `Get`; on NotFound, `apiReader.Get`.
    *   NotFound in both: server-side apply, field manager
        `fga-topology-operator`, not forced. An apply conflict returns
        `ErrApplyConflict` (reason `ConfigMapApplyConflict`, retried).
    *   Found with a controller `ownerReference` whose UID is the owner's:
        server-side apply with `client.ForceOwnership`.
    *   Found otherwise: `ErrForeignConfigMap` (reason `ConfigMapConflict`),
        no write.

    Tests use envtest with their own `suite_test.go`. Envtest runs no garbage
    collector, so no test relies on a deletion:
    *   an unlabeled ConfigMap with the same name gives
        `ErrForeignConfigMap` and gets no `ownerReference` or label;
    *   a labeled ConfigMap owned by another CR gives `ErrForeignConfigMap`;
    *   an own ConfigMap edited by hand is restored;
    *   a ConfigMap whose `ownerReference` carries the UID of an older CR
        with the same name gives `ErrForeignConfigMap`;
    *   with an `apiReader` stub that returns NotFound for a ConfigMap that
        exists, `Publish` returns `ErrApplyConflict`.

##### 35. `internal/status/conditions.go`, `internal/status/conditions_test.go` (Create)

*   **Type / Scope**: kstatus helpers and tests, on
    `k8s.io/apimachinery/pkg/api/meta`.
*   **Proposed Changes**: `Apply(obj, Result)` sets the four conditions from
    one row of "Condition reasons", where `Result{Reason, Message string;
    ServerCalled bool}`. `Converged(obj) bool` is `Ready.Status == True &&
    Ready.ObservedGeneration == obj.GetGeneration()`, read before the pass
    writes anything. For `ServerUnreachable`, `Unauthenticated` and
    `SecretUnavailable` on a converged object, only `ServerReachable`
    changes. `SetStoreIdNotPinned` and `ClearStoreIdNotPinned` add and
    remove that condition. Messages copied from the server are truncated to
    1024 bytes on a UTF-8 boundary. Tests: one case per table row, each
    checked with `sigs.k8s.io/cli-utils/pkg/kstatus/status.Compute`
    (Stalled rows give `Failed`, waiting rows `InProgress`, `Succeeded` and
    the converged server-failure rows `Current`).

##### 36. `api/v1alpha1/validation_test.go`, `api/v1alpha1/suite_test.go` (Create)

*   **Type / Scope**: envtest schema tests.
*   **Proposed Changes**: A table with one accepted and one rejected object per
    rule: `serverRef`, `name` and model `spec` immutability; `storeId` set-once
    and ULID pattern; exactly one auth method; exactly one of `dsl`/`json`;
    `maxLength` on `dsl`/`json`; each tuple pattern; duplicate tuple keys
    (list map); `maxItems: 50`.

#### Kubernetes manifests (`config/`)

##### 37. `config/crd/bases/*.yaml`, `config/crd/kustomization.yaml`, `config/crd/kustomizeconfig.yaml` (Create, generated)

*   **Type / Scope**: CRD manifests.
*   **Proposed Changes**: Output of `make manifests` for the four kinds.

##### 38. `config/rbac/role.yaml` (Create, generated)

*   **Type / Scope**: Operator ClusterRole.
*   **Proposed Changes**: Generated from `+kubebuilder:rbac` markers, one
    marker per row of the "Operator RBAC" table in the Technical Plan,
    placed in `cmd/main.go` so that no rule depends on which controller
    file declares it. The markers that `create api` adds to each controller
    are removed. `make manifests` must reproduce that table exactly; item 43
    checks it against a live cluster, because envtest does not enforce RBAC.

##### 39. `config/rbac/aggregate_roles.yaml`, `config/rbac/kustomization.yaml` (Create / Modify, generated)

*   **Type / Scope**: Tenant ClusterRoles and RBAC kustomization.
*   **Proposed Changes**: `openfga-edit` (verbs `get, list, watch, create,
    update, patch, delete, deletecollection`) and `openfga-view` (`get, list,
    watch`), with aggregation labels, on the main resources of the four
    kinds, not `/status`. Added to the kustomization; after the
    `config/default` `namePrefix` they are named
    `fga-topology-operator-openfga-edit` and
    `fga-topology-operator-openfga-view` (aggregation uses the labels, not the
    names). The generated
    `config/rbac/fga{server,store,model,tupleset}_{admin,editor,viewer}_role.yaml`
    are deleted and removed from `config/rbac/kustomization.yaml`. Kept as
    generated: `role_binding.yaml`, `service_account.yaml`,
    `leader_election_role.yaml`, `leader_election_role_binding.yaml`,
    `metrics_auth_role.yaml`, `metrics_auth_role_binding.yaml`,
    `metrics_reader_role.yaml`.

##### 40. `config/manager/manager.yaml`, `config/default/*`, `config/network-policy/*`, `config/prometheus/*` (Modify / Create, generated)

*   **Type / Scope**: Operator Deployment and default overlay.
*   **Proposed Changes**: `manager.yaml`: add `--resync-interval=5m`; keep
    leader election. The other directories are kept as generated (metrics over
    HTTPS with authentication; network policy and ServiceMonitor optional, as
    Kubebuilder leaves them).

##### 41. `config/samples/openfga_v1alpha1_fgaserver.yaml`, `openfga_v1alpha1_fgastore.yaml`, `openfga_v1alpha1_fgamodel.yaml`, `openfga_v1alpha1_fgatupleset.yaml`, `kustomization.yaml`, and `config/policies/tuple-rules.yaml` (Modify, generated / Create)

*   **Type / Scope**: Examples.
*   **Proposed Changes**: The samples are the CUJ 1 objects. `tuple-rules.yaml`
    is an example `ValidatingAdmissionPolicy` and binding that admits an
    `FGATupleSet` only when every `user` field whose type prefix is `user:` is lowercase and in an
    allowed email domain given as a parameter (`paramKind: ConfigMap`). Not
    part of the default install.

#### Helm chart (`dist/chart`)

##### 42. `dist/chart/**` (Create, generated then edited)

*   **Type / Scope**: Helm chart, generated by `helm/v2-alpha` (V9).
*   **Proposed Changes**: Generated by `make helm-chart` (item 3) in phase 6
    and regenerated by it whenever `config/` changes; CI checks that it
    leaves the tree clean (item 46). CRDs are in `templates/crd/`, so `helm
    upgrade` updates them; RBAC, including metrics auth and the aggregated
    roles, comes from `config/`. Only `Chart.yaml` is edited by hand (chart
    name `fga-topology-operator`) and kept on regeneration (no `--force`).
    `values.yaml` keeps the keys the plugin generates, unrenamed, and no
    custom value is added: the image comes from the `IMG` passed to
    `build-installer`, and `--resync-interval=5m` from
    `config/manager/manager.yaml`. The plugin is alpha; if a later
    Kubebuilder release changes its output, the chart is regenerated and the
    diff reviewed.

#### End-to-end tests

##### 43. `test/e2e/e2e_suite_test.go`, `test/e2e/e2e_test.go` (Create, generated then edited)

*   **Type / Scope**: e2e tests on kind.
*   **Proposed Changes**: The scaffold's cert-manager and Prometheus installs
    are removed (no webhook; the ServiceMonitor is optional). Install OpenFGA
    v1.10.0 with the official Helm chart (repository
    `https://openfga.github.io/helm-charts`), with a Postgres datastore from
    the chart's bundled PostgreSQL so the SQL round-trip of V5 is exercised
    (values in item 44); install the operator from `dist/chart`, then:
    *   run CUJ 1 to CUJ 5 (CUJ 3 simulated by deleting and re-applying every
        CR, and by wiping status through the status subresource);
    *   regression checks against the real server, reached through `kubectl
        port-forward` to the OpenFGA Service (started with `test/utils`): a
        101-key `Write` sent as a raw `POST /stores/{id}/write` with
        `net/http` (no go-sdk, so the `depguard` rule holds) is refused (V4);
        a model re-applied after a status loss reuses its ID (V5);
    *   RBAC check: a table of `kubectl auth can-i --as
        system:serviceaccount:<ns>:<sa>` cases, one per row of the "Operator
        RBAC" table, plus the negative cases `list secrets`, `watch secrets`
        and `patch secrets` (must be `no`); and the operator log must contain
        no `forbidden` error after CUJ 1 to 5.

##### 44. `test/e2e/testdata/cuj1-authz.yaml`, `cuj1-app.yaml`, `cuj2-upgrade.yaml`, `cuj4-revoke.yaml`, `cuj5-preview-42.yaml`, `openfga-values.yaml` (Create)

*   **Type / Scope**: e2e fixtures.
*   **Proposed Changes**: Manifests for the CUJs, a consumer Deployment
    (`busybox` printing its env), and OpenFGA Helm values (image tag
    `v1.10.0`, `datastore.engine: postgres` with the bundled PostgreSQL,
    preshared key). CUJ 3 reuses the CUJ 1 files.

##### 45. `test/utils/utils.go` (Create, generated)

*   **Type / Scope**: e2e helpers.
*   **Proposed Changes**: Kept as generated.

#### CI

##### 46. `.github/workflows/lint.yml`, `.github/workflows/test.yml` (Create, generated then edited)

*   **Type / Scope**: CI pipeline.
*   **Proposed Changes**: `lint.yml` as generated. `test.yml` adds `make
    manifests generate api-docs helm-chart` followed by `git diff
    --exit-code` (clean-tree check), then `make coverage helm-lint`.

##### 47. `.github/workflows/test-e2e.yml` (Create, generated then edited)

*   **Type / Scope**: e2e pipeline.
*   **Proposed Changes**: kind with Kubernetes 1.30 (the minimum; node image
    pinned by digest in the workflow) and OpenFGA v1.10.0.

##### 48. `.github/workflows/release.yml` (Create)

*   **Type / Scope**: Release pipeline.
*   **Proposed Changes**: On a tag `vX.Y.Z`: build and push the image
    `ghcr.io/kraftr-tech/fga-topology-operator:vX.Y.Z`; `make helm-chart
    IMG=ghcr.io/kraftr-tech/fga-topology-operator:vX.Y.Z` (which runs
    `build-installer`; attach `dist/install.yaml`); `helm package dist/chart
    --version X.Y.Z --app-version vX.Y.Z`; `helm push` to
    `oci://ghcr.io/kraftr-tech/charts`. The workflow has `permissions: packages:
    write`.

#### Documentation

##### 49. `README.md` (Modify, generated)

*   **Type / Scope**: Project documentation.
*   **Proposed Changes**: Replaces the scaffold text: purpose (from "The
    Problem"); what it does not do (Non-Goals); install with Helm or
    `install.yaml`; quick start (CUJ 1); consumer contract (ConfigMap keys,
    pin `FGA_MODEL_ID`, apply the CRs in a unit that the backend's unit depends
    on); support matrix; uninstall (nothing is removed from the server);
    related projects (the five audited in A5, with the differences).

##### 50. `docs/consumer-guide.md` (Create)

*   **Type / Scope**: User guide.
*   **Proposed Changes**: Recommended layout: the CRs in their own GitOps unit,
    the backend in a second unit that depends on it (Flux `dependsOn` with
    health checks, Argo CD sync waves and health); with plain `kubectl`,
    `kubectl wait --for=condition=Ready` on the CRs before applying the
    backend; model upgrade procedure (CUJ 2) and when to delete an old
    `FGAModel`; revoking a bootstrap tuple (CUJ 4); splitting more than 50
    tuples; business rules through the example policy; OpenFGA identifiers are
    case-sensitive.

##### 51. `docs/security.md` (Create)

*   **Type / Scope**: Threat model.
*   **Proposed Changes**: The Security model section, plus the recommendation
    to enable authentication on every reachable OpenFGA server.

##### 52. `docs/operations.md` (Create)

*   **Type / Scope**: Operations guide.
*   **Proposed Changes**: Condition and reason reference with the action for
    each; pinning the store ID; restore procedure (CUJ 3), including removing
    by hand a tuple deleted from Git during the restore; cleaning up the
    server after deleting an application (CUJ 5) with the `fga` CLI; metrics
    and the two alerts from "Observability".

##### 53. `docs/crd-ref-docs.yaml` (Create)

*   **Type / Scope**: API reference generator configuration.
*   **Proposed Changes**: Source path `api/v1alpha1`, Markdown renderer.

##### 54. `docs/api-reference.md` (Create, generated)

*   **Type / Scope**: API reference.
*   **Proposed Changes**: Output of `make api-docs`.

### Verification Plan

*   **Compilation/Build**: `make build docker-build build-installer`; `make
    manifests generate` leaves the tree clean.
*   **Unit Tests**: `make test` (unit and envtest).
*   **Static Analysis & Linting**: `make lint` (golangci-lint with the
    `depguard` rule), `make helm-lint`.
*   **Test Coverage Requirement**: 85% statement coverage on
    `internal/model`, `internal/tuples`, `internal/status`,
    `internal/publish`, enforced by `make coverage`; one envtest case per row
    of "Condition reasons" (a review checklist item, not checked by a tool).
*   **E2E/Integration**: `make test-e2e` on kind (Kubernetes 1.30) against
    OpenFGA v1.10.0 with a Postgres datastore (CUJ 1 to 5, V4, V5, RBAC
    check).
