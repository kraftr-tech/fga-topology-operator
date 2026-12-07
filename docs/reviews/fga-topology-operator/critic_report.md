# Goldfish Review Report

**Target:** `docs/designs/fga-topology-operator.md` (`FeatureRange, lines 1-1059`)

## Reviewer Status

| Reviewer | Status |
| --- | --- |
| `egm-design` | completed |
| `egm-structural` | completed |
| `egm-style` | completed |

**Severity breakdown (after removing duplicates):** 0 Blocker, 20 Major, 18 Nit.

Where more than one reviewer raised the same point, the findings are merged and every lens that raised it is listed. When reviewers gave different severities, the higher one is used.

## Prioritized Findings (Blockers -> Major -> Nits)

### No consolidated Risks and Mitigations section - Severity: Major
* **Reviewer Lens:** `egm-design`, `egm-structural`
* **Affected Scope:** Whole range. Risk content is scattered across lines 224-228, 342-344, 355-357, 642-669 and 1022-1036.
* **Discrepancy Description**: The feature-spec standard requires the spec to call out failure modes, security implications, scalability limits and their mitigations explicitly. This spec spreads them across a "Known limit" note in CUJ 3, a "Cost:" note under Credential Secret protection, "What it does not guarantee" under Security model, and a single Performance bullet. Several risks are never named as risks at all:
  * the operator is a single point of failure for drift correction;
  * Secrets stay `Terminating` while the operator is down;
  * the operator holds cluster-wide `patch` on Secrets;
  * revocations are silently skipped after `LedgerRebuilt`;
  * the condition-change path is not atomic;
  * the spec sets no ceiling on CRs, servers or models per store.
* **Rationale & Recommendation**: Add an H2 "Risks & Mitigations" section. For each risk, give the category, impact, mitigation and residual risk, and link to the existing subsections instead of repeating them. State the scale limits that were tested.

### Community operators excluded rather than evaluated (A5) - Severity: Major
* **Reviewer Lens:** `egm-design`, `egm-structural`, `egm-style`
* **Affected Scope:** Lines 743-753; also Future Improvements at line 1056
* **Discrepancy Description**: A5 says "Excluded from consideration by author", "not audited" and "A quick search found none", and the three named projects have no links. Reusing an existing operator is the most obvious alternative to building a new one, and the standard requires proof that viable designs were considered. "A quick search" is subjective and cannot be repeated. The entry says the operators were not considered, yet it lists their cons.
* **Rationale & Recommendation**: Audit each of the three projects against G1-G6 and link each repository, or move A5 into Open Questions as a tracked follow-up. If you keep a search claim, give its date and scope.

### Rejections with no stated rationale - Severity: Major
* **Reviewer Lens:** `egm-design`, `egm-structural`, `egm-style`
* **Affected Scope:** Lines 861 (C3), 881 (M1), 930 (T1), 936 (T2); also lines 740-741 (A4)
* **Discrepancy Description**: These entries end with "Rejected by author." and give no reason. The standard requires the reason itself to state the trade-off, and a Cons list next to it does not do that. A4's reason ("replacing them is the purpose of the project") is circular. The phrase "Rejected by author" appears more than 25 times.
* **Rationale & Recommendation**: Give each entry a one-line reason that names the con that decided it, as A1, A2 and C2 already do. For A4, point to the four failures listed in "The Problem" (lines 41-51). Consider stating "Rejected by author" once at the top of the section.

### "Open Questions: None" and "Status: Approved" contradict open items in the body - Severity: Major
* **Reviewer Lens:** `egm-structural`, `egm-style`, `egm-design`
* **Affected Scope:** Line 4, lines 121-127; contradicted at 302-304, 749-753, 822, 908-909, 1016
* **Discrepancy Description**: Several items are still undecided or unchecked:
  * whether to use `fluxcd/pkg/runtime` "if its dependency weight is acceptable", which gives no measurable threshold;
  * the store's `created_at` is "(unchecked)";
  * modular-model support is "unchecked";
  * store-scoped access control is "reported as experimental (not verified)";
  * the community operators are "not audited";
  * whether deletes are validated against the model (see the version-probe finding below).
