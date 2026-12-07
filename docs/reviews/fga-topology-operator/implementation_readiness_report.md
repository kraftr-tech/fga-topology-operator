# Goldfish Review Report

**Target:** `docs/designs/fga-topology-operator.md` (`DetailedRange, lines 1060-1637`, "## Detailed Implementation Plan" to end of file)

## Reviewer Status

| Reviewer | Status |
| --- | --- |
| `implementation-readiness` | completed |
| `codebase-details` | completed |
| `style` | completed |

Overall verdict from both technical reviewers: **not ready for implementation.**

Severity breakdown after deduplication: **3 Blockers, 19 Major, 9 Nits** (31 findings).

Scope notes:
- The repository is greenfield (only `docs/` exists), so there was no existing code to check against.
- Claims about Kubebuilder v4, controller-runtime, openfga go-sdk and kstatus were checked on their own merits. Claims a reviewer could not confirm against upstream sources are marked **unverifiable**.

## Prioritized Findings (Blockers -> Major -> Nits)

### 1. The Secret watch contradicts the RBAC and cache design, and relies on an undefined index - Severity: Blocker
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`, `style`
* **Affected Scope:** Lines 1242, 1250-1257, 1265-1266, 1310, 1469-1474 (against design line 663)
* **Discrepancy Description**:
  - Item 20 has the server reconciler watch Secrets with a "metadata-only watch". A metadata-only watch is still an informer, so it needs cluster-wide `list` and `watch` on Secrets.
  - The Security model (line 663) and item 41 (line 1474) grant only `get` and `patch` on Secrets. Item 18 also removes Secrets from the cache (line 1242).
  - Item 20 relies on "the index of secret names", and item 24a is triggered "through the indexes". Item 19 lists every field index and defines neither one.
  - As written, the manager either fails at runtime on RBAC errors or quietly widens RBAC and breaks the security model.
* **Rationale & Recommendation**: Choose one approach and write it into items 18, 19, 20, 24a, 41 and the Security model:
  - **Option A:** Drop the Secret watch. Detect rotation through `--resync-interval` plus the Secret `resourceVersion` in the factory key, read through `APIReader` on each reconcile.
  - **Option B:** Grant `list`/`watch` on Secret metadata, update the Security model to say so, and add a named index to item 19 (for example `spec.secretRefs` keyed as `<ns>/<name>`).

  In either case, name each index explicitly in items 20 and 24a instead of writing "the indexes".

### 2. Operator RBAC is missing verbs the plan needs - Severity: Blocker
* **Reviewer Lens:** `codebase-details`, `implementation-readiness`
* **Affected Scope:** Lines 1242, 1275, 1282, 1459, 1469-1474 (rules taken from design lines 661-665)
* **Discrepancy Description**:
  - ConfigMap publication uses server-side apply (item 39). SSA is a PATCH, but ConfigMaps get only create/update/delete.
  - The label-filtered ConfigMap cache and the "owned ConfigMaps" watches also need `get`/`list`/`watch`.
  - Adding or removing finalizers on the custom resources needs `update`/`patch` on the main resource, not only on "status and finalizers".
  - Reading `FGAStoreClaim` through the cache needs `get`/`list`/`watch`.
  - envtest does not enforce RBAC. `make test` would pass, and the failure would appear only in e2e or in production.
* **Rationale & Recommendation**: In item 41, list every `+kubebuilder:rbac` marker, one line each, with group, resource and verbs. Mirror the changes in the Security model.

### 3. ConfigMap publishing cannot detect conflicts with unlabeled ConfigMaps - Severity: Blocker
* **Reviewer Lens:** `implementation-readiness` (Blocker), `codebase-details` (Major)
* **Affected Scope:** Lines 1242-1243, 1455-1460 (against design line 335)
* **Discrepancy Description**:
  - Item 18 limits the ConfigMap cache to objects with the `managed-by` label. A ConfigMap that someone else owns has no such label, so a cached `Get` returns NotFound.
  - `Publish` would then apply over that ConfigMap, or get a field-manager conflict from SSA, instead of returning `ErrConflict`. Either way the design's `ConfigMapConflict` rule is broken.
* **Rationale & Recommendation**:
  - Specify that `Publish` first does a `Get` through `APIReader`, and map each outcome to a result: NotFound, found with our owner reference, found without it.
  - Specify the apply options: field manager `fga-topology-operator`, and whether `ForceOwnership` is used.

### 4. No phases or checkpoints - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1060-1633
* **Discrepancy Description**: The readiness standard requires work in incremental phases, each leaving the tree buildable and testable. The plan is one flat list of about 60 files with a single verification step at the end.
* **Rationale & Recommendation**: Group the items into phases, each ending with a passing `make` target. For example:
  1. Scaffold and API types, plus CEL envtest (`make manifests generate build test`).
  2. `internal/openfga` and its fake.
  3. Domain packages: `model`, `tuples`, `claims`, `status`, `publish`.
  4. Controllers in order: server, store, model, tuple set.
  5. Secret guard and admission policy.
  6. Helm chart and its sync check.
  7. e2e tests and CI.

### 5. The file list does not match what Kubebuilder v4 generates - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1062-1067, 1259-1318, 1476-1481, 1488-1493, 1536, 1559-1569, 1580
* **Discrepancy Description**:
  - `kubebuilder create api --controller` generates `<kind>_controller.go` and `<kind>_controller_test.go` per kind (for example `fgaserver_controller.go` and `clusterfgaserver_controller.go`). Items 20-23 call `server_controller.go`, `store_controller.go` and the others "generated then edited". Item 20 merges two generated controllers into one without saying so.
  - Kubebuilder also generates files the plan never lists as Delete or Modify:
    - per-kind `*_editor_role.yaml`, `*_viewer_role.yaml` and (in recent v4) `*_admin_role.yaml`;
    - `config/rbac/metrics_*`, `config/prometheus` and `config/network-policy`;
    - per-kind samples and `README.md` (item 54 marks README as "Create").
  - Reviewers believe recent v4 also generates `.github/workflows/{lint,test,test-e2e}.yml`, `test/utils/utils.go` and `.devcontainer/`, which overlap items 51-52. **Unverifiable** without a pinned Kubebuilder release.
  - Item 42 says the per-kind roles "are removed" without naming them.
* **Rationale & Recommendation**:
  - Pin the Kubebuilder release.
  - Give the exact `create api` command for each kind, including `--resource --controller=false` for `FGAStoreClaim` to avoid the interactive prompt.
  - List every generated file to delete, rename or modify, so the write allowlist can be enforced.

### 6. Dependencies are missing or unpinned, and the `fluxcd/pkg/runtime` decision is open - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1062, 1071-1076, 1104, 1123-1130, 1215, 1388-1400, 1433-1436, 1447-1453 (against design lines 302-304)
* **Discrepancy Description**:
  - The design leaves "use `fluxcd/pkg/runtime` or write locally" undecided, and item 38 does not settle it.
  - Libraries used but not listed:
    - `k8s.io/apiextensions-apiserver` (for `apiextensionsv1.JSON`);
    - `sigs.k8s.io/cli-utils` (kstatus);
    - `prometheus/client_golang`;
    - a ULID library for the fake;
    - a property-testing library.
  - Tools used but not listed: `crd-ref-docs` (with its config file and renderer), `yq`, `helm` and `kustomize`.
  - Versions are left open: go-sdk is "v0.7.3 or later", and `openfga/language` and `openfga/api` have no version. These versions determine the golden hashes in item 35 and V5 hash equality, so they must be fixed.
* **Rationale & Recommendation**:
  - Pin every module and tool to an exact version.
  - Say how the Makefile installs the tools into `bin/`.
  - Record the `fluxcd/pkg/runtime` decision in item 38.

### 7. The generics-or-two-structs choice is left to the implementer - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`, `style`
* **Affected Scope:** Lines 1156-1160
* **Discrepancy Description**: "A type parameter ... (two concrete structs if `controller-gen` does not accept generics)" leaves the API shape open. Reviewers believe controller-gen does not support generic types in CRD schema generation (**unverifiable** here).
* **Rationale & Recommendation**:
  - Specify two concrete structs, `ServerConnection` and `ClusterServerConnection`, with their exact fields and `ServerAuth` variants.
  - Specify how the single reconciler in item 20 reads both, for example through an accessor interface.

