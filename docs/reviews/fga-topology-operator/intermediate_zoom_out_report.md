# Goldfish Review Report

**Target:** `docs/designs/fga-topology-operator.md` (full file, lines 1-1637)

**Stage:** Intermediate Zoom Out (Stage 8). The document has not been edited since the Stage 5, 6 and 7 reports.

**Finding ID key:**
- **Z1-Z9 and I1-I5:** findings from `zoom_out_report.md` (Stage 5).
- **C1-C8:** findings from `comprehension_report.md` (Stage 6).
- **Critic findings:** cited by their titles in `critic_report.md` (Stage 7).

## Reviewer Status

| Reviewer | Status |
| --- | --- |
| `egm-zoom-out` | completed |

**Severity breakdown:** 0 Blocker, 6 Major, 5 Nit.

**Overall verdict:** About half of the comprehension and critic findings come from four features that The Problem (lines 27-55) never asks for:
- the `Delete` policy;
- shared-server tenancy;
- the version probe;
- conditional bootstrap tuples.

Fixing those findings one at a time would add more than it removes. It would bring another admission policy, a cleanup kind or credential copies, new rules about when `status` can be trusted, a probe contract test, model-based validation, and spec fields to revoke or adopt tuples. All of that would only defend features that v1 does not need. Decide the scope first, then fix whatever findings are left.

## Prioritized Findings (Blockers -> Major -> Nits)

### F1. Settle the scope before fixing any finding - Severity: Major
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** Whole document; Status "Approved" (line 4). Related: Z1, Z2, Z3, Z4; critic "No consolidated Risks and Mitigations section".
* **Discrepancy Description**: Many later findings disappear once the scope is cut. If the author fixes them before deciding the scope, that work is wasted.

  | Finding | Goes away if |
  | --- | --- |
  | Critic "Cluster-wide Secret `patch` cannot be limited to finalizers" | Z1 |
  | Critic "Security decisions trust `status`" | Z1 + Z2 |
  | Critic "The version probe rests on an unverified validation order" | Z3 |
  | Critic "G3 says every kind reports conditions..." | Z2 |
  | Critic nit "A store and models are created before an unsupported server is detected" | Z3 |
  | Critic nit "Smaller lifecycle and quota gaps" (except the Kubernetes 1.33 floor) | Z1 + Z2 |
  | Critic nit "Alternative IDs are numbered unevenly" | Z1 |
  | C1 | Z2 |
  | C7 | F5 |

  C2 shrinks a lot under F6. The critic's Risks section shrinks too, because half of the risks it would list exist only because of Z1 and Z2: the cluster-wide Secret `patch`, Secrets stuck in `Terminating`, and trust in `status`.
* **Rationale & Recommendation**: Decide Z1, Z2, Z3, Z4 and F5 first. Then write the Risks section, covering only the risks that remain.

### F2. A `Retain`-only v1 with no shared servers needs no finalizers at all - Severity: Major
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** "Remote-cleanup finalizer", "Credential Secret protection" and "Dependency chain on deletion" (lines 338-361); the `FGAServer` and `FGAStore` deletion bullets (lines 398-400, 477-483); `FGATupleSet` deletion (lines 615-618); `status.storeRef` (line 547); items 19, 24, 24a and 45a; uninstall notes (lines 1033-1036). Related: Z1, Z2, I2, I4; critic "Cluster-wide Secret `patch`...", "Security decisions trust `status`" and "Smaller lifecycle and quota gaps".
* **Discrepancy Description**: Z1 counted only the cleanup machinery that `Delete` needs. If v1 also has no claims (Z2), no deletion path needs a remote call or has to release an object. That removes:
  - every finalizer on `FGAServer`, `FGAStore` and `FGATupleSet`;
  - the `ServerHasDependents` and `StoreHasDependents` waits;
  - `status.storeRef` and its index;
  - `cleanup.go` and the skip annotation;
  - the uninstall rule to delete the CRs before the operator, and the manual steps for removing finalizers.

  Keeping `Delete` and fixing the critic findings instead would need:
  - a second admission policy, bound to the operator's account, to guard Secret updates, or a new `FGACleanupTask` kind plus credential copies (I2);
  - a rule that `createdByOperator` and `status.storeId` count only when a claim backs them;
  - a defined way to release claims on each deletion path;
  - another claim index (I4).

  The only reason for `Delete` is preview environments, and The Problem does not mention them.
* **Rationale & Recommendation**: Ship v1 with `Retain` only and no finalizers. Under Future Improvements, record a cheaper path than I2 for later: allow `Delete` only on stores whose server credentials live outside the tenant namespace, for example a `ClusterFGAServer` whose Secret sits in the operator namespace. Deleting a tenant namespace then cannot delete those credentials, so the Secret finalizers and the cluster-wide `patch` permission are not needed.