* **Rationale & Recommendation**: List each item under Open Questions, with an owner or a reason it is safe to defer. Otherwise resolve it and remove the hedging words. For the status library, state a criterion (for example, a maximum number of added transitive modules) or make the decision now.

### Reconciler count contradicts the diagram and the text - Severity: Major
* **Reviewer Lens:** `egm-structural`, `egm-style`
* **Affected Scope:** Line 268, compared with the diagram at 275-280 and lines 294 and 365-366
* **Discrepancy Description**: Line 268 says "five reconcilers". The diagram shows four, and lines 294 and 366 say the two server kinds share one reconciler, which also gives four.
* **Rationale & Recommendation**: Write "four reconcilers (one shared by `FGAServer` and `ClusterFGAServer`)". If "five" means five registered controllers, say so explicitly.

### The version probe rests on an unverified validation order and on matching error text - Severity: Major
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** Lines 568-585 (and V2 at 139-151)
* **Discrepancy Description**: The probe relies on three claims that are not among V1-V5:
  * deletes are not validated against the model;
  * v1.10 rejects `on_missing` with an exact message before it touches storage;
  * older servers return `cannot delete a tuple which does not exist`.

  If the gateway rejects the enum first, or a server version validates tuple types before options, the probe gets an answer it does not recognise. It then retries forever, blocks every `FGATupleSet` on that server, and never raises `UnsupportedServerVersion`.
* **Rationale & Recommendation**: Verify all three claims against v1.9.5 and v1.10.0 and record them as V6. Classify answers by error code, not message text. Treat an unrecognised 400 as a Stalled verdict (for example `ProbeInconclusive`) rather than a transient error. Add a CI contract test against both versions.

### Model hash identity can break G4 (immutability) and G2 (no duplicates) - Severity: Major
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** Lines 165-175, 512-521; G2 at 65-68, G4 at 76-79
* **Discrepancy Description**: The hash is taken over the compiled output, and that output depends on the `openfga/language` version. An operator upgrade that changes the transformer's output therefore produces a new model and a new `FGA_MODEL_ID` from an "immutable" `FGAModel`, which is the behaviour M2 was rejected to avoid. JSON input that lacks `schema_version`, which the server fills in, never matches after a status loss, so the operator writes duplicate models.
* **Rationale & Recommendation**: Once `status.modelId` is set and the model still exists on the server, never change it. Hash the source input separately and search or write only when the source changes. Require `schema_version` in JSON input, or normalise it before hashing.

### ConfigMap conflict detection is blind under a label-filtered cache - Severity: Major
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** Lines 330-337
* **Discrepancy Description**: The cache only holds ConfigMaps that carry the managed-by label, so it cannot see an existing unlabeled ConfigMap with the same name. A forced server-side apply would take that ConfigMap over and add an `ownerReference`. Deleting the CR would then garbage-collect a ConfigMap the user owns.
* **Rationale & Recommendation**: Before the first apply, read the ConfigMap with an uncached `APIReader` GET. Never force the apply when the existing object lacks the label. Document this as a tested case.

### Cluster-wide Secret `patch` cannot be limited to finalizers - Severity: Major
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** Lines 345-357, 661-665, 1024-1027
* **Discrepancy Description**: RBAC cannot restrict `patch` to `metadata.finalizers`, so the operator's service account can rewrite the data of any Secret in the cluster. "Patch only to add and remove the finalizer" is an intention, not something the cluster enforces. O2c does not consider copying the needed credentials into an operator-owned Secret while a cleanup is pending.
* **Rationale & Recommendation**: Ship a `ValidatingAdmissionPolicy`, bound to the operator's service account, that denies any Secret update changing more than `metadata.finalizers`. Add the credential-snapshot option to the alternatives, with a rationale.

### Security decisions trust `status`, and tenant write access to status is unspecified - Severity: Major
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** Lines 413-417, 426-430, 446-459, 666-669
* **Discrepancy Description**: The admission policy and the reconciler treat `status.storeId` and `status.createdByOperator` as authoritative. A tenant who can write `fgastores/status` could do two things:
  * set `status.storeId` to an unclaimed store, which bypasses `AdoptionNotAllowed`;
  * set `createdByOperator: true`, which unlocks `Delete`.

  The tenant roles do not say whether they exclude `*/status`.