### 8. Authentication transport, custom CA and raw HTTP model calls are not specified - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`, `style`
* **Affected Scope:** Lines 1358-1368
* **Discrepancy Description**:
  - The plan reuses "the same authenticated `http.Client`" as go-sdk but never says how go-sdk credentials are attached to a plain `http.Client`. This includes the client-credentials token fetch and refresh.
  - A reviewer recalls that go-sdk applies `Credentials` only when `Configuration.HTTPClient` is nil. If so, passing a custom client for the CA would silently turn authentication off (**unverifiable** against v0.7.3 source).
  - The OAuth2 token request would also bypass the custom CA.
  - The REST paths, the `openfgav1` request and response messages, and the `ListAuthorizationModels` pagination token are not named.
  - How `ProbeConflictOptions` maps the two expected error bodies to a verdict is not specified. The reason the probe needs an out-of-range value is also unclear (line 1367).
* **Rationale & Recommendation**:
  - Build the transport chain explicitly in `internal/openfga`:
    1. a TLS transport with the CA pool;
    2. a preshared-key header round-tripper, or `golang.org/x/oauth2/clientcredentials` with that client in the context;
    3. pass the result as `HTTPClient` with `Credentials` unset, and reuse it for the raw calls.
  - List each endpoint with its message types and the error-matching rule.
  - Add a test that the token request uses the custom CA.