### F3. Fixing the probe makes it more complex, while Alternative O1 removes every probe finding - Severity: Major
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** G8 (lines 94-96); V2 (lines 139-151); `FGATupleSet` step 2 (lines 568-585); O1 (lines 961-969); items 27, 28, 30, 32, 49 and 52. Related: Z3, I5; critic "The version probe rests on an unverified validation order..." and nit "A store and models are created before an unsupported server is detected".
* **Discrepancy Description**: Fixing the probe as I5 and the critic suggest would add:
  - a new verified fact, V6, checked against two server versions;
  - matching on error codes;
  - a `ProbeInconclusive` Stalled reason;
  - clearing the cached verdict when certain errors occur;
  - a contract test in CI;
  - an earlier probe, run before any store or model is created.

  All of this protects one promise in G8: that the operator detects an old server "before any tuple is written". The Problem does not need that promise. On an old server the first write succeeds, the second fails loudly, and no data is lost.
* **Rationale & Recommendation**:
  - Adopt O1. Relax G8 to: "an older server is reported as `UnsupportedServerVersion` on the first conflicting write."
  - Classify the duplicate-tuple and missing-delete errors by error code in `errors.go` (item 29).
  - Drop `ProbeConflictOptions`, the hand-built request, the probe cache, the probe tuple, the v1.9.5 e2e job and most of V2.
  - Keep one line in V2 explaining why v1.10 is the minimum version.

### F4. Fix revocation by removing the owned/observed split, not by adding API fields - Severity: Major
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** G2 and G6 (lines 65-68, 86-89); `status.observed` (line 551); step 4 (lines 591-596); CUJ 3 (lines 222-223); item 36; the operations-guide item on emergency removal (line 1614). Related: I1, C2, C3; critic "Revocation fails silently after `LedgerRebuilt`".
* **Discrepancy Description**: Both proposed fixes add API surface to keep the split between owned and observed tuples:
  - I1 adds a `spec.revoke` list, an adopt annotation, a combined cap on tuples plus revokes, a CEL rule that forbids a tuple in both lists, and a convention for cleaning up revoke lists.
  - The critic adds an opt-in to adopt observed tuples, plus a lasting condition.

  The split protects one case only: an application writes a tuple at runtime that matches a declared bootstrap tuple, and the author later removes it from Git. The Problem (lines 34-35) calls bootstrap tuples configuration. Under the usual GitOps meaning of a spec, a declared tuple is managed, and removing it from Git removes it. That reading also keeps emergency removal through Git working (line 1614).
* **Rationale & Recommendation**:
  - Drop `observed`. Every declared tuple goes into `owned`, whether the operator wrote it or found it already there.
  - Restate G6 as: "the operator only ever deletes tuples that were declared in this `FGATupleSet`."

  This change removes:
  - the reads in step 4 that classify each new tuple, up to 50 calls;
  - `LedgerRebuilt`;
  - the definition gap in C3;
  - the critic's case of an observed tuple whose condition differs from the declared one.

  State the one remaining limit: a tuple removed from Git at the same time as a loss of `status` is not deleted. If G6 is kept as written, prefer I1's explicit `spec.revoke` list to an adopt annotation.

### F5. Conditional bootstrap tuples are unrequested scope and the only non-atomic write path - Severity: Major
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** `condition` field (lines 543-545); `conditionHash` (line 550); step 7 (lines 610-612); V3 (lines 152-156); items 15 and 36; the item 49 e2e test "condition change in two calls". Related: C7; critic "The condition-change path is not atomic and can remove admins".
* **Discrepancy Description**: The Problem and every CUJ deal only with unconditional administrators, groups and validators. Conditional tuples bring the one write sequence that can remove an admin, which is the same failure that led the design to reject T4. The critic's fix checks the condition against the locally compiled model before deleting. That brings in the semantic checking that M5 rejected as a heavy dependency. C7 then asks what `conditionHash` covers.
* **Rationale & Recommendation**: Remove `condition` from v1 tuples and list it under Future Improvements. Adding it later breaks nothing. This removes C7, the critic finding, step 7, `conditionHash` and one e2e test. If conditions must stay:
  - check only that the condition name exists in the compiled model's `conditions` map;
  - document that changing a condition is not atomic;
  - do not type-check the parameters.

### F7. Guard against tenant-caused stalls with cheap defaults, not per-server isolation - Severity: Major
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** "Resync" (lines 320-322); Security model (lines 649-654); Performance (lines 1028-1032); items 18 and 30. Related: I3, Z2; critic "Tenant-controlled endpoints can stall the operator and leak data through conditions".
* **Discrepancy Description**: I3 and the critic propose per-server concurrency limits, circuit breakers, breaker metrics and an endpoint allowlist for the operator. Most of that is premature:
  - controller-runtime's per-item rate limiter already slows retries against a dead server;
  - the real risk is a call that stays blocked for a long time, and a timeout bounds that.

  Z2 does not make this finding moot. It keeps the namespaced `FGAServer`, which is how a tenant can point the operator at any URL.
* **Rationale & Recommendation**: In the Technical Plan, state:
  - a per-request timeout on the shared `http.Client`;
  - a small `MaxConcurrentReconciles` value above 1;
  - truncation of server messages before they are copied into conditions.

  Leave breakers, per-server semaphores and the allowlist out of v1 until a stall happens in practice.

