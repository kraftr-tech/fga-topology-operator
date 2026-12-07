# Goldfish Review Report

**Target:** `docs/designs/fga-topology-operator.md` (full file, lines 1-1637)

## Reviewer Status

| Reviewer | Status |
| --- | --- |
| `egm-zoom-out` | completed |
| `egm-inventive-catalyst` | completed |

## Severity Breakdown

| Reviewer | Blocker | Major | Nit |
| --- | --- | --- | --- |
| `egm-zoom-out` | 0 | 6 | 3 |
| `egm-inventive-catalyst` | 0 | 3 | 2 |
| **Total** | **0** | **9** | **5** |

Notes:

- The repository holds only this design document. There is no code, README or context file, so the zoom-out reviewer could only look for reuse in outside tools.
- The inventive-catalyst persona does not use the Blocker rating in review mode. Every finding in its section is advisory.
- Two pairs of findings look at the same part of the design from different angles. They are kept separate because they recommend different things:
  - Delete-policy and teardown machinery: zoom-out Finding Z1 and inventive-catalyst Finding I2.
  - The version probe: zoom-out Finding Z3 and inventive-catalyst Finding I5.

  Under both lenses, the cluster-wide `patch` permission on Secrets is the most costly part of the delete path.

---

## Part 1: Zoom-Out Findings (Simplicity and Scope)

**Overall verdict:** The core design is sound: FGAStore, an immutable FGAModel, one atomic write per FGATupleSet, and kstatus conditions. Around that core, a lot of machinery serves needs that The Problem section never states. These needs are multi-tenant isolation, deletion during namespace teardown, and detection of old servers. Together they roughly double the size of v1.

### Z1. The delete-policy machinery does not follow from the stated problem - Severity: Major
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:**
  * CUJ 5 and CUJ 6 (lines 240-262).
  * "Remote-cleanup finalizer", "Credential Secret protection" and "Dependency chain on deletion" (lines 338-361).
  * "`Delete` refused at admission" (lines 446-459) and `FGAStore` step 6, `DeletePolicyIgnored` (lines 441-444).
  * The known limit in CUJ 3 (lines 224-228).
  * Implementation items 24, 24a and 45a.
* **Discrepancy Description**: The four failures listed in The Problem (lines 41-51) are all about creating and correcting state. None is about removing it. Yet `deletionPolicy: Delete` brings in all of these:
  * a remote-cleanup finalizer and a skip annotation;
  * finalizers that the operator puts on user Secrets, which needs `patch` on every Secret in the cluster;
  * a dependency calculation across indexes;
  * an admission policy installed by default, plus a fallback in the controller for when the policy is missing;
  * the `createdByOperator` field;
  * a dead end in CUJ 3: a rebuild from Git fails until someone edits Git, which conflicts with G2.

  The only driver is the ephemeral or preview environment hinted at in CUJ 6 and O2c. That need does not appear in The Problem or in the Goals.
* **Rationale & Recommendation**: Pick one of two options.
  * If preview environments are a real need now, add them and their expected scale to The Problem. That would justify the cost.
  * Otherwise, ship v1 with Retain only, and clean up leftover stores with a documented script or a later feature. This removes the Secret finalizers, the admission policy, `createdByOperator`, `DeletePolicyIgnored`, `RemoteCleanupBlocked`, the CUJ 3 limit, and the operator's broadest permission.

  If the feature stays, see Finding I2 for a way to make it cheaper.

### Z2. Multi-tenant isolation (`ClusterFGAServer`, `FGAStoreClaim`, reservations) is speculative for an internal tool - Severity: Major
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:**
  * G5 (lines 80-85) and CUJ 4 (lines 230-238).
  * The claim section (lines 460-476), `FGAStoreClaim` (lines 620-640) and the Security model (lines 642-669).
  * Alternatives C1-C4.
  * Implementation items 12, 16 and 37.
* **Discrepancy Description**: The Overview describes an internal platform tool that manages "a few dozen bootstrap tuples". Even so, these features exist only for tenants that share one cluster-scoped server:
  * two of the six kinds;
  * a lock protocol (create, bind, release, reserve);
  * an adoption rule.

  The document never says such tenants exist today. By its own account (lines 649-659), the isolation is also partial: a namespaced `FGAServer` can reach any endpoint, and two server objects can point at the same server.