### 9. The `Client` interface is not valid Go, and its value types are undefined - Severity: Major
* **Reviewer Lens:** `codebase-details`, `style`, `implementation-readiness`
* **Affected Scope:** Lines 1218, 1340-1356
* **Discrepancy Description**:
  - `ListStoresByName(ctx, name string)` makes `ctx` a `string`, and `Ping(ctx) error` uses `ctx` as a type name.
  - `Store`, `Tuple` and `TupleKey` are never defined. `TupleKey` is also used in `api/v1alpha1` (`Observed []TupleKey`) without saying which package owns it or how API types convert to client types.
  - It is not stated that `Ping` maps to `ListStores` with page size 1 (design line 391).
  - The name `ListAuthorizationModels` differs from the design's `ReadAuthorizationModels` (design line 518).
  - The signature of the `exists` callback in `Classify` is not given.
* **Rationale & Recommendation**:
  - Give compilable signatures with `ctx context.Context`.
  - Define the value types and their fields, and name the owning package of each type.
  - Align method names with the design.

### 10. The fake client cannot be injected, and the test double is underspecified - Severity: Major
* **Reviewer Lens:** `codebase-details`
* **Affected Scope:** Lines 1244-1245, 1315-1316, 1322-1323, 1380-1383, 1393-1400
* **Discrepancy Description**:
  - Reconcilers take a concrete `openfga.Factory`, yet envtest registers "`openfga/fake` as the client factory". There is no factory interface for the fake to satisfy.
  - The fake's switches (down, old server, write limit N, fail after N calls) have no API, no per-server scope and no concurrency guarantee.
  - The "crash between `CreateStore` and status write" test has no injection mechanism.
* **Rationale & Recommendation**:
  - Define a `ClientFactory` interface and say where the metrics wrapper and the probe cache sit.
  - Give the fake's constructor and setter signatures, whether its state is per endpoint, and that it is mutex-protected.

### 11. The Secret finalizer lifecycle is incomplete and its patch can race - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1302-1310
* **Discrepancy Description**:
  - The plan does not say how the finalizer is removed in two cases:
    - when a server switches to a different Secret, so the old Secret keeps the finalizer;
    - when the server object itself is deleted.
  - A JSON merge patch on `metadata.finalizers` replaces the whole list with no precondition. It can drop a finalizer that another controller added at the same time.
  - The trigger path ("through the indexes") does not say which watches or map functions run: store to server, and tuple set to store to server.
* **Rationale & Recommendation**:
  - Record the managed Secret names in server status, or remove the finalizer from any Secret that is no longer referenced. Add removal to server deletion.
  - Use an optimistic lock: a merge patch with `resourceVersion` and a retry on conflict, or a JSON Patch with a `test` op.
  - Spell out each watch.

### 12. Watches needed for the deletion chain are missing - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1259-1292 (notably 1265-1266, 1274-1275, 1281-1282)
* **Discrepancy Description**:
  - The server finalizer waits on stores (`ServerHasDependents`), but item 20 does not watch `FGAStore`.
  - The store finalizer waits on models and tuple sets (`StoreHasDependents`), but item 21 does not watch them.
  - As a result, each deletion step waits for `--resync-interval` (5 minutes), and CUJ 6 takes several resync periods.
* **Rationale & Recommendation**: For each controller, list every `Watches(...)` call with its source kind, predicate and map function (which index, and which key it produces). Otherwise, state an explicit `RequeueAfter` for each waiting reason.