* **Rationale & Recommendation**: State that `openfga-edit` grants no `*/status` subresources. Treat any `status.storeId` that is not backed by an existing claim as an adoption. Add both cases to the threat model.

### Revocation fails silently after `LedgerRebuilt` - Severity: Major
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** Lines 220-223, 551, 591-596
* **Discrepancy Description**: After a rebuild or a status loss, every bootstrap tuple becomes `observed` and is never deleted. Removing an admin from Git then leaves the admin right on the server, and only a Warning Event records it. That is a security gap, not just a leftover tuple.
* **Rationale & Recommendation**: Add an explicit opt-in, such as an annotation or a `spec.adoptObserved` field, that promotes `observed` tuples to `owned`. Keep a persistent condition, not only an Event, while removed `observed` tuples remain. List this in the risks section.

### The condition-change path is not atomic and can remove admins - Severity: Major
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** Lines 610-612, compared with T4 at 949-957
* **Discrepancy Description**: The spec deletes the old tuple first and writes the new one second. If the second write is rejected, for example because the condition name or context is invalid, the admin tuple stays deleted. T4 was rejected for exactly this failure. Separately, the spec does not say what happens when an `observed` or drifted tuple carries a different condition on the server: the `on_duplicate: ignore` write would then fail on every reconcile.
* **Rationale & Recommendation**: Validate the condition name and parameter types against the locally compiled model before the delete. Define the behaviour for a condition mismatch, for example a distinct `TupleConditionConflict` Stalled reason.

### Tenant-controlled endpoints can stall the operator and leak data through conditions - Severity: Major
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** Lines 107-110, 320-322, 388-393, 649-654
* **Discrepancy Description**: Any tenant can point an `FGAServer` at an endpoint that hangs. The spec sets no call timeouts, no reconcile concurrency and no per-server isolation, so one tenant can stall the work queue for everyone. Server error messages are copied into conditions, which lets a tenant use the operator as an SSRF probe and read the responses in status.
* **Rationale & Recommendation**: Specify per-call timeouts, `MaxConcurrentReconciles`, and per-server backoff or circuit breaking. Truncate and sanitise messages copied from the server. Offer an optional operator-level allowlist of endpoints.

### Additional Resources and Future Improvements sit inside Non-Functional Requirements - Severity: Major
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** Lines 1040 and 1046
* **Discrepancy Description**: Both are H3 headings, so the outline places them under "Non-Functional Requirements". The horizontal rule at line 1038 shows they were meant to stand on their own.
* **Rationale & Recommendation**: Promote both headings to H2.