* **Rationale & Recommendation**:
  * Ship v1 with the namespaced `FGAServer` only.
  * One case still needs a guard: two `FGAStore` objects in one namespace that use the same store ID. An index-based check within the namespace is enough for that.
  * Move `ClusterFGAServer` and the claims to Future Improvements, until a tenant on a shared server exists. They can be added later without breaking changes, because they are new kinds and `serverRef.kind` is already an enum.

### Z3. The version probe works around a failure that already reports itself - Severity: Major
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:**
  * V2 (lines 139-151).
  * `FGATupleSet` step 2 (lines 568-585).
  * Alternative O1 (lines 961-969).
  * Implementation items 27 (`ProbeConflictOptions`), 28 (raw-body path), 30 (probe cache), and 49 and 52 (v1.9.5 CI job).
* **Discrepancy Description**: On a server older than v1.10, the first reconcile succeeds. On the next one, the server rejects the duplicate write with an explicit "already exists" error. Nothing is corrupted and nothing fails silently. Catching the problem one pass earlier costs:
  * a hand-built request that bypasses the SDK;
  * a reserved tuple type name;
  * a cached result for each server;
  * a second full e2e test run against the older server version.

  The probe also depends on undocumented behaviour: that v1.10 checks the option value before it touches storage. A later release could change that order.
* **Rationale & Recommendation**: Choose Alternative O1.
  * Map the "tuple already exists" and "tuple does not exist" errors to the reason `UnsupportedServerVersion`, with a hint to upgrade to v1.10.
  * Document the minimum server version.
  * Drop the probe and the v1.9.5 CI job.

  Finding I5 covers the case where the probe is kept.

### Z4. Electing an owner between overlapping tuple sets is more than the problem needs - Severity: Major
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** `FGATupleSet` step 3 (lines 586-590); the watch across sets in item 23; `ResolveOverlap` in item 36; the `TupleOwnershipConflict` condition.
* **Discrepancy Description**: Writes already use `on_duplicate: ignore`, so two sets that declare the same tuple cause no harm on write. Overlap matters only when a tuple is deleted. Even so, the design adds:
  * an election where the oldest set wins;
  * a conflict condition;
  * a watch across sets;
  * a takeover path.
* **Rationale & Recommendation**: Before deleting an owned tuple, skip it if any other set on the same store still declares it. The existing `status.storeId` index makes this check cheap. The election, the conflict condition and the takeover path can then be removed.

### Z5. Existing community operators were not evaluated, although the project is meant to go open source - Severity: Major
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** Alternative A5 (lines 743-753); Future Improvements (line 1056); README item 54.
* **Discrepancy Description**: Three existing operators are named and then "excluded from consideration by author" after "a quick search". Reusing or extending existing work is the first check in the zoom-out standard. It matters more here because the project intends to go open source.
* **Rationale & Recommendation**:
  * Before implementation starts, spend at most half a day checking each operator against G1-G6, and record the result in A5.
  * If one of them already covers stores, models and ConfigMap publishing, consider contributing a tuple resource to it instead of building a new operator.

### Z6. A hand-written Helm chart needs a custom script to stay in sync - Severity: Major
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** Makefile targets `helm-crds` and `helm-check` (item 3); `hack/check-helm-sync.sh` (item 7); items 46-48.
* **Discrepancy Description**: The design keeps two install sources, the kustomize `config/` directory and a hand-written chart. It then adds a `yq` and diff script to stop them from drifting apart, a home-made fix for a problem existing tools already handle. The reviewer believes Kubebuilder v4 has a Helm plugin (`helm/v1-alpha`) that generates the chart from `config/`, including CRDs and RBAC. This could not be confirmed from the workspace.
* **Rationale & Recommendation**:
  * Generate the chart with the Kubebuilder Helm plugin, or with a similar tool such as helmify.
  * Drop `check-helm-sync.sh` and `helm-crds`.
  * If the plugin falls short, say why in the document.

