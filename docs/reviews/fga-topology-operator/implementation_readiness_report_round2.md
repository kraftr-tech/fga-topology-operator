# Goldfish Review Report

**Target:** `docs/designs/fga-topology-operator.md` (lines 1039-1662, "## Detailed Implementation Plan" to end of file)

Reviewers audited only this range. They read lines 1-1038 only to check that the plan matches the design.

## Reviewer Status

| Reviewer | Status | Overall verdict |
| --- | --- | --- |
| `implementation-readiness` | completed | not ready |
| `codebase-details` | completed | not ready |
| `style` | completed | ready with fixes |

**Severity breakdown after deduplication:** 1 Blocker, 20 Major, 14 Nit (35 findings).

**Consolidated verdict: not ready.** Two of the three reviewers found that the plan leaves design decisions to the implementer, so it fails the zero-decision rule. The biggest gap is the mapping from condition reasons to condition states. Both of those reviewers say every fix is a local text addition to the plan, not a redesign.

Note on the repository: it contains no Go code yet. The `codebase-details` reviewer judged claims about Kubebuilder, controller-runtime, controller-tools, go-sdk, openfga/language and kstatus from its own knowledge. Claims it could not confirm are listed in the last section and are not counted as findings.

## Prioritized Findings (Blockers -> Major -> Nits)