### F6. Which conditions affect `Ready` becomes a one-sentence question after Z1, Z4 and F4 - Severity: Nit
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** Lines 439-444, 586-590 and 594-596; item 10 (lines 1161-1163). Related: C2; critic nit "The overlap check misses tuple sets that have no status yet".
* **Discrepancy Description**: The extra conditions go away with the scope cuts:
  - `DeletePolicyIgnored` goes with Z1.
  - `TupleOwnershipConflict` goes with Z4.
  - `LedgerRebuilt` goes with F4.

  Only `StoreIdNotPinned` is left, and the document already says it does not affect `Ready`. Under Z4, the critic's case of a set with no status yet repairs itself: the operator ignores duplicates when writing, so if one set deletes a tuple that a new set still declares, the new set writes it back on its next reconcile.
* **Rationale & Recommendation**: Adopt Z4 and F4. Then C2 needs one sentence: "Additional condition types are informational and never affect `Ready`."

### F8. A source-level hash is not needed, because the `FGAModel` spec cannot change - Severity: Nit
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** V5 (lines 165-175); `FGAModel` steps 3-5 (lines 512-521); item 34. Related: critic "Model hash identity can break G4 (immutability) and G2 (no duplicates)".
* **Discrepancy Description**: The spec cannot change after creation (`self == oldSelf`, line 490). So once `status.modelId` is set, checking the hash again in step 4 does nothing useful. That check is also the only way a library upgrade could change `FGA_MODEL_ID`. The hash matters only when the operator looks the model up again after losing `status`. There, a library upgrade could change the hash, which at worst creates one duplicate model with the same meaning. That causes no harm.
* **Rationale & Recommendation**:
  - In step 4, stop if `status.modelId` is set and the model still exists. Do not check `status.modelHash` there.
  - Use the hash only in step 5.
  - Fill in a missing `schema_version` before hashing JSON input.
  - Do not add a source hash.

### F9. Use list-map keys instead of a custom CEL uniqueness rule - Severity: Nit
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** CEL rule on tuples (lines 555-558); item 15. Related: critic nit "The CEL cost of the tuple uniqueness check may exceed the budget".
* **Discrepancy Description**: A pairwise CEL rule, plus `maxLength` limits to stay within the CEL cost budget, rebuilds by hand a check the API server already provides.
* **Rationale & Recommendation**: Mark the list `x-kubernetes-list-type: map` with keys `user`, `relation` and `object`. The API server then rejects duplicates itself, at no CEL cost. Keep `maxLength` on the fields.

### F10. Keep the ConfigMap conflict fix, and make it smaller with Z9 - Severity: Nit
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** "ConfigMap publication" (lines 330-337); item 39. Related: Z9; critic "ConfigMap conflict detection is blind under a label-filtered cache".
* **Discrepancy Description**: This critic fix is small and worth doing:
  - one uncached GET before the first apply;
  - no forced apply onto a ConfigMap that lacks the managed-by label.

  Without it, deleting a CR could garbage-collect a ConfigMap that a user owns. If the store-level ConfigMap is dropped (Z9), only one publisher is left, so the check is needed in one place instead of two.
* **Rationale & Recommendation**: Adopt the critic's fix in `internal/publish`, and adopt Z9. Add no other protection layers.

### F11. Smaller follow-ups once the scope is cut - Severity: Nit
* **Reviewer Lens:** `egm-zoom-out`
* **Affected Scope:** Line 268; lines 693-695; Alternatives C1-C4, T1, T2; line 1613. Related: critic "Reconciler count contradicts the diagram and the text", "Rejections with no stated rationale", "Smaller lifecycle and quota gaps" (the 1.33 floor), "Missing links and a dangling reference".
* **Discrepancy Description**: Several smaller critic findings change once Z1, Z2 and F4 are decided.
* **Rationale & Recommendation**:
  - After Z2 there are four reconcilers and four kinds. Fix the count once, after the cut.
  - Alternatives C1-C4 no longer need reasons for being rejected.
  - T1 and T2 still need reasons, because F4 depends on them. The reason should either accept losing the ability to revoke a tuple as a trade-off, or point to F4.
  - Without the admission policy installed by default (Z1), check whether CEL transition rules alone still justify the Kubernetes 1.33 minimum. It may be possible to lower it.
  - With `Retain` only, `docs/operations.md` no longer needs the procedure "remove `Delete` after a rebuild" (line 1613). That resolves half of the dangling-reference finding.

## Findings That Stay Valid Whatever Scope Is Chosen

The following earlier findings are not affected by the scope decision, and none of them adds design scope:
- **Stage 5 zoom-out:** Z5 (audit the community operators), Z6 (Helm chart generation), Z7 (open questions) and Z8 (too much detail).
- **Stage 6 comprehension:** C4, C5, C6 and C8.
- **Stage 7 critic:**
  - the load estimate;
  - the downgrade claim;
  - the evidence wording;
  - the missing links;
  - "silently loses";
  - the heading levels;
  - the style and formatting nits.