### Z7. "Open Questions: None" while several decisions are still open - Severity: Nit
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** The Open Questions section (lines 121-127), compared with:
  * lines 302-304: the Flux runtime library is used "if its dependency weight is acceptable, otherwise written locally";
  * lines 1157-1160: "two concrete structs if `controller-gen` does not accept generics";
  * Alternative O4, marked "(not verified)";
  * Alternative M4, marked "unchecked".
* **Discrepancy Description**: The section says there are no open questions, but the document still leaves these decisions open.
* **Rationale & Recommendation**: Make each decision now, or list it as an open question.
  * For conditions, apimachinery's `meta.SetStatusCondition` plus a small helper is probably enough. Making it the default avoids the question about the Flux dependency.
  * For the secret selectors, declare two concrete structs.

### Z8. Too much code-level detail - Severity: Nit
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:**
  * Technical Plan: the claim name format (lines 461-463), regex patterns (lines 555-558) and the probe tuple literal (line 572).
  * Implementation Plan: the Go interface (lines 1342-1356), the helper signatures in items 24, 24a, 30, 34 and 36-39, the Helm values in item 46, and the 85% coverage figure.
* **Discrepancy Description**: The document is about 1,640 lines long. Function signatures and helper names will change during implementation. They also hide the architectural decisions, which makes the over-scoping in Z1-Z4 harder to see.
* **Rationale & Recommendation**:
  * In the Implementation Plan, keep each file's purpose and responsibilities, and drop signatures and helper names.
  * Move CEL patterns and naming formats to the generated API reference.

### Z9. The store-level ConfigMap duplicates the model ConfigMap - Severity: Nit
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** Line 287; `FGAStore` step 7 (line 445).
* **Discrepancy Description**: The `FGAModel` ConfigMap already carries `FGA_API_URL` and `FGA_STORE_ID`, and every CUJ reads only the model ConfigMap.
* **Rationale & Recommendation**: Drop `publishConnection` from `FGAStore` in v1, unless a consumer is named that needs the store without a model.

---

## Part 2: Inventive-Catalyst Findings (False Compromises)

A false compromise is a trade-off the document accepts as unavoidable when an established pattern could remove it. The reviewer found five.

The reviewer also found no false compromise in these areas:
* `ServerReachable` is kept separate from `Ready` (G3).
* There is one immutable `FGAModel` for each model version (M2, M3).
* Atomicity and capacity are balanced by capping a set at 50 tuples written in one `Write` call (T4).
* Creating a named object, and treating `AlreadyExists` as "taken", serves as the claim lock (C2).

### I1. Removing a tuple from Git does not revoke it once the tuple is marked "observed" - Severity: Major
* **Reviewer Lens:** `egm-inventive-catalyst`
* **Affected Scope:**
  * `FGATupleSet` status and reconcile step 4 (lines 546-551, 591-596).
  * CUJ 3 (lines 214-228).
  * Alternatives T1 and T2 (lines 922-936).
  * G2 and G6 (lines 65-68, 86-89).
  * The `docs/operations.md` item on emergency removal of a bootstrap tuple through Git (lines 1613-1614).
* **Discrepancy Description (False Compromise)**: The design treats two goals as opposed and chooses the first:
  * **Safety:** never delete a tuple the operator cannot prove it wrote.
  * **Revocation:** deleting a line in Git removes that right on the server.

  Ownership is known only through a ledger kept in `status`. Every declared tuple becomes `observed` in these cases:
  * after a cluster rebuild;
  * after the status is wiped;
  * on a first install where the tuple already existed on the server.

  Removing such a tuple from Git only drops it from the `observed` list, and the admin or validator right stays on the server. `LedgerRebuilt` is only a Warning. The operations guide still promises emergency removal through Git, and that removal fails silently in exactly the recovery cases G2 is meant to cover. Alternatives T1 and T2 were rejected without noting that revocation is what gets lost.