### 1. No table maps each condition reason to the full condition state - Severity: Blocker
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`, `style`
* **Affected Scope:** Lines 1150-1173 (item 10), 1255-1285 (items 18-21), 1464-1475 (item 35)
* **Discrepancy Description:** Item 10 lists about 17 reasons. For none of them does the plan give:
  - the values of `Ready`, `Reconciling`, `Stalled` and `ServerReachable`;
  - whether the reconciler returns an error (backoff) or `RequeueAfter`;
  - whether it emits a Warning Event.

  The design marks only `StoreIdConflict`, `ModelNotFound`, `WriteLimitExceeded` and `UnsupportedServerVersion` as Stalled. That leaves these reasons to guesswork: `Unauthenticated`, `ServerNotFound`, `StoreNotFound`, `StoreNameConflict`, `InvalidModel`, `ModelRejected`, `InvalidTuple`, `StoreNotReady`, `ModelNotReady` and `ConfigMapConflict`.

  `ConfigMapConflict` is a special case. The design says it is "retried" on an apply race (line 380) but needs human action when a foreign ConfigMap is found (line 383). Item 34 returns the same `ErrConflict` in both cases, so the reconciler cannot tell them apart.

  The plan also gives no reason for:
  - `ServerReachable=True`;
  - `Ready=False` while progressing;
  - the False forms of `Reconciling` and `Stalled`;
  - `StoreIdNotPinned`.

  `metav1.Condition.reason` has `minLength: 1`, so a status write with an empty reason is rejected by the API server. The plan also does not say whether False conditions (such as `StoreIdNotPinned` once the ID is pinned) are removed or kept. The design's "one Warning Event per error reason" (line 630) appears in no plan item. `Succeeded` and `Progressing` appear only in the plan, not in the design.
* **Rationale & Recommendation:** This is the product contract for G3 (kstatus, `kubectl wait`, Flux and Argo CD health), and every controller depends on it. Add one table to item 10 or item 35 with one row per reason. Columns:
  - the condition that carries the reason;
  - the four condition statuses and the reason used on each;
  - the return value (error, `RequeueAfter`, or none);
  - the Warning Event (yes or no).

  Split `ErrConflict` into a retryable race and a foreign-owner conflict, or return a flag. Give the item 23 envtest cases these exact expected values. Add `Succeeded` and `Progressing` to the design, or mark them as plan-level choices.

### 2. Server-outage behaviour contradicts the design - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `style`
* **Affected Scope:** Lines 1165-1167 (item 10), 1464-1475 (item 35); design lines 76-77 and 347-350
* **Discrepancy Description:** The plan and the design describe the outage case three ways:
  - **Design:** `ServerReachable=False` on "transport or authentication" failures, and `Ready` is kept for an object that has already converged.
  - **Item 10:** `ServerUnreachable` on "a transport error or a 5xx". 5xx is not in the design.
  - **Item 35:** `Ready=True` is kept only "on a transport error", which leaves out authentication failures.

  Item 35's "the last pass had converged" also does not say what the code checks.
* **Rationale & Recommendation:** Write one rule and use it in both items. For example: "On a transport error, a 5xx, or a 401/403, while `Ready.Status==True` and `Ready.ObservedGeneration==metadata.generation`, only `ServerReachable` changes." Then either add 5xx to the design or remove it from the plan.

### 3. The e2e test imports go-sdk, which the plan's own depguard rule forbids - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1123-1125 (item 5), 1553-1560 (item 43)
* **Discrepancy Description:** depguard forbids `github.com/openfga/go-sdk` outside `internal/openfga`, and it checks test files by default. Item 43 sends the 101-key `Write` with "the test's own go-sdk client", so `make lint` fails.

  The plan also omits:
  - the golangci-lint v2 config syntax for the rule;
  - whether depguard must be enabled in the scaffold's linter list;
  - how the test process reaches the in-cluster OpenFGA server (port-forward, NodePort, or an in-cluster Job).
* **Rationale & Recommendation:** Give the exact depguard YAML with an exception for `test/e2e/**`, or have the test send a raw HTTP `Write`. Name the method the test uses to reach the server.

### 4. Credential types, the factory contract and the shared error type are undefined - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`, `style`
* **Affected Scope:** Lines 1243-1253 (item 17), 1343-1347 (item 25), 1379-1397 (items 27-28), 1399-1409 (item 29)
* **Discrepancy Description:**
  - `ClientFactory.For(..., creds Credentials)` uses a type `Credentials` that is defined nowhere. Its package and fields (CA bytes, preshared key, client secret) are not given.
  - The metric label `server=<namespace>/<name>` (design line 638) cannot be built inside `For`, which receives only the UID.
  - `ResolveServer` has no receiver or dependency list. It needs a client, the `APIReader` and the factory.
  - No exported error type exists that both the real client and the fake return.
  - Item 25's "one `http.Client` per server object" conflicts with item 27's cache key of (UID, generation, secretVersions).
* **Rationale & Recommendation:**
  - Define `type Credentials struct{...}` in `internal/openfga`.
  - Add the `types.NamespacedName` to `For`.
  - Make `ResolveServer` a method on a named struct with listed fields, and say whether the `FGAServer` reconciler uses it.
  - Define an exported `*openfga.Error{Kind, Code, Message, HTTPStatus}`.
  - Make the two items agree on the cache unit.

### 5. No reason for a missing Secret, a missing key or a bad CA - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1150-1173, 1251-1260, 1343-1351
* **Discrepancy Description:** `FGAServer` reads one to three Secrets on every reconcile. The plan does not say what happens when:
  - a Secret is NotFound;
  - a key is missing;
  - the CA PEM does not parse.

  No reason covers these cases.
* **Rationale & Recommendation:** Add a reason, for example `SecretNotFound` or `InvalidCredentials`, with its row in the Finding 1 table, and add one envtest case for it.

### 6. The raw model calls get their OAuth token in an unspecified way - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1346-1364 (item 25)
* **Discrepancy Description:** Client-credentials tokens are obtained two ways:
  - by go-sdk's built-in flow;
  - by a separate `clientcredentials.Config` for the raw `protojson` model calls.

  The plan does not say how `TokenURL` is built from `tokenIssuer`. go-sdk adds a scheme and a default `/oauth/token` path; the reviewer could not confirm this for v0.8.4. The plan also does not say how `audience` is sent, or whether one `TokenSource` is cached per client. If the two paths differ, tuple writes succeed while model calls fail with 401.
* **Rationale & Recommendation:** Specify one token-URL function used by both paths, `EndpointParams{"audience": ...}`, and one `oauth2.ReuseTokenSource` stored in the cached client. Add a test in item 30 where both paths hit the same token endpoint.

### 7. Unknown fields in server responses break model reads - Severity: Major
* **Reviewer Lens:** `codebase-details`
* **Affected Scope:** Lines 1354-1361 (item 25)
* **Discrepancy Description:** By default, `protojson.Unmarshal` fails on unknown fields. A newer server that returns a field the pinned `openfga/api` does not know would break every model read. The plan does not give unmarshal options.
* **Rationale & Recommendation:** State `protojson.UnmarshalOptions{DiscardUnknown: true}` for responses. Note that the model hash then ignores fields the client does not know. Add a unit test whose response has an extra field.

### 8. Error classification leaves the matching rules and fixtures undecided - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`, `style`
* **Affected Scope:** Lines 1366-1377 (item 26)
* **Discrepancy Description:** On a server older than v1.10, "tuple already exists" and "does not exist" come back as ordinary 400 validation errors. The plan does not give the `code` values or message patterns that separate `ConflictOptionsIgnored` from `Validation`.

  The fixtures are "recorded once", but the plan names no server version, capture method or file names, and the e2e suite runs only v1.10.0. This matters because alternative O1 was rejected partly for relying on exact error texts.

  The plan also does not classify:
  - 429, 409, other 4xx and unknown codes;
  - 5xx, which item 10 only implies is `Transport`.

  Nor does it say how one `Classify` handles both go-sdk's typed errors and raw HTTP responses. `internal/openfga/errors_test.go` is not in the file list.
* **Rationale & Recommendation:**
  - List the exact `code` values and any message matches for each kind.
  - Add an `Unknown` kind with its reason, and classify 429 explicitly (for example `Transport` with backoff).
  - Name the source server version (for example v1.9.5, which V2 already cites), the capture method and the fixture files.
  - Add `errors_test.go` to the file list.

### 9. The fake server cannot produce the scenarios the tests require - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`, `style`
* **Affected Scope:** Lines 1293-1310 (item 23), 1399-1409 (item 29)
* **Discrepancy Description:**
  - **Missing switches:** the fake has none for `ModelRejected` (a model that compiles but the server rejects) or `ModelNotFound` (a model deleted on the server).
  - **Undefined `FailAfter(n)`:** the plan does not say which call fails, with which error, or whether that call's side effect persists.
  - **Crash test cannot work as written:** the "crash between `CreateStore` and the status write" test needs the Kubernetes status write to fail. The fake server plays no part in that write, so `FailAfter` cannot simulate this crash.
  - **Setter signatures:** the prose says each setter takes the endpoint, but the signatures shown (for example `SetDown(bool)`) do not.
* **Rationale & Recommendation:**
  - Add setters such as `RejectModels(endpoint, bool)` and `DeleteModel(endpoint, store, id)`.
  - Define a mode where `CreateStore` persists the store and then returns a `Transport` error, or pre-seed the fake with a store of the same name. The test can also clear `status.storeId` through the status subresource.
  - Write the signatures out in full, for example `SetDown(endpoint string, down bool)`.
  - Require the fake to return the shared error type from Finding 4.

### 10. Empty tuple writes are not handled - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1204-1215 (item 14), 1280-1285 (item 21), 1439-1447 (item 33)
* **Discrepancy Description:** No `minItems` is set. With `spec.tuples: []` and nothing applied, `BuildWrite` returns two empty lists. OpenFGA rejects a `Write` with neither writes nor deletes.
* **Rationale & Recommendation:** Decide: skip the `Write` call and still set `Ready=True`, or set `minItems: 1`. Add the case to the `plan_test` table and to the item 36 envtest.

### 11. The `user` regex, list-map markers and CEL rule text are not given - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1175-1215 (items 11-14), 1477-1484 (item 36); design lines 545-547
* **Discrepancy Description:**
  - **`user` regex:** the Technical Plan gives regexes for `object` and `relation`, but describes `user` only in words (`type:id`, `type:*` or `type:id#relation`).
  - **Required keys:** `+listType=map` needs every key field to be required, yet `User`, `Relation` and `Object` are not marked `+required`.
  - **Rule form:** the plan does not say whether to use CEL `matches()` or `+kubebuilder:validation:Pattern`.
  - **Missing rule text:** none is given for the "exactly one" unions, the URL-scheme rule, or the `storeId` set-once rule. The set-once rule must also cover removal of `storeId`.
* **Rationale & Recommendation:** Write:
  - the exact `user` regex;
  - the marker form for each rule;
  - `+required` on all three key fields;
  - the full rule text, for example `!has(oldSelf.storeId) || (has(self.storeId) && self.storeId == oldSelf.storeId)` placed on the spec struct.

### 12. A changed store ID leaves stale model and tuple status - Severity: Major
* **Reviewer Lens:** `implementation-readiness`
* **Affected Scope:** Lines 1273-1285 (items 20-21); design steps 4 and 5 of `FGAModel` and `FGATupleSet`
* **Discrepancy Description:** `FGAStore.status.storeId` can change, for example when a store is created as X and the author later pins `spec.storeId` to an existing Y. `FGAModel.status.modelId` and `FGATupleSet.status.applied` still refer to X. The model reconciler would get `ModelNotFound` on Y, and the tuple set would send deletes against Y. Neither behaviour is stated.
* **Rationale & Recommendation:** Specify what happens when the resolved store ID differs from the one recorded in status. Either clear `modelId` and `applied` and recompute, or set Stalled with a named reason. Add a test.

### 13. Helm chart regeneration and values wiring are undefined - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`, `style`
* **Affected Scope:** Lines 1050, 1517 (item 40), 1533-1545 (item 42), 1584-1600 (items 46-48)
* **Discrepancy Description:**
  - **Regeneration discards edits:** `helm/v2-alpha` regenerates `templates/` from `dist/install.yaml`. A hand-added `resyncInterval` in `values.yaml` would never reach the hard-coded `--resync-interval=5m` argument.
  - **Key names unverified:** `image.repository` and `image.tag` may not match the keys the plugin's templates read (possibly `manager.image.*`).
  - **No regeneration step:** "Re-generated after each `make build-installer`" names no command or target. No CI step checks that the chart is in sync.
  - **Release job:** it runs `build-installer` but never regenerates the chart, passes `IMG=`, or sets `image.tag`.
  - **Ordering:** the plugin command runs at scaffold time, before `dist/install.yaml` exists.
  - **Stray caveat:** the "plugin is alpha" note (lines 1543-1545) is an operational caveat inside a pinned plan.
* **Rationale & Recommendation:**
  - Add a `make helm-chart` target that runs `build-installer` and then the plugin, and a CI clean-tree check for it.
  - State the exact values keys the generated templates read, and how `--resync-interval` is templated (or drop `resyncInterval`).
  - Fix the release steps.
  - Move the plugin command to phase 6.
  - Move the alpha caveat into a Kubebuilder upgrade procedure, or drop it.

### 14. The coverage gate has no mechanism and breaks phase 1 - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`, `style`
* **Affected Scope:** Lines 1075-1079, 1112-1113 (item 3), 1658-1660
* **Discrepancy Description:** "Fails when coverage of the listed packages is below 85%" names no tool or script. The scaffold writes one combined `cover.out`, so per-package coverage needs a decision. The gate is added in phase 1, but `internal/model`, `internal/tuples` and `internal/publish` are only written in phase 3. So "each phase ends with the listed `make` targets passing" cannot hold in phase 1.
* **Rationale & Recommendation:** Give the exact command or script, for example `hack/check-coverage.sh` parsing `go tool cover -func`, and add it to the file list. Pin any new tool. Either turn the gate on in phase 3 or say it skips packages that do not exist yet.

### 15. The phases do not match what the scaffold commands generate - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1044-1051, 1073-1086, 1293 (item 23)
* **Discrepancy Description:** The scaffold commands run in phase 1, but:
  - `create api --controller` creates `cmd/main.go`, the four controllers and their tests, which belong to phase 4 (items 16, 18-23);
  - `make manifests` produces item 37 (CRDs) and item 38 (`role.yaml`) in phase 1, though both are assigned to phase 5;
  - the helm plugin creates `dist/chart` in phase 1, though it is item 42 in phase 6.

  The phase 1 checkpoint also cannot pass. Phase 1 adds required fields and CEL rules (items 11-14), but the scaffolded `*_controller_test.go` files create objects with empty specs, which envtest will reject. Item 23, which rewrites those tests, is in phase 4.
* **Rationale & Recommendation:** List, per phase, every scaffolded file the phase creates and leaves untouched. In phase 1, either replace the scaffold test bodies with minimal valid objects or delete them and recreate them in phase 4. Move item 37 into phase 1 and the helm plugin command into phase 6.

### 16. Test suites, test files and fixtures are missing from the file list; some tests need garbage collection - Severity: Major
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1376, 1379-1388, 1422-1437, 1449-1462 (item 34), 1477-1484 (item 36)
* **Discrepancy Description:**
  - **Missing suites:** `internal/publish` and `api/v1alpha1` use envtest but have no `suite_test.go` in the file list.
  - **Missing files:** these are mentioned but not listed: `internal/openfga/testdata/*`, the golden-hash files under `internal/model/testdata/`, the errors test, and tests for the factory (cache key and eviction, which drive Secret rotation) and for the metrics wrapper.
  - **No garbage collector:** envtest runs none, so item 34's "unchanged after the CR is deleted" and "`ErrConflict` ... until it is garbage-collected" cannot be observed.
* **Rationale & Recommendation:** Add these to the file list:
  - `api/v1alpha1/suite_test.go` and `internal/publish/suite_test.go`;
  - `internal/openfga/factory_test.go`, with key-change and eviction cases;
  - the named testdata files.

  Rewrite the garbage-collection cases as checks of ownerReference and labels, or delete the ConfigMap explicitly, or move them to e2e.

### 17. Tenant role verbs and final role names are not given - Severity: Major
* **Reviewer Lens:** `implementation-readiness`
* **Affected Scope:** Lines 1503-1512 (item 39)
* **Discrepancy Description:** The verbs for `openfga-edit` and `openfga-view` are not listed, which leaves a security decision to the implementer. The kustomize `namePrefix` in `config/default` will also rename these ClusterRoles, so the stated names will not hold.
* **Rationale & Recommendation:** List the verbs, for example:
  - edit: `get, list, watch, create, update, patch, delete, deletecollection`;
  - view: `get, list, watch`.

  State the final ClusterRole names after the prefix is applied.

### 18. The event recorder API and the RBAC events group may not match - Severity: Major
* **Reviewer Lens:** `implementation-readiness` (Major), `codebase-details` (Nit)
* **Affected Scope:** Lines 1231-1232 (item 16), 1493-1501 (item 38); design line 616
* **Discrepancy Description:** Recent controller-runtime releases deprecate `mgr.GetEventRecorderFor` in favour of a recorder that writes `events.k8s.io` Events. If the controller-runtime version pinned by the Kubebuilder v4.16.0 scaffold is one of them:
  - the deprecated call trips staticcheck SA1019 in `make lint`;
  - the new recorder needs a different RBAC group from the core `events` row in the plan.

  Neither reviewer could confirm the exact version. Kept as Major because the effect would be a failed lint or missing permissions.
* **Rationale & Recommendation:** Pin the recorder API that matches the scaffolded controller-runtime version, and make the RBAC row match it. If the deprecated API is kept, add a lint exemption.

### 19. Metric series for deleted objects are never removed - Severity: Major
* **Reviewer Lens:** `codebase-details`
* **Affected Scope:** Lines 1390-1397 (item 28); design line 642
* **Discrepancy Description:** The plan uses no finalizers and never deletes the `last_success_timestamp_seconds{kind,namespace,name}` series when a CR is deleted. The documented alert ("last success older than 3 x resync") would then fire for every deleted object.
* **Rationale & Recommendation:** On `NotFound`, each reconciler should call a `metrics.Forget(kind, ns, name)` helper that uses `DeleteLabelValues`. Add a test for it.

### 20. The e2e check cannot confirm the model round-trip on SQL - Severity: Major
* **Reviewer Lens:** `codebase-details`, `style`
* **Affected Scope:** Lines 1553-1572 (items 43-44); design lines 168-180 (V5)
* **Discrepancy Description:** V5 says its behaviour is "confirmed by the e2e check in item 43". But the e2e run uses the memory datastore, which V5 itself says keeps the message as-is. The risky path, the SQL marshal and `proto.Unmarshal` round-trip, is never exercised. The design text also claims evidence that does not exist yet.
* **Rationale & Recommendation:** Run the e2e against OpenFGA with a Postgres datastore, or add that variant. Pin the OpenFGA Helm chart version and repository URL. Change V5 to "to be confirmed by the e2e check in item 43".

### 21. Generated and action labels on file headings are inconsistent - Severity: Major
* **Reviewer Lens:** `style`, `codebase-details`
* **Affected Scope:** Lines 1053-1054 and the item headings at 1090, 1102, 1115, 1224, 1488, 1503, 1514, 1522, 1533, 1604, 1646
* **Discrepancy Description:**
  - **Definition is too narrow:** line 1053 says generated files "come from Kubebuilder or `controller-gen` and are then edited". But many are never edited ("No change", "Kept as generated"), and some come from `crd-ref-docs` or `go mod`.
  - **Mixed wording:** headings switch between "edited" and "modified".
  - **Combined labels:** labels such as "Create / Modify, generated" do not say which file gets which action. The hand-edited `Chart.yaml` and `values.yaml` are not listed separately.
  - **Kustomization:** item 39 does not say the deleted role files are also removed from `config/rbac/kustomization.yaml`.
* **Rationale & Recommendation:**
  - Define a fixed label set, for example "Generated", "Generated, edited" and "Hand-written", and use one verb throughout.
  - Give each file in a multi-file heading its own label.
  - Widen line 1053 to name every generator used.

### 22. Dependency and tool versions are not pinned - Severity: Nit
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`, `style`
* **Affected Scope:** Lines 1056-1071, 1554, 1590-1591
* **Discrepancy Description:** No versions are given for:
  - the Go toolchain, `golang.org/x/oauth2`, `oklog/ulid/v2` and `sigs.k8s.io/cli-utils`. `cli-utils` may pull Kubernetes modules that conflict with controller-runtime's;
  - `crd-ref-docs`, `helm` and `kind`;
  - the OpenFGA Helm chart.

  "Pinned in a Makefile variable" says where a pin lives, not what it is. "`openfga/api` at the version required by go-sdk" can also be wrong: Go's minimum-version selection picks the higher of go-sdk's and `language`'s requirements.
* **Rationale & Recommendation:** State every version.

### 23. The admission policy example has no parameter contract - Severity: Nit
* **Reviewer Lens:** `implementation-readiness`, `codebase-details`
* **Affected Scope:** Lines 1522-1529 (item 41)
* **Discrepancy Description:** The plan does not give:
  - the parameter ConfigMap's key and format;
  - the CEL expression;
  - the binding's `paramRef` and `validationActions`.

  The CUJ 1 `FGAServer` sample refers to a preshared-key Secret that no sample provides.
* **Rationale & Recommendation:** Give the ConfigMap shape, the expression and the binding fields, and add the sample Secret.

### 24. File globs used where names are knowable - Severity: Nit
* **Reviewer Lens:** `codebase-details`
* **Affected Scope:** Lines 1488, 1503, 1514, 1533
* **Discrepancy Description:** `config/crd/bases/*.yaml`, `config/default/*`, `config/network-policy/*`, `config/prometheus/*` and `dist/chart/**` all have knowable file names, for example `openfga.kraftr.io_fgaservers.yaml`. The standard allows globs only when names cannot be known.
* **Rationale & Recommendation:** List the exact files, including the `config/default` files that item 40 changes.

### 25. The `storeKey` index behaviour for objects with no store ID - Severity: Nit
* **Reviewer Lens:** `codebase-details`
* **Affected Scope:** Lines 1246-1247 (item 17)
* **Discrepancy Description:** "Empty when neither is set" could be read as returning `[""]`. That would index every unresolved store under the same key.
* **Rationale & Recommendation:** Say "returns an empty slice".

### 26. Library functions and mechanisms are not named - Severity: Nit
* **Reviewer Lens:** `codebase-details`, `style`
* **Affected Scope:** Lines 1425-1429 (item 32), 1445-1447 (item 33), 1451-1457 (item 34)
* **Discrepancy Description:**
  - The `openfga/language` function is not named. It is presumably `transformer.TransformDSLToProto`.
  - The server-side apply mechanism is not chosen: apply configurations with `client.Apply`, or an unstructured patch.
  - The type of `owner` is not stated.
  - "Property tests" name no library.
* **Rationale & Recommendation:** Name each one, for example `testing/quick` or `pgregory.net/rapid` for the property tests. Otherwise describe those tests as exhaustive tables.

### 27. Release workflow details are left open - Severity: Nit
* **Reviewer Lens:** `codebase-details`, `implementation-readiness`
* **Affected Scope:** Lines 1590-1600 (item 48)
* **Discrepancy Description:**
  - Image platforms are not chosen (`docker-build` or `docker-buildx`).
  - The `packages: write` permission is missing.
  - The tool that sets the chart version (for example `helm package --version --app-version`) is not named.
  - The kind node image is "pinned" but no digest is given.
* **Rationale & Recommendation:** Decide each one in the plan.

### 28. Small CEL, type and helper details are unspecified - Severity: Nit
* **Reviewer Lens:** `implementation-readiness`, `style`
* **Affected Scope:** Items 11, 24, 28, 33, 35
* **Discrepancy Description:**
  - The required and optional markers for the `clientCredentials` fields are not given (item 11).
  - The `TupleKey` type used by `internal/tuples` is not named (item 33).
  - No file is named for converting between `v1alpha1.TupleKey` and `openfga.TupleKey` (item 24).
  - The 1024-byte message truncation should respect UTF-8 boundaries (item 35).
  - The `code` label value for transport errors and the `server` label format `<namespace>/<name>` are missing from item 28.
* **Rationale & Recommendation:** Settle each one inline.

### 29. Phase groupings do not match the section headings, and CI skips the API docs - Severity: Nit
* **Reviewer Lens:** `style`, `implementation-readiness`
* **Affected Scope:** Lines 1078, 1081-1086, 1584-1585
* **Discrepancy Description:**
  - Item 35 (`internal/status`) sits under "Domain logic" but belongs to phase 1.
  - Phase 4, "Controllers", starts with `cmd/main.go`.
  - Phase 7 ends with `make test-e2e`, which does not check the documentation items 49-54.
  - CI does not check that `docs/api-reference.md` is in sync.
* **Rationale & Recommendation:** Align the headings with the phases. Add `make api-docs` with a clean-tree check to phase 7 and to `test.yml`.

### 30. "Line coverage" is the wrong measure, and reason coverage is not enforced - Severity: Nit
* **Reviewer Lens:** `style`
* **Affected Scope:** Lines 1658-1660
* **Discrepancy Description:** Go reports statement coverage, not line coverage. "Every condition reason covered by at least one envtest case" is stated as a requirement, but nothing enforces it.
* **Rationale & Recommendation:** Write "85% statement coverage (`go test -coverprofile`)". Either say how reason coverage is checked, or call it a review checklist item.

### 31. The item 23 test list repeats reason tests - Severity: Nit
* **Reviewer Lens:** `style`
* **Affected Scope:** Lines 1296-1307
* **Discrepancy Description:** "One test per condition reason in item 10, plus:" is followed by cases that are already reason tests (`StoreNameConflict`, `StoreIdConflict`, `UnsupportedServerVersion`).
* **Rationale & Recommendation:** Keep only the cases that add a scenario beyond the reason itself, or change the lead-in to "including:".

### 32. Imprecise wording - Severity: Nit
* **Reviewer Lens:** `style`
* **Affected Scope:** Lines 1180, 1269, 1527, item 34
* **Discrepancy Description:**
  - "A newer store leaves `StoreIdConflict`" should say "clears".
  - "One concrete struct" does not say what is concrete.
  - "Every `user` of type `user`" is ambiguous.
  - Item 34 uses arrows where every other item uses words.
* **Rationale & Recommendation:**
  - Line 1269: use "clears".
  - Line 1180: write "`ServerAuth` is a plain struct, not a generic type".
  - Line 1527: write "every `user` field whose type prefix is `user:`".
  - Item 34: replace the arrows with words.

### 33. Names do not match their contents - Severity: Nit
* **Reviewer Lens:** `style`
* **Affected Scope:** Lines 1243, 1383
* **Discrepancy Description:** `indexes.go` also holds `ResolveServer`. `secretVersions` is a hash, not a list of versions.
* **Rationale & Recommendation:** Move `ResolveServer` to `resolve.go`, or broaden the heading. Rename `secretVersions` to `secretsHash`.

### 34. Bare file names break the path rule - Severity: Nit
* **Reviewer Lens:** `style`
* **Affected Scope:** Line 1054; headings of items 23, 41 and 44
* **Discrepancy Description:** Line 1054 says paths are relative to the repository root, but these headings list bare file names after the first full path.
* **Rationale & Recommendation:** Give full paths, or say the names share the first path's directory.

### 35. E2E fixtures are missing for CUJ 3 and CUJ 5 - Severity: Nit
* **Reviewer Lens:** `style`
* **Affected Scope:** Lines 1567-1572 (item 44)
* **Discrepancy Description:** Item 43 runs CUJ 1 to 5, but item 44 lists fixtures only for CUJ 1, 2 and 4.
* **Rationale & Recommendation:** List the CUJ 5 namespace fixture (`preview-42`), and say that CUJ 3 reuses the CUJ 1 fixtures.

## Unverifiable claims (not counted as findings)

The `codebase-details` reviewer could not confirm these from its own knowledge. The plan's file list and phasing rest on them, so check each against its release before implementation:

- **Kubebuilder v4.16.0:**
  - the release date (2026-09-10) and commit `4d01fcd`;
  - that the scaffold generates `AGENTS.md` and `.custom-gcl.yml`;
  - the `helm-*` Makefile targets;
  - the `helm/v2-alpha` behaviour: which files it keeps without `--force`, `templates/crd/`, and its values keys.
- **controller-tools v0.23.0.**
- **openfga/go-sdk v0.8.4:**
  - that the release exists;
  - the V6 fix in v0.8.2;
  - `ClientWriteOptions.Conflict` since v0.7.3;
  - `ClientListStoresOptions.Name`;
  - the default token path it builds.
- **`openfga/language/pkg/go` v0.3.2.**
- **OpenFGA server:**
  - `on_duplicate` and `on_missing` introduced in v1.10.0;
  - the `ListStores` name filter since v1.8.3.

The reviewer did confirm these from its own knowledge:
- `kstatus/status.Compute`;
- `client.ForceOwnership`;
- `client.CacheOptions.DisableFor`;
- controller-gen not supporting generic types;
- controller-gen picking up RBAC markers in `cmd/main.go` with `paths="./..."`.
