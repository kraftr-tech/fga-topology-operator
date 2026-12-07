# Security model

This page states what the FGA Topology Operator guarantees, what it does not,
and the permissions it holds.

## Recommendation

**Enable authentication on every OpenFGA server the operator can reach**
(preshared keys or OIDC), and restrict network access to it. The operator
does not filter endpoints: the server's authentication and the network are
what refuse a call that should not happen.

## What the operator guarantees

- Within one namespace and one `FGAServer`, a store has exactly one
  `FGAStore`. A second `FGAStore` that resolves to the same store ID is
  refused with `StoreIdConflict`.
- Credentials never leave their namespace. An `FGAServer` reads only Secrets
  of its own namespace, the operator never copies a credential, and the
  published ConfigMaps contain only the API URL, the store ID and the model
  ID.
- The operator never deletes a store or a model, and deletes a tuple only
  when it was declared in an `FGATupleSet`, applied by it, and removed from
  its spec while no other set on the store declares it.
- The operator never overwrites or deletes a ConfigMap it does not own (a
  controller owner reference to the custom resource).

## What it does not guarantee

- **Credentials are server-wide.** OpenFGA preshared keys and client
  credentials give access to every store of a server, with or without this
  operator. Store-scoped access control exists only as an experimental,
  OIDC-only server feature and is not used.
- **No isolation between namespaces on a shared server.** Two namespaces with
  credentials for the same server can both reference the same store ID; the
  operator does not detect this across namespaces. Give each tenant its own
  OpenFGA server (or its own credentials, once the server supports
  store-scoped access) when tenants must not see each other's stores.
- **Any reachable URL.** A tenant can point an `FGAServer` at any URL the
  operator can reach, including another tenant's OpenFGA server. That
  server's authentication and the network must refuse the call. A network
  policy on the operator's egress narrows what it can reach.
- **Store names are observable.** `StoreNameConflict` reveals that a store
  with a given name exists on the server.
- **Business rules are yours.** The CRDs check the shape of tuples only. Use
  a `ValidatingAdmissionPolicy` (example in
  [config/policies/tuple-rules.yaml](../config/policies/tuple-rules.yaml)) for
  rules such as allowed users or domains, and RBAC to decide who may create
  `FGATupleSet` objects: a bootstrap tuple can grant administration of an API.

## Operator RBAC

One ClusterRole with exactly these rules:

| API group | Resources | Verbs |
| --- | --- | --- |
| `openfga.kraftr.io` | `fgaservers`, `fgastores`, `fgamodels`, `fgatuplesets` | get, list, watch |
| `openfga.kraftr.io` | the same four, `/status` | get, update, patch |
| `openfga.kraftr.io` | the same four, `/finalizers` | update |
| `""` | `configmaps` | get, list, watch, create, update, patch, delete |
| `""` | `secrets` | get |
| `""` | `events` | create, patch |
| `events.k8s.io` | `events` | create, patch |

- Secrets: `get` only. No `list`, `watch` or write verb; Secrets are read
  on demand and never cached.
- `/finalizers` is needed only to set `blockOwnerDeletion` on the owner
  reference of the published ConfigMaps. The operator adds no finalizer.
- ConfigMaps are watched only when they carry the label
  `openfga.kraftr.io/managed-by: fga-topology-operator`.
- Leader election uses a namespaced Role on `coordination.k8s.io` leases in
  the operator's namespace.

The e2e suite checks this table against a live cluster with
`kubectl auth can-i`.

## Tenant roles

Two ClusterRoles aggregate into the built-in roles:

| ClusterRole | Aggregates into | Verbs on the four kinds |
| --- | --- | --- |
| `fga-topology-operator-openfga-edit` | `edit` (and so `admin`) | get, list, watch, create, update, patch, delete, deletecollection |
| `fga-topology-operator-openfga-view` | `view` | get, list, watch |

They cover the main resources only: `status` is written by the operator
alone. Anyone who can edit an `FGATupleSet` in a namespace can grant
bootstrap relations on that namespace's store; bind `edit` accordingly.

## Reporting a vulnerability

Open a private security advisory on the GitHub repository rather than a
public issue.
