# Operations guide

This guide is for the people who run the FGA Topology Operator and answer its
alerts. For how application teams use the custom resources, see the
[consumer guide](consumer-guide.md).

## How the operator behaves

- One operator per cluster serves every namespace. It connects to existing
  OpenFGA servers and never deploys them.
- Every object is reconciled on change and every `--resync-interval`
  (default `5m`, flag of the manager) to correct drift on the server.
- No kind has a finalizer. Deleting a custom resource makes no call to the
  server; its ConfigMap is garbage-collected through its owner reference.
- The operator never deletes a store or a model. It deletes a tuple only when
  an `FGATupleSet` applied it and it was later removed from that set's spec
  while no other set on the same store declares it.
- Secrets are read on demand (no cache, no `list` or `watch`); a rotated
  Secret is used from the next reconcile.

Useful commands:

```sh
kubectl get openfga -A                         # every FGA* object, with Ready
kubectl get openfga -A -o wide                 # adds the Ready reason
kubectl -n shop describe fgatupleset shop-admins
kubectl -n shop get events --field-selector involvedObject.name=shop-admins
kubectl -n fga-topology-operator-system logs deploy/fga-topology-operator-controller-manager
```

## Conditions and reasons

Every kind reports four conditions:

| Condition | Meaning |
| --- | --- |
| `Ready` | `True`: the current generation (`observedGeneration`) has converged on the server. |
| `Reconciling` | `True`: work is in progress or will be retried after a transient error. |
| `Stalled` | `True`: a human must act. Same reason as `Ready`. |
| `ServerReachable` | `False`: the last call got no usable answer from the server. |

An object that has already converged stays `Ready=True` during a server
outage: only `ServerReachable` turns `False`. An OpenFGA outage therefore
does not block unrelated deploys that wait on `Ready`.