### 13. No shared server-resolution helper, and the client factory key is incomplete - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1268-1292, 1377-1383 (against design lines 327-329)
* **Discrepancy Description**:
  - The store, model and tuple-set reconcilers all need the same steps: load the server, read its Secrets through `APIReader`, check `allowedNamespaces`, and call `Factory.For`. No file or function owns this logic.
  - `Factory.For` takes a single `secretResourceVersion`, but a server can reference both a credential Secret and a CA Secret. Rotating the CA would not refresh the client.
  - The probe verdict is cached per key. After an in-place server upgrade, a negative verdict stays until the operator restarts.
* **Rationale & Recommendation**:
  - Add a named helper, for example `ResolveServer(ctx, ref, namespace) (Client, *ServerConnection, error)`, in a named file.
  - Key the cache on a hash of `namespace/name@resourceVersion` for every referenced Secret.
  - Define a TTL or a re-probe rule for the "unsupported" verdict.

### 14. Hash and canonicalization rules are undefined - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1411-1417, 1427-1433 (against design line 166)
* **Discrepancy Description**:
  - `ConditionHash(c)` has no algorithm. `Context` is `apiextensionsv1.JSON`, whose key order can change, which would cause spurious delete-and-rewrite cycles.
  - `Compile` does not say how to handle JSON input without `schema_version`. The server fills that field in (V5), so a model read back would hash differently and never be reused.
* **Rationale & Recommendation**:
  - Specify `ConditionHash` as SHA-256 over the name plus the context converted to `structpb.Struct` and marshalled deterministically (or canonical JSON with sorted keys).
  - Specify that `Compile` sets `schema_version` to `"1.1"` when it is empty, before hashing.

### 15. Condition reasons, event reasons and a finalizer constant are missing - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`, `style`
* **Affected Scope:** Lines 1161-1172, 1298, 1307, 1374 (against design lines 316-317, 424, 673-675)
* **Discrepancy Description**:
  - Missing condition reasons:
    - a missing or not-Ready `FGAServer`/`ClusterFGAServer` referenced by a store;
    - `ServerReachable=False` on a transport or 5xx error (`errors.go` has a `Transport` kind with no matching reason);
    - the informational conditions (`StoreIdNotPinned`, `DeletePolicyIgnored`, `LedgerRebuilt`, `TupleOwnershipConflict`).
  - Item 10 defines no Event reason constants (`StoreCreated`, `StoreAdopted`, `ModelPublished`, `ModelReused`, `TuplesApplied`, `RemoteCleanupSkipped`).
  - The finalizer `openfga.kraftr.io/credentials-in-use` is also missing from item 10.
  - `cmd/main.go` does not wire an event recorder.
  - Item 26 builds its test list from item 10, so these cases go untested.
* **Rationale & Recommendation**:
  - Add the missing reasons (for example `ServerNotFound`, `ServerNotReady`, `ServerUnreachable`), an Event reason constant block and the second finalizer to item 10.
  - Name the recorder API that `cmd/main.go` creates.

### 16. No tests for the CEL and schema rules, and the coverage target is not enforced - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1318-1333, 1427-1436, 1629-1631
* **Discrepancy Description**:
  - No envtest cases cover:
    - immutability of `serverRef`, `name` and the model `spec`;
    - `storeId` set-once and its ULID pattern;
    - exactly one auth method, and exactly one of `dsl`/`json`;
    - the tuple patterns and the uniqueness rule;
    - `maxItems: 50`;
    - `FGAStoreClaim` owner transitions.
  - No Make target or CI step measures or enforces the 85% coverage target.
* **Rationale & Recommendation**:
  - Add `api/v1alpha1/validation_test.go`: an envtest table with one accept and one reject case per rule.
  - Add a coverage gate to `make test`.

### 17. Claim reads after `AlreadyExists` may hit a stale cache - Severity: Major
* **Reviewer Lens:** `codebase-details`
* **Affected Scope:** Lines 1441-1445
* **Discrepancy Description**: After `Create` returns `AlreadyExists`, a cached `Get` can return NotFound or a stale owner. The plan does not say which reader `Acquire` and `Release` use.
* **Rationale & Recommendation**: Read through `APIReader` after `AlreadyExists`, or state that a cache miss causes a requeue.