* **Rationale & Recommendation (Inversion)**: Let the author state that a tuple must be absent, instead of having the operator infer it from the ledger.
  * Add a field such as `spec.revoke: [{user, relation, object}]`. The operator deletes these tuples with `on_missing: ignore`, whether or not the ledger owns them. G6 still holds, because nothing is deleted by inference.
  * Optionally, add a one-shot annotation such as `openfga.kraftr.io/adopt-observed: "true"`. After a rebuild, it lets a person move `observed` tuples into `owned`.
  * Keep `LedgerRebuilt` set until one of these actions is taken.
  * Point the emergency-removal procedure in the operations guide at `spec.revoke`.
* **Secondary Liabilities**:
  * Revoke entries count against the 100-operation budget, so the combined length of `tuples` and `revoke` must be capped, for example at 50.
  * Revoke lists grow over time and need a convention for cleaning them up.
  * A CEL rule must reject a tuple that appears in both `tuples` and `revoke`.
  * The adoption annotation is risky: it can claim tuples that another system wrote.

### I2. Teardown must choose between hanging and leaking, and the price is `patch` access to every Secret in the cluster - Severity: Major
* **Reviewer Lens:** `egm-inventive-catalyst`
* **Affected Scope:**
  * CUJ 5 and CUJ 6 (lines 240-262).
  * "Remote-cleanup finalizer", "Credential Secret protection" and "Dependency chain on deletion" (lines 338-361).
  * Operator RBAC (lines 661-665).
  * Alternatives O2 and O2c (lines 971-1002).
  * Implementation item 24a (lines 1302-1310).
* **Discrepancy Description (False Compromise)**: Cleanup is tied to the lifetime of the namespace, and the design weighs only two options:
  * keep the namespace in `Terminating` until the server answers, or until an admin sets the skip annotation;
  * give up and leak the remote store or tuples.

  To keep credentials readable while the namespace is blocked, the operator gets `patch` on Secrets across the whole cluster. RBAC cannot limit that permission to `metadata.finalizers`, so the operator could rewrite any Secret's data. If the operator itself is down, tenant Secrets stay stuck in `Terminating`. A third option, deferring the cleanup work to a separate record, is never considered.
* **Rationale & Recommendation (Intermediary plus Preliminary Action)**:
  * When an object with the `Delete` policy is finalized, write a cluster-scoped cleanup record, for example `FGACleanupTask`. It holds the server connection, the store ID, and the owned tuples or store to delete. Then release the namespace finalizers at once.
  * While a `Delete` dependent exists, copy its credentials ahead of time into a holding Secret in the operator's own namespace. Reading it needs only a namespaced Role.
  * A worker processes the records when the server is reachable, and reports anything left over through conditions on the records and a metric.
  * As a result, the cluster-wide Secret `patch` permission and the `credentials-in-use` finalizer go away, and CUJ 5 no longer blocks the namespace.
  * Unfinished cleanup stays visible in a durable object instead of an Event, which would expire.

  This complements Z1: if Delete stays in v1, this is the cheaper way to build it.
* **Secondary Liabilities**:
  * A new cluster-scoped kind to version.
  * Copies of credentials are gathered in the operator namespace. That namespace becomes a more valuable target, and the copies need their own rotation handling.
  * A cleanup record can outlive a server that is shut down for good. A dead-letter state and an admin "abandon" action are needed.
  * If a namespace name is reused, a new `FGAStore` may want a store whose deletion is still pending. The claim must not be released until the cleanup record is done.
  * Cleanup no longer finishes before the namespace is gone. This affects e2e tests that wait for the namespace to disappear.

### I3. One shared pool of workers lets a single unreachable server stall every tenant - Severity: Major
* **Reviewer Lens:** `egm-inventive-catalyst`
* **Affected Scope:**
  * Components (lines 268-289).
  * Resync and backoff after transient errors (lines 320-322).
  * Retry of the version probe (lines 581-582).
  * Security model: tenants can point an `FGAServer` at any URL (lines 650-654).
  * NFR Performance (lines 1028-1032).
  * `cmd/main.go` (lines 1240-1246) and the Factory (lines 1380-1384).