`FGAStore` also has `StoreIdNotPinned`, which is informational (see
[Pinning the store ID](#pinning-the-store-id)).

A Warning Event with the reason as its reason is emitted when an object
enters a reason marked "Warning" below.

### Transient: the operator retries with backoff

| Reason | Kinds | Warning | Cause | Action |
| --- | --- | --- | --- | --- |
| `Progressing` | all | | A new generation is being reconciled. | None. |
| `ServerUnreachable` | all | yes | Transport error, timeout, HTTP 429 or 5xx. | Check the server, the endpoint, DNS and network policies between the operator and the server. |
| `Unauthenticated` | all | yes | HTTP 401 or 403, or the token request was refused. | Check the preshared key or the OIDC client (ID, secret, audience, scopes, issuer). |
| `SecretUnavailable` | all | yes | A referenced Secret or key is missing, or the CA does not parse. | Create the Secret in the object's namespace with the expected key. |
| `UnexpectedResponse` | all | yes | The server answered outside the documented API (for example a proxy page). | Check that the endpoint points at the OpenFGA HTTP API, not at a gateway or the playground. |
| `ConfigMapApplyConflict` | `FGAStore`, `FGAModel` | | Another writer created the ConfigMap between the read and the first write. | Usually resolves itself; if it persists, see `ConfigMapConflict`. |

### Waiting on another object

| Reason | Kinds | Cause | Action |
| --- | --- | --- | --- |
| `ServerNotFound` | `FGAStore`, `FGAModel`, `FGATupleSet` | The referenced `FGAServer` does not exist. | Create it, or fix `serverRef`. |
| `StoreNotReady` | `FGAModel` | The referenced `FGAStore` is missing or not `Ready`. | Look at the store's own reason. |
| `ModelNotReady` | `FGATupleSet` | The referenced `FGAModel` is missing or not `Ready`. | Look at the model's own reason. |

### Stalled: a human must act

| Reason | Kinds | Cause | Action |
| --- | --- | --- | --- |
| `StoreNameConflict` | `FGAStore` | No `storeId` is pinned and the server already has a store with this name. The message lists the IDs. | If one of them is this application's store, pin it in `spec.storeId`. Otherwise choose another `name`. Also happens after a crash between store creation and the status write: pin the ID named in the message. |
| `StoreNotFound` | `FGAStore` | The pinned or recorded store ID does not exist on the server. | The operator never recreates a store with a known ID. Restore the server's database, or create a new `FGAStore` object without `storeId`. |
| `StoreIdConflict` | `FGAStore` | An older `FGAStore` in the same namespace, on the same server, resolves to the same store ID. | Delete the newer object; one store has one owner per namespace. |
| `ConfigMapConflict` | `FGAStore`, `FGAModel` | A ConfigMap with the target name exists and is not owned by this object. | Choose another name, or delete the ConfigMap if it is stale. The operator never overwrites or deletes it. |
| `InvalidModel` | `FGAModel` | The DSL or JSON does not compile. The message is the parser's. | Fix the model in Git; create a new `FGAModel` (the spec is immutable). `fga model validate` gives the same errors locally. |
| `ModelRejected` | `FGAModel` | The server refused the model. The message is the server's. | Fix the model; check server limits such as `max-types-per-authorization-model`. |
| `ModelNotFound` | `FGAModel` | The model ID recorded in status no longer exists on the server. | The published ID is never changed silently. Restore the server's database, or delete and recreate the `FGAModel`: it then reuses a model with the same content or writes a new one. |
| `InvalidTuple` | `FGATupleSet` | The server rejected a tuple against the model. Nothing was written. | Fix the tuple or `modelRef`. |
| `WriteLimitExceeded` | `FGATupleSet` | The server's `max-tuples-per-write` is below 100. | Raise it to 100 or more (the default), or split the set. |
| `UnsupportedServerVersion` | `FGATupleSet` | The server ignored the conflict options of `Write`: it is older than v1.10.0. | Upgrade OpenFGA. |

`Stalled` objects are retried every resync interval, so a fix on the server
side (for example a restored store) is picked up without touching the object.

## Pinning the store ID

While `FGAStore.spec.storeId` is empty, the store has condition
`StoreIdNotPinned=True` with the ID to copy:

```sh
kubectl get fgastores -A -o jsonpath='{range .items[?(@.status.conditions[*].type=="StoreIdNotPinned")]}{.metadata.namespace}/{.metadata.name}: {.status.storeId}{"\n"}{end}'
```

Pin it in Git:

```yaml
spec:
  storeId: 01JF3Q4W9V8Y7X6Z5A4B3C2D1E
```

An unpinned store survives restarts (the ID is in `status`) but not a lost
status: after a cluster restore, the operator would find a store with this
name and stop with `StoreNameConflict` instead of creating a second one.

## Restoring a cluster from Git

With every `storeId` pinned, re-syncing Git on a new cluster is enough:

- `FGAStore` adopts the pinned store (Event `StoreAdopted`).
- `FGAModel` finds its model on the server by content hash and reuses its ID
  (Event `ModelReused`). The ConfigMaps get the same IDs as before.
- `FGATupleSet` re-sends its tuples with "ignore if it exists": nothing
  changes on the server, and `status.applied` is rebuilt.

No store, model or tuple is created or deleted.

**Limit.** A tuple removed from Git in the same sync that rebuilds the
cluster is in no `status.applied`, so it stays on the server. Remove it by
hand, with the [`fga` CLI](https://github.com/openfga/cli):

```sh
export FGA_API_URL=https://openfga.example.com FGA_API_TOKEN=<preshared key>
fga tuple read --store-id <store-id> --user user:alice@example.com --relation admin --object api:shop
fga tuple delete --store-id <store-id> user:alice@example.com admin api:shop
```

The same applies to a tuple removed from Git while the `FGATupleSet` itself
was deleted.

## Cleaning up the server after removing an application

Deleting an application's namespace or custom resources leaves its store,
models and tuples on the server, on purpose. To delete them, note the store ID
first (from Git, or from the `FGAStore` status before deletion), then:

```sh
export FGA_API_URL=https://openfga.example.com FGA_API_TOKEN=<preshared key>
fga store get --store-id <store-id>       # check it is the right one
fga store delete --store-id <store-id>    # deletes the store with its models and tuples
```

## Metrics

The manager exposes metrics on its HTTPS metrics endpoint (authenticated;
grant `fga-topology-operator-metrics-reader` to your Prometheus service
account). Besides the controller-runtime metrics:

| Metric | Labels | Meaning |
| --- | --- | --- |
| `fga_topology_operator_requests_total` | `server` (`<namespace>/<name>` of the `FGAServer`), `method`, `code` | OpenFGA calls by outcome (`code` is the HTTP status, or `transport` for a transport error). |
| `fga_topology_operator_last_success_timestamp_seconds` | `kind`, `namespace`, `name` | Unix time of the last reconcile that reached `Ready=True`. |

The chart can create a `ServiceMonitor` (`prometheus.enabled` in
`values.yaml`) when the Prometheus Operator CRDs are installed.

### Alerts

```yaml
groups:
- name: fga-topology-operator
  rules:
  - alert: FGAStoreConflict
    # An FGAStore stuck on StoreNameConflict or StoreIdConflict for 15 minutes.
    # Needs kube-state-metrics with a custom resource state config for the
    # FGAStore Ready condition, or use the Warning Events instead.
    expr: |
      max by (namespace, name, reason) (
        kube_customresource_fgastore_ready_reason{reason=~"StoreNameConflict|StoreIdConflict"}
      ) == 1
    for: 15m
    labels: {severity: warning}
    annotations:
      summary: "FGAStore {{ $labels.namespace }}/{{ $labels.name }} is in {{ $labels.reason }}"
  - alert: FGAReconcileStale
    # No successful reconcile for 3 resync intervals (5m by default).
    expr: time() - fga_topology_operator_last_success_timestamp_seconds > 3 * 300
    for: 5m
    labels: {severity: warning}
    annotations:
      summary: "{{ $labels.kind }} {{ $labels.namespace }}/{{ $labels.name }} has not converged for 15 minutes"
```

The first alert depends on how you export custom resource conditions; adapt
the metric name to your kube-state-metrics configuration. The second only
needs the operator's own metric.

## Upgrading the operator

`helm upgrade` updates the CRDs, which are templates of the chart. Read the
release notes: `v1alpha1` may change in a breaking way between releases, with
a documented manual migration. `FGAStore.spec.storeId` and the ConfigMap keys
stay stable.