### 18. Tuple uniqueness through CEL may exceed the CRD cost budget - Severity: Major
* **Reviewer Lens:** `codebase-details`
* **Affected Scope:** Lines 1212-1216
* **Discrepancy Description**: A pairwise uniqueness rule over 50 items, with no `maxLength` on `user`, `relation` or `object`, may exceed the CEL cost estimate when the CRD is installed. This is a risk, not a confirmed failure.
* **Rationale & Recommendation**: Use `+listType=map` with `+listMapKey` on `user`, `relation` and `object` for native uniqueness at no CEL cost, and set `maxLength` on each field.

### 19. kstatus semantics conflict with "an outage keeps Ready" - Severity: Major
* **Reviewer Lens:** `codebase-details`
* **Affected Scope:** Lines 1450-1452 (against design lines 312-319 and goal G3)
* **Discrepancy Description**:
  - The design sets `Reconciling=True` when work will be retried after a transient error.
  - kstatus reports InProgress whenever `Reconciling=True`. Flux and Argo health checks would therefore block dependents during an outage, even though `Ready` stays True.
* **Rationale & Recommendation**:
  - State that on a transport error after convergence (`observedGeneration == generation`), `Reconciling` stays False and only `ServerReachable=False` is set.
  - Add that exact case to the item 38 tests.

### 20. The Helm chart omits Kubebuilder's metrics-auth RBAC, and a generator could be reused - Severity: Major
* **Reviewer Lens:** `codebase-details`, `implementation-readiness`
* **Affected Scope:** Lines 1099-1103, 1123-1130, 1513-1532
* **Discrepancy Description**:
  - The v4 scaffold serves metrics over HTTPS with authentication and authorization. It ships `metrics_auth_role`, a binding and `metrics_reader_role`. The template list in item 47 has none of them, so the RBAC comparison in `helm-check` would fail or chart metrics would break.
  - Item 7 does not say how roles are matched between the two renders once `namePrefix` changes the names.
  - Kubebuilder's Helm plugin (`helm/v1-alpha`, `helm/v2-alpha`) can generate a chart from `config/`. That would replace most of the hand-written chart and the sync script. The plugin version for the pinned release is **unverifiable**.
* **Rationale & Recommendation**: Choose one path:
  - adopt the Kubebuilder Helm plugin and drop most of items 7 and 47; or
  - add the metrics-auth templates, define the role-matching key, and state the metrics TLS and ServiceMonitor configuration.

### 21. CRD handling in the Helm chart - Severity: Major
* **Reviewer Lens:** `codebase-details`
* **Affected Scope:** Lines 1126-1130, 1528-1532
* **Discrepancy Description**:
  - `helm template` renders `crds/` only with `--include-crds`, so the sync script as described compares against nothing.
  - Helm never upgrades CRDs in `crds/`, so schema changes during alpha would not roll out on `helm upgrade`. The plan does not document this.
  - The sync check skips the default-installed `ValidatingAdmissionPolicy` and its binding.
* **Rationale & Recommendation**:
  - Specify `--include-crds`.
  - Document the CRD-upgrade procedure, or ship the CRDs as templates.
  - Include the policy and its binding in the sync check.

### 22. The test list is one run-on sentence - Severity: Major
* **Reviewer Lens:** `style`
* **Affected Scope:** Lines 1321-1333
* **Discrepancy Description**: More than eleven test scenarios are packed into one sentence separated by semicolons. The list is hard to scan, hard to tick off and hard to map to the Verification Plan (line 1631).
* **Rationale & Recommendation**: Turn it into a bulleted list with one scenario per bullet.

### 23. Release versioning is unspecified - Severity: Nit
* **Reviewer Lens:** `implementation-readiness`
* **Affected Scope:** Lines 1513-1520, 1571-1576
* **Discrepancy Description**: The plan does not state the tag format, how the chart `version` and `appVersion` are derived, or the image tag scheme.
* **Rationale & Recommendation**: State all three in the release item.

### 24. Smaller behavioural gaps - Severity: Nit
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1236-1246, 1280, 1385-1391, 1502-1509
* **Discrepancy Description**:
  - The value of the `server` metric label is undefined.
  - The resync mechanism is unspecified (`RequeueAfter` or `SyncPeriod`).
  - The admission policy CEL is described only in prose.
  - The plan does not say what happens when `ReadAuthorizationModel` returns 404 for `status.modelId` (design lines 516-517).
* **Rationale & Recommendation**: State each one explicitly, and write out the exact admission CEL expressions.