* **Discrepancy Description (False Compromise)**: One manager with leader election serves every namespace and every server, and the design treats this as free. It sets none of the following:
  * a timeout for each HTTP call;
  * `MaxConcurrentReconciles`;
  * any separation between servers.

  controller-runtime runs one worker per controller by default. The threat model allows a tenant to point an `FGAServer` at an address that never answers. Calls to that address would hold the store, model and tuple-set workers until they time out. Reconciles for every other namespace would wait behind them, including finalizers waiting for cleanup. The NFR covers request volume but not this case.
* **Rationale & Recommendation (Segmentation plus Beforehand Cushioning)**:
  * In `openfga.Factory`, give each server its own concurrency limit, keyed on the server's UID.
  * Set a short connect timeout and a limit on each request.
  * Raise `MaxConcurrentReconciles` above 1.
  * Add a circuit breaker for each server. When it is open (`ServerReachable=False`), dependents skip remote calls and requeue at a longer interval. Converged objects keep `Ready=True`, as G3 already intends.
  * Expose the breaker state as a metric.
* **Secondary Liabilities**:
  * More settings to tune: timeouts, breaker thresholds and concurrency.
  * Recovery is noticed later, by up to one breaker retry interval.
  * Breaker state lives in memory and resets when another replica takes over as leader.
  * Higher concurrency needs care around shared indexes and claim races. These are already guarded by `resourceVersion`.

### I4. The cluster-scoped claim could restore a store's identity after a prune, but the design still asks the author to pin it by hand - Severity: Nit
* **Reviewer Lens:** `egm-inventive-catalyst`
* **Affected Scope:**
  * G1 (lines 59-64).
  * `FGAStore` reconcile step 4 (lines 431-438).
  * Admission rules (lines 446-459) and the claim section (lines 460-483).
  * Alternatives I2 and I3 (lines 804-824).
* **Discrepancy Description (False Compromise)**: The design assumes a human commit is needed for two things:
  * recovering an unpinned `FGAStore` after a GitOps prune and re-create;
  * proving that the operator created a store.

  The cluster-scoped `FGAStoreClaim` already outlives a prune and re-create in the namespace. It is keyed by the owner's namespace and name, and it records the store ID. As designed, a pruned and re-created unpinned store still hits `StoreNameConflict` and needs a manual pin. It also loses `createdByOperator` for good, which rules out `Delete` for ephemeral environments.
* **Rationale & Recommendation (Self-Service)**:
  * Record `createdByOperator` on the claim when the claim is created.
  * In step 4, before calling `ListStores`, look for a claim on this server owned by this namespace and name, using a new index on `spec.owner`. If one exists, restore `status.storeId` and `createdByOperator` from it.
  * A full cluster rebuild still needs the pin. That is a real limit, not a false compromise.

  This only matters if the claims stay in v1 (see Z2).
* **Secondary Liabilities**:
  * The claim becomes the source of truth for ownership, so an admin who edits claims could fake `createdByOperator`. Making the field immutable with CEL would limit this.
  * One more index.
  * The admission policy cannot read claims, so the rule that refuses `Delete` with a pinned ID at creation still applies. The benefit is limited to unpinned objects.

### I5. The version result is cached for the life of the client and relies on error text - Severity: Nit
* **Reviewer Lens:** `egm-inventive-catalyst`
* **Affected Scope:** `FGATupleSet` reconcile step 2 (lines 568-585); the Factory (lines 1380-1384).
* **Discrepancy Description (False Compromise)**: The probe runs once for each combination of server object, Secret version and generation. Suppose the server behind an unchanged object is downgraded below v1.10. Nothing probes again, and the lost `on_duplicate: ignore` behaviour then shows up on every reconcile as a misleading `InvalidTuple`. Telling the versions apart also depends on matching server messages, which are not a stable contract.
* **Rationale & Recommendation (Blessing in Disguise)**:
  * Treat a duplicate-tuple or missing-delete error from a normal `Write` as a signal to clear the cached result and probe again.
  * Report `UnsupportedServerVersion` instead of `InvalidTuple`.
  * Match on gRPC or HTTP error codes rather than message text wherever the code alone tells the cases apart.

  If Z3 is adopted and the probe is dropped, this finding goes away.
* **Secondary Liabilities**:
  * Slightly more error classification in `internal/openfga/errors.go`.
  * One extra probe request each time such an error occurs.