### Missing links and a dangling reference - Severity: Major
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** Lines 123-126, 133, 228, 745-746, 1042-1044
* **Discrepancy Description**: Upstream commits, tags and PRs (for example PR #229 and PR #2103), and the community repositories, are named in plain text with no URLs, so a reader cannot follow the "verified" claims back to their sources. `docs/operations.md` (line 228) does not exist. Additional Resources lists one source, although V1-V5 cite at least six.
* **Rationale & Recommendation**: Turn each cited source into a Markdown link and collect them in Additional Resources. Mark `docs/operations.md` as "to be written", or point it at a task in the implementation plan.

### "Verified upstream behaviour" claims more than its evidence shows - Severity: Major
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 129, 165-175, 514
* **Discrepancy Description**: The items in this section cite source reading, not test runs. V5's conclusion that a model read back from the server "hashes the same" is an inference about runtime behaviour, and no round-trip test is cited. Line 514 rejects `protojson` because its output varies between library versions, but deterministic `proto.Marshal` carries the same caveat.
* **Rationale & Recommendation**: Rename the heading to "Upstream behaviour (checked by source reading)". Change V5 to "is expected to hash the same" and name the test that will confirm it. Apply the version-stability caveat to both encodings, or drop it from both.

### "Silently loses every runtime tuple" overstates the failure - Severity: Major
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 46-48
* **Discrepancy Description**: The old store and its tuples still exist on the server. What actually happens is that the backend gets pointed at a new, empty store, but "loses" suggests the data is destroyed.
* **Rationale & Recommendation**: Rewrite it as "...and point the backend at it; the backend no longer sees any runtime tuple in the original store."

### G3 says every kind reports conditions, which contradicts the `FGAStoreClaim` exception - Severity: Major
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 69-71, compared with 268-269 and 309-310
* **Discrepancy Description**: G3 says every kind reports `Ready`, `Reconciling` and `Stalled`. However, `FGAStoreClaim` has no reconciler, and line 310 excludes it from `ServerReachable`. The spec never says whether a claim has any status at all.
* **Rationale & Recommendation**: In G3, write "Every kind except `FGAStoreClaim`". At line 309, state whether claims carry any status.

### Load estimate has no numbers behind it - Severity: Major
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 1031-1032
* **Discrepancy Description**: "For a few hundred CRs this is a few requests per second at most" uses vague quantities, although the inputs needed to calculate it are already in the spec.
* **Rationale & Recommendation**: Show the calculation. At a 5-minute resync, N objects cost about N/300 requests per second, so 300 CRs give about 1 request per second. Add the burst cost after a status loss: paginated `ReadAuthorizationModels` calls multiplied by the number of models.

### Downgrade compatibility claim is untested - Severity: Major
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 1033-1034
* **Discrepancy Description**: "A downgrade keeps working as long as the CRD schema is unchanged" states a guarantee with no evidence behind it. It also ignores the meaning of status fields (the `owned`/`observed` ledger and `createdByOperator`), which an older binary could misread even with an unchanged schema.
* **Rationale & Recommendation**: Narrow the claim to what will be tested, for example "between patch releases of the same CRD version", or describe it as a target rather than a guaranteed property.

### A store and models are created before an unsupported server is detected - Severity: Nit
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** Lines 94-96, 395-397, 431-438
* **Discrepancy Description**: On an old server, the store and models already exist when the probe fails. The name-conflict check also only works if the client-side name filtering pages through all stores, and the spec does not say that it does.
* **Rationale & Recommendation**: State that the check pages through all stores. Either run the probe earlier, or document that a store is left behind.

### The overlap check misses tuple sets that have no status yet - Severity: Nit
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** Lines 586-590
* **Discrepancy Description**: The check uses an index on `status.storeId`, so two new tuple sets can both claim the same tuple as `owned`. The spec also does not say whether `TupleOwnershipConflict` affects `Ready`.
* **Rationale & Recommendation**: Find the store through `spec.modelRef` when checking for overlaps, and state the effect on `Ready`.

### The CEL cost of the tuple uniqueness check may exceed the budget - Severity: Nit
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** Lines 555-558
* **Discrepancy Description**: The rule compares every pair of up to 50 items, and the string fields have no `maxLength`. The CEL cost may exceed the CRD budget, in which case the CRD fails to install.
* **Rationale & Recommendation**: Set `maxLength` on each tuple field, or use `x-kubernetes-list-type: map` with those fields as keys.

### Smaller lifecycle and quota gaps - Severity: Nit
* **Reviewer Lens:** `egm-design`
* **Affected Scope:** Lines 338-344, 477-483, 644-648, 693-694
* **Discrepancy Description**: The spec leaves four gaps:
  * it does not say whether an `FGAStore` with `Retain` holds a finalizer so that its claim is released;
  * it does not say whether `skip-remote-cleanup` still releases the claim;
  * tenants can create stores on a shared server without limit;
  * the Kubernetes 1.33 minimum is not justified.
* **Rationale & Recommendation**: Specify how the claim is released on every deletion path. Document `ResourceQuota` limits for `fgastores`. Justify the 1.33 minimum, or lower it.

### O4 rejection rests on an unsourced claim - Severity: Nit
* **Reviewer Lens:** `egm-structural`, `egm-style`
* **Affected Scope:** Lines 1013-1018
* **Discrepancy Description**: The claim "reported as experimental (not verified)" has no source.
* **Rationale & Recommendation**: Link the OpenFGA documentation or issue that says so, or move the item to Open Questions.

### Probe prose renders as part of one sub-bullet - Severity: Nit
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** Lines 581-585
* **Discrepancy Description**: The sentence "The probe tuple uses a reserved type name..." describes the whole probe, but it is absorbed into the "Any other answer..." bullet.
* **Rationale & Recommendation**: Add a blank line before it and indent it to the level of the step body.

### Lead-in labels are formatted inconsistently - Severity: Nit
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** Lines 388, 390, 420, 423, 555, 565
* **Discrepancy Description**: The same labels are written in different ways: "**Reconcile.**" versus "**Reconcile:**", and plain "CEL:" versus bold "**CEL:**".
* **Rationale & Recommendation**: Pick one form and use it everywhere.

### YAML examples follow different skeletons - Severity: Nit
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** Lines 368-384, 406-418, 488-503, 532-553, 624-634
* **Discrepancy Description**: The `FGAServer` example has no `status` block, and the `FGAStoreClaim` example alone includes `apiVersion`, `kind` and `metadata`.
* **Rationale & Recommendation**: Use one skeleton for every kind, and add a status stub to the server kinds.

### Alternative IDs are numbered unevenly - Severity: Nit
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** Lines 971, 980, 993
* **Discrepancy Description**: O2b and O2c are not variants of O2, but their IDs suggest they are.
* **Rationale & Recommendation**: Renumber them in sequence, O1-O6.

### Heading capitalisation is inconsistent - Severity: Nit
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** Lines 129, 307, 642, compared with 177, 264, 1022
* **Discrepancy Description**: Some headings use sentence case and others use title case.
* **Rationale & Recommendation**: Normalise all headings to one style.

### Lines break the wrap width - Severity: Nit
* **Reviewer Lens:** `egm-structural`, `egm-style`
* **Affected Scope:** Lines 88, 332, 479
* **Discrepancy Description**: These lines run past the wrap width the rest of the document keeps.
* **Rationale & Recommendation**: Re-wrap them.

### Horizontal rules are used unevenly - Severity: Nit
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** Lines 7, 1020, 1038, 1058
* **Discrepancy Description**: Rules appear only around the last sections, not between the other H2s.
* **Rationale & Recommendation**: Use them between every section, or remove them.

### The architecture heading differs from the standard's name - Severity: Nit
* **Reviewer Lens:** `egm-structural`
* **Affected Scope:** Line 264
* **Discrepancy Description**: "Technical Plan (Architecture)" does not match the standard's name, "Proposed Architecture".
* **Rationale & Recommendation**: Rename it, or accept the difference as harmless.

### "Milliseconds wide" is an unmeasured figure - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 823-824
* **Discrepancy Description**: The spec gives a duration that was never measured.
* **Rationale & Recommendation**: Describe the window by the events that bound it: "between one `CreateStore` response and one status update".

### Inconsistent unit for the write limit - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 95, 159, 562, 694-695, 1029
* **Discrepancy Description**: The same limit is described as "tuples", "distinct tuple keys", "operations" and `max-tuples-per-write`.
* **Rationale & Recommendation**: Pick one term, such as "tuple keys per `Write` (writes plus deletes)", and use it everywhere.

### Awkward or filler phrasing - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 12, 38-39, 998-1000
* **Discrepancy Description**: "Creates and keeps correct" is awkward. "Four concrete failures" contains filler. "Almost every" and "almost never" are vague.
* **Rationale & Recommendation**: Use "creates and reconciles" and "four failures". Replace the "almost" phrases with the actual condition.

### Precision gaps - Severity: Nit
* **Reviewer Lens:** `egm-style`
* **Affected Scope:** Lines 14, 505-506
* **Discrepancy Description**: "A few dozen bootstrap tuples" does not match the 50-per-set cap. "Well under the etcd object limit" does not give the limit.
* **Rationale & Recommendation**: Write "up to 50 tuples per `FGATupleSet`". Give the limit: 1.5 MiB by default.