### 25. `FGAStoreClaim` scaffolding details - Severity: Nit
* **Reviewer Lens:** `codebase-details`
* **Affected Scope:** Lines 1153, 1221-1228
* **Discrepancy Description**:
  - `create api` scaffolds a `Status` struct and a status subresource marker. The plan does not say to remove them.
  - The "owner" printer column points at an object, not a scalar.
  - `None *struct{}` may be fragile with controller-gen and deepcopy (**unverifiable**).
* **Rationale & Recommendation**:
  - Say to remove the scaffolded status.
  - Use JSONPaths such as `.spec.owner.namespace` for the printer column.
  - Consider a named empty type instead of `*struct{}`.

### 26. Test environment versions are unpinned - Severity: Nit
* **Reviewer Lens:** `codebase-details`, `implementation-readiness`
* **Affected Scope:** Lines 1539-1549, 1568
* **Discrepancy Description**:
  - "OpenFGA v1.10.x", the OpenFGA Helm chart version and the kind node image are not pinned.
  - The plan does not mention removing Kubebuilder's default cert-manager and Prometheus installs from the e2e scaffold.
  - The "101-key write refused" check does not say which client sends the write, since the operator itself never sends 101 keys.
* **Rationale & Recommendation**:
  - Pin all three versions.
  - Say what to do with the default installs.
  - Name the client that sends the 101-key write.

### 27. Hand-written files given as globs - Severity: Nit
* **Reviewer Lens:** `codebase-details`
* **Affected Scope:** Lines 1488, 1551
* **Discrepancy Description**: `config/samples/*.yaml` and `test/e2e/testdata/*` are written by hand. The standard allows globs only for generated output.
* **Rationale & Recommendation**: List the exact file names.

### 28. Numbering and cross-reference inconsistencies - Severity: Nit
* **Reviewer Lens:** `style`, `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1221, 1271, 1280, 1287, 1302, 1385-1391, 1502
* **Discrepancy Description**:
  - Items "24a" and "45a" break the numbering sequence.
  - Item 21 says "in the Technical Plan", and items 22 and 23 drop it.
  - A reconciler metric (`last_success_timestamp`) is placed in `internal/openfga`.
  - Item 16 is marked "Create", while its sibling type files are "generated then edited".
* **Rationale & Recommendation**:
  - Renumber the items in order.
  - Use the same cross-reference wording in items 21-23, ideally with a section anchor.
  - Fix the metric's location and item 16's label.

### 29. Markdown and formatting defects - Severity: Nit
* **Reviewer Lens:** `style`
* **Affected Scope:** Lines 1168, 1216, 1516, 1522, 1545-1546, 1574, 1586, 1613
* **Discrepancy Description**:
  - Line 1516 nests code spans (`` `image.{repository (default `ghcr.io/...`), tag, pullPolicy}` ``), which renders incorrectly.
  - "A second" / "job" is split across lines 1545-1546.
  - Several lines exceed the wrap width used elsewhere.
* **Rationale & Recommendation**:
  - Split line 1516 into separate code spans, for example `image.repository` (default `ghcr.io/kraftr/fga-topology-operator`), `image.tag`, `image.pullPolicy`.
  - Rewrap the long lines and the split paragraph.

### 30. Wording clarity - Severity: Nit
* **Reviewer Lens:** `style`
* **Affected Scope:** Lines 1091, 1305-1306, 1344, 1354, 1367-1368, 1498-1499, 1583, 1611
* **Discrepancy Description**:
  - Line 1091 uses the same verb twice: "Kept so ... keep working".
  - The code comments "filter + client-side match" and "V2; err = no verdict" are cryptic.
  - Lines 1367-1368 do not say why the probe needs an invalid option value.
  - The policy rule "not lowercase or not in an allowed email domain" is a double negative.
  - "Effective `Delete`" is defined only at line 347, outside this range.
  - "Purpose (The Problem in short)" and "suggested alerts" do not say what the content will be.
* **Rationale & Recommendation**:
  - Write line 1091 as "Required by later `kubebuilder` commands."
  - Write the comments in full sentences.
  - Explain that the probe sends an invalid value to tell rejection apart from silent ignore (V2).
  - State the policy positively: "admits only lowercase `user:` IDs in an allowed domain".
  - Link "effective `Delete`" to its definition.
  - Name the source section for the Purpose text, and list the concrete alert conditions.

### 31. Tooling signature - Severity: Nit
* **Reviewer Lens:** `style`
* **Affected Scope:** Line 1637
* **Discrepancy Description**: "*Drafted with EGM*" carries no engineering information.
* **Rationale & Recommendation**: Remove it, or move it to the commit metadata.
