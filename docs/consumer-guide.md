# Consumer guide

This guide is for teams whose backend uses OpenFGA and who declare its store,
model and bootstrap tuples with the FGA Topology Operator. It assumes the
operator is installed (see the [README](../README.md)) and that an OpenFGA
server is reachable from the cluster.

All examples use the namespace `shop`, an `FGAServer` named `openfga`, an
`FGAStore` named `shop`, models `shop-v1` and `shop-v2`, and an `FGATupleSet`
named `shop-admins`.

## The four kinds

| Kind | Holds | Publishes | Mutable |
| --- | --- | --- | --- |
| `FGAServer` | URL and credentials of an existing OpenFGA server | nothing | yes |
| `FGAStore` | one store on that server, and its pinned ID | `FGA_API_URL`, `FGA_STORE_ID` | only `storeId` (unset to set, once) and `publishConnection` |
| `FGAModel` | one model version (DSL or JSON) | `FGA_API_URL`, `FGA_STORE_ID`, `FGA_MODEL_ID` | no: publish a new version as a new object |
| `FGATupleSet` | up to 50 bootstrap tuples written against one model | nothing | yes |

Every object references the others by name in its own namespace. Every kind
reports `Ready`, `Reconciling`, `Stalled` and `ServerReachable` conditions;
see [operations.md](operations.md#conditions-and-reasons) for each reason and
what to do about it.

## Recommended layout

Split each application into two GitOps units:

1. **`shop-authz`**: the `FGAServer`, its credential Secret (sealed or
   external), the `FGAStore`, the `FGAModel` objects and the `FGATupleSet`
   objects.
2. **`shop-app`**: the backend, reading `FGA_STORE_ID` and `FGA_MODEL_ID` from
   the ConfigMap of its model version. It **depends on** `shop-authz`, with
   health checks on the custom resources.

The backend then starts only once its store, model and tuples exist and match
Git.

### Flux

```yaml
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: shop-authz
  namespace: flux-system
spec:
  interval: 10m
  path: ./apps/shop/authz
  prune: true
  sourceRef: {kind: GitRepository, name: platform}
  wait: true            # health-checks every applied object, including the CRs (kstatus)
  timeout: 5m
---
apiVersion: kustomize.toolkit.fluxcd.io/v1
kind: Kustomization
metadata:
  name: shop-app
  namespace: flux-system
spec:
  dependsOn:
  - name: shop-authz
  interval: 10m
  path: ./apps/shop/app
  prune: true
  sourceRef: {kind: GitRepository, name: platform}
```

The conditions follow the [kstatus](https://github.com/kubernetes-sigs/cli-utils/blob/master/pkg/kstatus/README.md)
conventions, so `wait: true` (or explicit `healthChecks`) needs no custom
health check.

### Argo CD

Use sync waves inside one Application, or two Applications in an
app-of-apps with waves:

```yaml
metadata:
  annotations:
    argocd.argoproj.io/sync-wave: "-1"   # on every FGA* object of shop-authz
```

Argo CD needs a health check for custom resources. Add one for the group to
`argocd-cm`:

```yaml
data:
  resource.customizations.health.openfga.kraftr.io_FGAServer: &health |
    hs = {status = "Progressing", message = "Waiting for Ready"}
    if obj.status ~= nil and obj.status.conditions ~= nil then
      for _, c in ipairs(obj.status.conditions) do
        if c.type == "Stalled" and c.status == "True" then
          return {status = "Degraded", message = c.message}
        end
        if c.type == "Ready" and c.status == "True"
           and obj.status.observedGeneration == obj.metadata.generation then
          return {status = "Healthy", message = c.message}
        end
      end
    end
    return hs
  resource.customizations.health.openfga.kraftr.io_FGAStore: *health
  resource.customizations.health.openfga.kraftr.io_FGAModel: *health
  resource.customizations.health.openfga.kraftr.io_FGATupleSet: *health
```

YAML anchors are not resolved by every tool that edits `argocd-cm`; repeat
the script for each kind if yours does not support them.

### Plain kubectl

```sh
kubectl apply -f shop-authz/
kubectl -n shop wait --for=condition=Ready \
  fgaserver/openfga fgastore/shop fgamodel/shop-v1 fgatupleset/shop-admins --timeout=5m
kubectl apply -f shop-app/
```

## First install

1. Create the credential Secret, then apply `shop-authz`.
2. Wait for `Ready` (the GitOps tool does it for you).
3. The `FGAStore` reports the new store ID in the `StoreIdNotPinned`
   condition:

   ```sh
   kubectl -n shop get fgastore shop \
     -o jsonpath='{.status.conditions[?(@.type=="StoreIdNotPinned")].message}'
   ```

4. Copy the ID into `spec.storeId` and commit:

   ```yaml
   spec:
     serverRef: {name: openfga}
     name: shop
     storeId: 01JF3Q4W9V8Y7X6Z5A4B3C2D1E
   ```

   The condition disappears. From now on, a rebuilt cluster or a lost status
   adopts this store instead of looking for one by name. `storeId` can be set
   once and never changed or removed.

If you already have a store, set `spec.storeId` from the start: the operator
adopts it (Event `StoreAdopted`) and never creates a store. Without a pinned
ID, the operator refuses to create a store whose name already exists on the
server (`StoreNameConflict`), because OpenFGA allows duplicate names.

## Reading the IDs in the backend

Read the ConfigMap of the model version the code was written for, and pass
`FGA_MODEL_ID` as `authorization_model_id` in every OpenFGA call:

```yaml
containers:
- name: app
  image: registry.example.com/shop:1.4.0
  envFrom:
  - configMapRef:
      name: shop-fga-v1
```

Do not read "the latest model of the store": during an upgrade, pods of the
old version must keep the old model.

## Upgrading the model

`FGAModel` is immutable. A new model version is a new object with its own
ConfigMap. In **one commit**:

1. Add `FGAModel` `shop-v2` (ConfigMap `shop-fga-v2`) to `shop-authz`.
2. Change `shop-admins.spec.modelRef` to `shop-v2`, so the bootstrap tuples
   are re-validated against the new model.
3. In `shop-app`, change the image and the ConfigMap reference to
   `shop-fga-v2`.

```yaml
apiVersion: openfga.kraftr.io/v1alpha1
kind: FGAModel
metadata: {name: shop-v2, namespace: shop}
spec:
  storeRef: {name: shop}
  publishConnection:
    configMap: {name: shop-fga-v2}
  dsl: |
    model
      schema 1.1
    type user
    type api
      relations
        define admin: [user]
        define auditor: [user] or admin
        define viewer: [user, user:*] or auditor
```

The GitOps tool applies `shop-authz` and waits until `shop-v2` and
`shop-admins` are `Ready`, then rolls out `shop-app`. New pods read the new
model ID; old pods that restart during the rollout still read `shop-fga-v1`.

If a bootstrap tuple is not valid against `shop-v2`, `shop-admins` reports
`Ready=False`, reason `InvalidTuple`, with the server's message. Nothing is
written (the `Write` is atomic) and `shop-app` is not rolled out. Fix the
model or the tuple and commit again.

**Delete the old `FGAModel` in a later commit**, once no pod uses
`shop-fga-v1`. Deleting it removes its ConfigMap; the model stays on the
server (OpenFGA cannot delete models). Re-applying the same model content
later reuses its ID (the operator matches models by content hash).

## Bootstrap tuples

### Revoking a tuple

Remove it from the `FGATupleSet` spec and commit. On the next reconcile, the
operator sends one `Write` that re-sends the remaining tuples and deletes the
removed one, then emits Event `TuplesApplied` with the counts:

```sh
kubectl -n shop get events --field-selector reason=TuplesApplied
```

A tuple is deleted only when this set applied it before and no other
`FGATupleSet` on the same store still declares it.

Deleting the whole `FGATupleSet` does **not** revoke anything: its tuples stay
on the server. Empty the list first, wait for `Ready`, then delete the
object.

A tuple your application also wrote at runtime is deleted when you remove it
from the spec: the operator cannot tell the two apart. Keep runtime tuples and
bootstrap tuples distinct.

### Drift healing

Every reconcile (every 5 minutes by default) re-sends every declared tuple
with "ignore if it exists". A bootstrap tuple deleted on the server by hand
comes back.

### More than 50 tuples

An `FGATupleSet` holds at most 50 tuples, so that each reconcile is one
atomic `Write` within the server's limit of 100 tuple keys (50 writes and up
to 50 deletes). Split larger lists across several sets that reference the same
model:

```yaml
apiVersion: openfga.kraftr.io/v1alpha1
kind: FGATupleSet
metadata: {name: shop-admins, namespace: shop}
spec:
  modelRef: {name: shop-v1}
  tuples:
  - {user: "group:platform#member", relation: admin, object: "api:shop"}
---
apiVersion: openfga.kraftr.io/v1alpha1
kind: FGATupleSet
metadata: {name: shop-validators, namespace: shop}
spec:
  modelRef: {name: shop-v1}
  tuples:
  - {user: "user:carol@example.com", relation: validator, object: "api:shop"}
```

Moving a tuple from one set to another in one commit does not delete it: the
operator sees that another set still declares it.

### Identifiers are case-sensitive

OpenFGA compares identifiers byte for byte: `user:Alice@example.com` and
`user:alice@example.com` are two different users. Use the same
normalisation as your identity provider (usually lowercase emails or stable
subject IDs).

The CRD only checks the shape of each field (`type:id`, `type:*`,
`type:id#relation`). Duplicate tuples in one set are refused by the API
server.

### Business rules with a ValidatingAdmissionPolicy

Rules such as "users are lowercase emails in our domains" belong to the
cluster admin, not to the operator. The example policy in
[config/policies/tuple-rules.yaml](../config/policies/tuple-rules.yaml)
admits an `FGATupleSet` only when every user of type `user` is lowercase and
in a domain listed in a ConfigMap:

```sh
kubectl apply -f config/policies/tuple-rules.yaml
kubectl -n fga-topology-operator-system edit configmap fga-tuple-rules   # allowedDomains: example.com, example.org
```

A refused object never reaches the operator:

```text
The fgatuplesets "shop-admins" is invalid: : ValidatingAdmissionPolicy 'fga-tuple-rules'
with binding 'fga-tuple-rules' denied request: user identifiers must be lowercase: user:Alice@example.com
```

Adapt the CEL expressions to your own rules.

## Connecting to the server

Every Secret referenced by an `FGAServer` must be in the same namespace.

```yaml
# No authentication (development only).
auth:
  none: {}
```

```yaml
# Preshared key.
auth:
  presharedKey:
    secretRef: {name: openfga-preshared-key, key: key}
```

```yaml
# OIDC client credentials. tokenIssuer is used as the token URL when it has a
# path; otherwise /oauth/token is appended.
auth:
  clientCredentials:
    tokenIssuer: https://issuer.example.com
    audience: openfga
    clientId: fga-topology-operator
    clientSecretRef: {name: openfga-oidc, key: secret}
    scopes: [openfga]
```

```yaml
# A private CA for an https endpoint (also used for the token URL).
spec:
  endpoint: https://openfga.authz.svc:8080
  tls:
    caSecretRef: {name: openfga-ca, key: ca.crt}
```

Set `clientEndpoint` when the backend reaches the server through another URL
than the operator does; it is published as `FGA_API_URL`. The ConfigMaps never
contain credentials: give the backend its own.

A rotated Secret is used from the next reconcile, at most one resync
interval (5 minutes by default) after the rotation.

## Removing an application

Deleting the namespace, or the custom resources, makes no call to the server.
The ConfigMaps go with their custom resources. The store, its models and its
tuples stay on the server; [operations.md](operations.md#cleaning-up-the-server-after-removing-an-application)
shows how to delete them by hand.
