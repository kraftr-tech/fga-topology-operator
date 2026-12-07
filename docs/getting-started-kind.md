# Getting started on kind

This walkthrough runs everything on your machine: a [kind](https://kind.sigs.k8s.io)
cluster, an OpenFGA server with a Postgres datastore, the operator built from
source, and the five user journeys of the design (first install, model
upgrade, cluster rebuild, revocation, removal). It takes about 15 minutes.

The last section runs the same journeys as an automated test suite.

## Prerequisites

- Docker (Docker Desktop, OrbStack, Colima or Podman with a Docker socket),
  with about 4 GB of memory available.
- [mise](https://mise.jdx.dev). Every other tool (Go, task, kind, kubectl,
  helm, kubebuilder, the `fga` CLI...) is pinned in `mise.toml`.

```sh
git clone https://github.com/kraftr-tech/fga-topology-operator.git
cd fga-topology-operator
mise install
```

Run the commands below in a shell where mise is active (`mise activate`), or
prefix them with `mise exec --`. `task --list` shows every task.

## 1. Create the cluster, OpenFGA and the operator

```sh
task kind:create      # kind cluster "fga-topology-operator", Kubernetes 1.30
task kind:openfga     # Postgres + OpenFGA v1.10.0 in namespace openfga, preshared key "e2e-preshared-key"
task kind:deploy      # builds the operator image, loads it into kind, installs dist/chart
```

Check that both are running:

```sh
kubectl -n openfga get pods
kubectl -n fga-topology-operator-system get pods
```

To talk to OpenFGA from your machine, keep a port-forward open in a second
terminal and configure the `fga` CLI:

```sh
kubectl -n openfga port-forward svc/openfga 8080:8080
```

```sh
export FGA_API_URL=http://localhost:8080 FGA_API_TOKEN=e2e-preshared-key
fga store list
```

## 2. CUJ 1: first install of a backend

The fixtures of the e2e suite are ready-made examples:
[`test/e2e/testdata`](../test/e2e/testdata).

```sh
kubectl create namespace shop
kubectl apply -f test/e2e/testdata/cuj1-authz.yaml
kubectl -n shop wait --for=condition=Ready \
  fgaserver/openfga fgastore/shop fgamodel/shop-v1 fgatupleset/shop-admins --timeout=3m
kubectl -n shop get openfga
```

```text
NAME                                 STORE ID                     MODEL ID                     READY
fgamodel.openfga.kraftr.io/shop-v1   01M998W525VZT24MCZX8SH5WHE   01M998W533QE16E5SF4G5NQTVJ   True

NAME                                  ENDPOINT                                        READY   AGE
fgaserver.openfga.kraftr.io/openfga   http://openfga.openfga.svc.cluster.local:8080   True    16s

NAME                              STORE ID                     READY   AGE
fgastore.openfga.kraftr.io/shop   01M998W525VZT24MCZX8SH5WHE   True    16s

NAME                                        MODEL     APPLIED   READY
fgatupleset.openfga.kraftr.io/shop-admins   shop-v1   2         True
```

`kubectl get openfga -o wide` adds the reason of `Ready`.

The operator created the store, published the model, wrote two tuples and
published the ConfigMaps:

```sh
kubectl -n shop get configmap shop-fga-v1 -o yaml
STORE_ID=$(kubectl -n shop get fgastore shop -o jsonpath='{.status.storeId}')
fga tuple read --store-id "$STORE_ID" --output-format simple-json
kubectl -n shop get events --sort-by=.lastTimestamp
```

Start the backend. It is a `busybox` that prints the IDs it receives:

```sh
kubectl apply -f test/e2e/testdata/cuj1-app.yaml
kubectl -n shop rollout status deployment/shop-app
kubectl -n shop logs deployment/shop-app
```

```text
FGA_API_URL=http://openfga.openfga.svc.cluster.local:8080
FGA_MODEL_ID=01KC...
FGA_STORE_ID=01KC...
```

Finally, pin the store ID. The operator asks for it in a condition:

```sh
kubectl -n shop get fgastore shop \
  -o jsonpath='{.status.conditions[?(@.type=="StoreIdNotPinned")].message}{"\n"}'
kubectl -n shop patch fgastore shop --type=merge -p "{\"spec\":{\"storeId\":\"$STORE_ID\"}}"
```

In a real repository you would commit `storeId` in the manifest instead. The
field can be set once and never changed:

```sh
kubectl -n shop patch fgastore shop --type=merge -p '{"spec":{"storeId":"01HV000000000000000000000A"}}'
# The FGAStore "shop" is invalid: spec: Invalid value: "object": storeId can be set once and then neither changed nor removed
```

## 3. CUJ 2: upgrade the model with a rolling update

```sh
kubectl apply -f test/e2e/testdata/cuj2-upgrade.yaml
kubectl -n shop wait --for=condition=Ready fgamodel/shop-v2 fgatupleset/shop-admins --timeout=3m
kubectl -n shop get fgamodels
kubectl -n shop rollout status deployment/shop-app
kubectl -n shop logs deployment/shop-app | grep FGA_MODEL_ID
```

`shop-v2` has its own model ID and ConfigMap `shop-fga-v2`; `shop-fga-v1` is
unchanged for pods still on v1. The tuple set now writes against `shop-v2`.

Try an invalid model to see how errors surface:

```sh
cat <<'EOF' | kubectl apply -f -
apiVersion: openfga.kraftr.io/v1alpha1
kind: FGAModel
metadata: {name: broken, namespace: shop}
spec:
  storeRef: {name: shop}
  dsl: |
    model
      schema 1.1
    type user
      relations
        define owner: [nope]
EOF
sleep 5; kubectl -n shop get fgamodel broken -o wide
kubectl -n shop delete fgamodel broken
```

```text
NAME     STORE ID   MODEL ID   READY   REASON          AGE
broken                         False   ModelRejected   4s
```

The condition message carries the server's explanation (`the relation type
'nope' on 'owner' in object type 'user' is not valid`). A syntax error is
caught before any server call, with reason `InvalidModel`.

## 4. CUJ 4: revoke a bootstrap administrator

```sh
kubectl apply -f test/e2e/testdata/cuj4-revoke.yaml
kubectl -n shop wait --for=condition=Ready fgatupleset/shop-admins --timeout=3m
kubectl -n shop get events --field-selector reason=TuplesApplied
fga tuple read --store-id "$STORE_ID" --output-format simple-json
```

Only `user:bob@example.com` is left: the operator deleted the tuple you
removed from the spec.

Drift healing: delete Bob's tuple behind the operator's back and wait one
resync (5 minutes), or touch the object to reconcile at once:

```sh
fga tuple delete --store-id "$STORE_ID" user:bob@example.com admin api:shop
kubectl -n shop annotate fgatupleset shop-admins demo/touch="$(date +%s)" --overwrite
sleep 5; fga tuple read --store-id "$STORE_ID" --output-format simple-json
```

## 5. CUJ 3: rebuild from Git

Lose every status, as after a cluster rebuild, by deleting all the custom
resources, then re-apply them with the pinned store ID:

```sh
kubectl -n shop delete fgatuplesets,fgamodels,fgastores,fgaservers --all
# Insert "storeId" under the FGAStore's spec.name, as it would be in Git.
awk -v id="$STORE_ID" '{print} prev=="    name: openfga" && $0=="  name: shop" {print "  storeId: " id} {prev=$0}' \
  test/e2e/testdata/cuj1-authz.yaml | kubectl apply -f -
kubectl apply -f test/e2e/testdata/cuj2-upgrade.yaml -f test/e2e/testdata/cuj4-revoke.yaml
kubectl -n shop wait --for=condition=Ready fgastore/shop fgamodel/shop-v1 fgamodel/shop-v2 fgatupleset/shop-admins --timeout=3m
kubectl -n shop get openfga
kubectl -n shop get events --field-selector reason=StoreAdopted
kubectl -n shop get events --field-selector reason=ModelReused
fga store list
```

Same store ID, same model IDs, still one store named `shop`: nothing was
created on the server.

Try the same without the pinned ID: delete the custom resources again and
apply `cuj1-authz.yaml` as is. The `FGAStore` stops with `StoreNameConflict`
and lists the existing store's ID instead of creating a second store named
`shop`; pin the ID with `kubectl patch` as in step 2 and it becomes `Ready`.

## 6. CUJ 5: remove an application

```sh
kubectl apply -f test/e2e/testdata/cuj5-preview-42.yaml
kubectl -n preview-42 wait --for=condition=Ready fgatupleset/preview-admins --timeout=3m
PREVIEW_ID=$(kubectl -n preview-42 get fgastore preview -o jsonpath='{.status.storeId}')
kubectl delete namespace preview-42     # immediate: no finalizers
fga store get --store-id "$PREVIEW_ID"  # the store is still on the server
fga store delete --store-id "$PREVIEW_ID"
```

## 7. Optional: business rules with a ValidatingAdmissionPolicy

```sh
kubectl apply -f config/policies/tuple-rules.yaml
cat <<'EOF' | kubectl apply -f -
apiVersion: openfga.kraftr.io/v1alpha1
kind: FGATupleSet
metadata: {name: bad-admins, namespace: shop}
spec:
  modelRef: {name: shop-v2}
  tuples:
  - {user: "user:Mallory@evil.test", relation: admin, object: "api:shop"}
EOF
```

The API server refuses the object before the operator sees it:

```text
The fgatuplesets "bad-admins" is invalid: : ValidatingAdmissionPolicy 'fga-tuple-rules'
with binding 'fga-tuple-rules' denied request: user identifiers must be lowercase: user:Mallory@evil.test
```

With `user:mallory@evil.test` the second rule refuses the domain instead. Remove the policy with
`kubectl delete -f config/policies/tuple-rules.yaml`.

## 8. Observe the operator

```sh
kubectl -n fga-topology-operator-system logs deploy/fga-topology-operator-controller-manager
```

Metrics are served over HTTPS with authentication on port 8443:

```sh
kubectl create clusterrolebinding fga-metrics-demo \
  --clusterrole=fga-topology-operator-metrics-reader --serviceaccount=default:default
TOKEN=$(kubectl create token default)
kubectl -n fga-topology-operator-system port-forward svc/fga-topology-operator-controller-manager-metrics-service 8443:8443 &
curl -sk -H "Authorization: Bearer $TOKEN" https://localhost:8443/metrics | grep fga_topology_operator
```

## 9. Clean up

```sh
task kind:delete
```

## Run the automated test suite

`task test-e2e` does all of the above from scratch and checks the results:

```sh
task test-e2e                    # creates the cluster, runs the suite, deletes the cluster
task test-e2e KEEP_CLUSTER=true  # keeps the cluster for inspection afterwards
```

The suite ([`test/e2e`](../test/e2e)) checks:

- the operator's RBAC against the design's table with `kubectl auth can-i`,
  including that it cannot list, watch or patch Secrets;
- CUJ 1 to 5 as above, reading the server through a port-forward;
- V4: a raw `Write` of 101 tuple keys is refused by OpenFGA, which is why an
  `FGATupleSet` is limited to 50 tuples;
- V5: a model whose status is wiped finds its model again on the Postgres
  datastore by content hash;
- no `forbidden` error in the operator's logs.

On an existing cluster (for example after `KEEP_CLUSTER=true`), rerun only the
tests:

```sh
kubectl delete namespace shop --ignore-not-found
go test -tags=e2e ./test/e2e/ -v -ginkgo.v
```

Variables: `KIND_CLUSTER` (cluster name), `KIND_NODE_IMAGE` (Kubernetes
version), `OPENFGA_CHART_VERSION`. For example, to try a newer Kubernetes:

```sh
task test-e2e KIND_NODE_IMAGE=kindest/node:v1.35.0
```
