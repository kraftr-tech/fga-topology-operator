# Consolidated Review Report: FGA Topology Operator

**Target:** `docs/designs/fga-topology-operator.md` (1,637 lines)
**Mode:** Consolidated report, all rubrics, run without stopping
**Split:** FeatureRange 1-1059, DetailedRange 1060-1637 (boundary: `## Detailed Implementation Plan`)
**GoldfishContext:** none. The repository holds only this document, so no code exists to check the plan against.

## Stage reports

| Stage | Reviewers | Status | Blocker | Major | Nit | Report |
| --- | --- | --- | --- | --- | --- | --- |
| 5 Initial Zoom Out | zoom-out, inventive-catalyst | all completed | 0 | 9 | 5 | `zoom_out_report.md` |
| 6 Comprehension | comprehension | completed | 0 | 2 | 6 | `comprehension_report.md` |
| 7 Critic | design, structural, style | all completed | 0 | 20 | 17 | `critic_report.md` |
| 8 Intermediate Zoom Out | zoom-out | completed | 0 | 6 | 5 | `intermediate_zoom_out_report.md` |
| 9 Implementation Readiness | implementation-readiness, codebase-details, style | all completed | 3 | 19 | 9 | `implementation_readiness_report.md` |
| **Raw total** | | | **3** | **56** | **42** | 101 findings |

The 101 raw findings consolidate into **28 action items**: 3 Blockers, 20 Major, 5 Nit groups.

Note: the critic report's header says 18 Nits, but it lists 17. This report uses the 17 that are listed.

## Bottom line

1. **The plan is not ready to implement.** Stage 9 found three Blockers in the implementation plan:
   - the Secret access model contradicts itself;
   - the RBAC rules are missing verbs the code needs;
   - ConfigMap conflict detection cannot see the ConfigMaps it is meant to protect.
2. **The design carries scope the Problem statement does not ask for.** Stages 5 and 8 independently trace about half of all Major findings to four features:
   - `deletionPolicy: Delete`;
   - shared-server tenancy (`ClusterFGAServer` and `FGAStoreClaim`);
   - the server version probe;
   - conditional bootstrap tuples.

   Each of these also produces its own follow-on findings: security holes, races, unverified upstream behaviour and extra RBAC.
3. **Decide the five scope questions (A4-A8) before fixing anything else.** Many other items shrink or disappear depending on the answers. The Traceability Matrix shows which.
4. **The document says "Status: Approved" and "Open Questions: None".** Both claims are false while the items below remain open.

## Stress-test of the reviewers' recommendations

The reviewers lean toward cutting scope. That direction has costs they understate.

- **Cutting `Delete` (A4) moves the cost onto someone else.** If preview or ephemeral environments exist, each one leaves a store on the server, and someone has to clean those up by hand or with a script. The reviewers' case rests on the Problem section not mentioning previews. If the author knows previews are planned, the right fix is to add that need to the Problem section and keep `Delete` in a cheaper form (I2's cleanup record, or F2's "only when credentials live outside the tenant namespace"). It is not to drop the feature.
- **The claim mechanism (A5) protects less than it appears to.** This point strengthens Z2. OpenFGA preshared keys and client credentials apply to the whole server, not to one store. Any namespace that holds working credentials can read and write any store on that server, with or without a claim. Claims only control what this operator does, not what a tenant with the same credentials can do with `curl`. The document already says store-scoped access control is unverified (O4). Unless that is verified and used, the claims add a lock protocol without real isolation. The document should say so in the Security model, whichever way A5 goes.
- **Dropping the owned/observed split (A7, from F4) moves risk to a different failure.** Today, a runtime tuple that happens to equal a declared bootstrap tuple survives when the line is removed from Git. Under F4 it is deleted. For an authorization system, deleting is the safer direction for security, because a right is removed rather than kept. It is the riskier direction for availability, because an application could lose a right it granted itself. F4 is defensible, but it reverses G6, and that must be a stated decision, not a side effect.
- **Dropping the probe (A6) has a visible side effect.** On a server older than v1.10, a tuple set first reports `Ready=True`, then on the next reconcile flips to `Stalled`. Anything that waited on `Ready` (G3) will already have proceeded. Nothing is corrupted, but CUJ 1 then shows a backend that starts, then its bootstrap state is reported broken. The relaxed G8 wording should say this.
- **Scope cuts do not remove the Stage 9 Blockers.**
  - With `Retain` only, the Secret finalizer goes away, but the server still has to notice Secret rotation. So B1 still needs a decision on the Secret watch, in a smaller form.
  - B2 (RBAC verbs) and B3 (ConfigMap conflict detection) do not depend on scope at all.
- **Some reviewer claims are unverified, so check them before acting on them:**
  - go-sdk ignores `Credentials` when `HTTPClient` is set (R8);
  - controller-gen rejects generic types (R7);
  - Kubebuilder has a usable Helm plugin (Z6, R20);
  - which files a given Kubebuilder v4 release generates (R5).

  If any of these is wrong, the matching recommendation changes. All four can be checked in under an hour against pinned versions.

## Action items

Priority: 🔴 Blocker (must fix before implementation), 🟡 Major (fix before calling the design approved), 🟢 Nit.
IDs in brackets refer to the Traceability Matrix.

### 🔴 Blockers

**A1. Make the Secret access model consistent.** `[R1, R11, R13, C4]`
- **The conflict:** item 20 watches Secrets, while the Security model and item 41 grant only `get`/`patch`, and item 18 takes Secrets out of the cache.
- **Decide:**
  - either no watch, with rotation detected by resync plus `resourceVersion` reads through `APIReader`;
  - or a metadata-only watch with `list`/`watch` granted and stated in the Security model.
- **Also:**
  - define the named index that items 20 and 24a rely on;
  - key the client cache on every referenced Secret, both credentials and CA.
- **Scope link:** if A4 keeps `Delete`, also define finalizer removal when a server switches Secrets or is deleted, and use an optimistic-lock patch.

**A2. List the complete operator RBAC.** `[R2]`
- **Missing verbs:**
  - ConfigMaps need `patch` (for server-side apply) and `get`/`list`/`watch`;
  - the custom resources need `update`/`patch` for finalizers;
  - `FGAStoreClaim` needs `get`/`list`/`watch`.
- **Also:** write one `+kubebuilder:rbac` marker per line in item 41, and mirror them in the Security model.
- **Why it is a Blocker:** envtest does not enforce RBAC, so this would surface only in e2e or in production.

**A3. Make ConfigMap publishing see conflicts.** `[R3, K8, F10, Z9]`
- Before the first apply, do an uncached `APIReader` GET.
- Map each outcome:
  - not found → create;
  - ours → apply;
  - someone else's → `ConfigMapConflict`.
- Never force-apply onto an unlabeled ConfigMap.
- State the field manager.
- Drop the store-level ConfigMap (Z9) so there is only one publisher to fix.

### 🟡 Major: scope decisions (decide first)

**A4. Keep or drop `deletionPolicy: Delete` in v1.** `[Z1, I2, F2, K9, K24, K29, R11, R12, F11]`
- **If dropped (`Retain` only):**
  - every finalizer goes, along with the dependency waits, `status.storeRef`, the skip annotation, the default admission policy, `createdByOperator`, `DeletePolicyIgnored` and the CUJ 3 dead end;
  - so does the cluster-wide Secret `patch` permission.
- **If kept:**
  - add the preview-environment need to the Problem section;
  - build it with a cleanup record and credentials copied into the operator namespace (I2), or allow it only for stores whose credentials live outside the tenant namespace (F2);
  - add an admission policy that limits the operator's Secret updates to `metadata.finalizers` (K9);
  - define how the claim is released on every deletion path (K24);
  - list every watch the deletion chain needs (R12).

**A5. Keep or drop shared-server tenancy (`ClusterFGAServer`, `FGAStoreClaim`).** `[Z2, I4, C1, K10, K18, K24, R17, R25]`
- **If dropped:**
  - keep a namespace-local check against two `FGAStore` objects using the same store ID;
  - G3's "every kind" claim (K18) and the CUJ 3 ambiguity (C1) go away.
- **If kept:**
  - say that `openfga-edit` grants no `*/status` access;
  - treat a `status.storeId` not backed by a claim as an adoption (K10);
  - spell out CUJ 3 for `ClusterFGAServer` tenants (C1);
  - read claims through `APIReader` after `AlreadyExists` (R17);
  - document `ResourceQuota` for `fgastores`;
  - remove the scaffolded status from `FGAStoreClaim` (R25).
- **Either way:** state in the Security model that server credentials are not store-scoped (see the stress-test).

**A6. Keep the version probe, or adopt Alternative O1.** `[Z3, I5, F3, K6, K21, R8 (probe part), R13 (probe cache)]`
- **If O1:**
  - relax G8;
  - map duplicate and missing-delete errors by error code to `UnsupportedServerVersion`;
  - drop the raw request, the probe tuple, the cache and the v1.9.5 e2e job;
  - document the Ready-then-Stalled behaviour.
- **If the probe is kept:**
  - verify V6 against v1.9.5 and v1.10.0;
  - classify errors by code;
  - add `ProbeInconclusive` as a Stalled reason;
  - re-probe on a duplicate-write error;
  - run the probe before creating the store and models;
  - add a contract test.

**A7. Decide tuple ownership and how revocation works.** `[I1, F4, K11, C3, Z4, K22, F6]`
- **Revocation:** pick one approach.
  - Option (a), from F4: drop `observed` and treat every declared tuple as owned. Restate G6 and accept the reversal described in the stress-test.
  - Option (b), from I1: keep the split and add an explicit `spec.revoke` list, plus a persistent condition while removed observed tuples remain.
- **Overlap between sets:** in either case, replace the oldest-set-wins election with "skip the delete if another set on the store still declares the tuple" (Z4).

**A8. Keep or drop conditional bootstrap tuples.** `[F5, K12, C7, R14 (condition hash part)]`
- **If dropped:** list conditions under Future Improvements.
- **If kept:**
  - check that the condition name exists in the compiled model before the delete;
  - document that changing a condition is not atomic;
  - define `ConditionHash` as SHA-256 over the name plus canonically serialised context;
  - define the behaviour when the server holds the same tuple with a different condition.

### 🟡 Major: design fixes needed whatever the scope

**A9. Bound tenant-caused stalls and leaks.** `[I3, F7, K13]`
- Set a per-request timeout on the shared HTTP client.
- Set `MaxConcurrentReconciles` above 1.
- Truncate and clean server messages before copying them into conditions.
- Breakers and allowlists can wait until there is evidence they are needed.

**A10. Make model identity stable.** `[K7, F8, R14 (schema_version part)]`
- Once `status.modelId` is set and the model still exists on the server, never change it.
- Use the hash only to look the model up again after status is lost.
- Fill in `schema_version` (`"1.1"`) before hashing JSON input.

**A11. Define condition semantics and kstatus behaviour.** `[C2, C6, F6, R15, R19]`
- State which condition types affect `Ready` (ideally: none other than `Ready` itself).
- Explain `Succeeded` and `Progressing`.
- Add the missing reasons (`ServerNotFound`, `ServerNotReady`, `ServerUnreachable`), the Event reason constants and the second finalizer constant.
- Wire an event recorder.
- State that a transport error after convergence leaves `Reconciling=False`, so Flux and Argo do not block dependents.

**A12. Evaluate the community operators (A5 alternative).** `[Z5, K2]`
- Spend a time-boxed audit against G1-G6.
- Link each repository and record the result.
- Or move the audit to Open Questions with an owner.

**A13. Generate the Helm chart, or finish the hand-written one.** `[Z6, R20, R21]`
- Prefer Kubebuilder's Helm plugin, after verifying it.
- If the chart stays hand-written:
  - add the metrics-auth RBAC;
  - use `--include-crds` in the sync check;
  - document how CRDs are upgraded;
  - include the admission policy in the check.

**A14. Make "Status" and "Open Questions" truthful.** `[Z7, K4, K25, R6 (flux decision), R7]`
- Resolve or list each open item:
  - `fluxcd/pkg/runtime` versus local code;
  - generics versus two concrete structs (prefer two structs);
  - store `created_at`;
  - modular models;
  - O4's experimental claim.
- Change "Approved" until the Blockers are closed.

**A15. Add a Risks & Mitigations section.** `[K1, F1]`
- Write it after A4-A8, so it covers only the risks that remain.
- Give each risk its category, impact, mitigation and residual risk.
- State the scale limits that were tested.

**A16. Give every rejected alternative a reason.** `[K3, F11]`
- C3, M1, T1, T2 and A4 need a one-line reason that names the deciding con.
- T1 and T2 must address revocation (A7).
- C1-C4 may become moot under A5.

**A17. Back up the evidence claims.** `[K15, K16, K17, K19, K20]`
- Link the upstream sources and collect them in Additional Resources.
- Mark `docs/operations.md` as to be written.
- Rename the "Verified" heading to say it was checked by reading source.
- Change V5 to "expected to", and name the test that will confirm it.
- Replace "silently loses" with a precise statement.
- Show the load arithmetic (N/300 requests per second).
- Narrow the downgrade claim to what will be tested.

**A18. Fix internal contradictions in the structure.** `[K5, K14, K18]`
- Correct the reconciler count, once A5 is decided.
- Promote Additional Resources and Future Improvements to H2.
- Qualify G3 if `FGAStoreClaim` stays.

### 🟡 Major: implementation plan

**A19. Split the plan into phases with checkpoints.** `[R4]`
- Each phase should end on a passing `make` target, for example: scaffold and types → client → domain packages → controllers → guards → Helm → e2e.

**A20. Match the plan to the real Kubebuilder layout, and pin everything.** `[R5, R6, R26]`
- Pin the Kubebuilder release.
- Give the exact `create api` command for each kind.
- List every generated file to delete, rename or modify.
- Pin every Go module and tool, including go-sdk, `openfga/language` and `openfga/api`, because they determine the golden hashes.
- Pin the OpenFGA image, its chart and the kind node image.

**A21. Specify the OpenFGA client layer so it compiles and can be tested.** `[R8, R9, R10, R13]`
- **Transport and auth:**
  - build the chain explicitly: CA transport → auth round-tripper or `clientcredentials` → `HTTPClient` with `Credentials` unset;
  - add a test that the token request uses the custom CA.
- **Interface and types:**
  - give the `Client` interface valid Go signatures;
  - define `Store`, `Tuple` and `TupleKey`, and name the package that owns each;
  - use the same method names as the design.
- **Testability:**
  - add a `ClientFactory` interface so the fake can be injected;
  - give the fake an API that is per endpoint and protected by a mutex;
  - add a shared `ResolveServer` helper.

**A22. Fill the test gaps.** `[R16, R18, F9, K23, R22]`
- Add `api/v1alpha1/validation_test.go`, with one accept and one reject case per CEL or schema rule.
- Add a coverage gate.
- Replace the pairwise CEL uniqueness rule with `+listType=map` keys, plus `maxLength`.
- Turn the run-on test sentence into a bulleted list.

**A23. Wire the remaining watches, or state the requeue timings.** `[R12, R11]`
- Most of this disappears if A4 chooses `Retain` only.
- Otherwise, list every `Watches(...)` call with its predicate and map function.

### 🟢 Nits

**N1. Clarity gaps from the comprehension test.** `[C3, C5, C8]`
- Define "ledger".
- Add `internal/tuples` to the Components package list.
- Link kstatus, Velero and crd-ref-docs.

**N2. Trim code-level detail from the FeatureRange.** `[Z8]`
- Move signatures, regexes and naming formats into the plan or the API reference.

**N3. Formatting consistency in the FeatureRange.** `[K26, K27, K28, K30, K31, K32, K33]`
- Probe prose indentation, lead-in labels, YAML skeletons, heading case, line wrap, horizontal rules and the architecture heading name.

**N4. Wording precision.** `[K34, K35, K36, K37]`
- "Milliseconds wide", the unit used for the write limit, filler phrases, "a few dozen", and the etcd limit (1.5 MiB).

**N5. Implementation plan nits.** `[R23, R24, R27, R28, R29, R30, R31]`
- Release versioning; the metric label, resync mechanism and admission CEL; the 404 on `modelId`; glob file lists; item numbering (24a, 45a); nested code spans; cryptic code comments; and the tooling signature line.

## Recommended order

1. Decide A4-A8 (scope). These are the user's decisions; the reviewers can only advise.
2. Verify the four unverified upstream claims listed in the stress-test.
3. Fix A1-A3 (Blockers) in their scoped-down form.
4. Apply A9-A18 to the FeatureRange, then write A15 (Risks).
5. Restructure the plan (A19-A23), then the Nits.
6. Re-run Stage 9 (one re-audit allowed) before changing the Status to Approved.

## Traceability Matrix

ID key:
- **Z, I:** Stage 5 (`zoom_out_report.md`).
- **C:** Stage 6 (`comprehension_report.md`).
- **K1-K37:** Stage 7 (`critic_report.md`), numbered in report order.
- **F:** Stage 8 (`intermediate_zoom_out_report.md`).
- **R1-R31:** Stage 9 (`implementation_readiness_report.md`), numbered as in that report.

| Raw ID | Stage | Raw severity | Short title | Action item |
| --- | --- | --- | --- | --- |
| Z1 | 5 | Major | Delete-policy machinery not justified | A4 |
| Z2 | 5 | Major | Multi-tenant isolation speculative | A5 |
| Z3 | 5 | Major | Version probe works around a loud failure | A6 |
| Z4 | 5 | Major | Overlap owner election | A7 |
| Z5 | 5 | Major | Community operators not evaluated | A12 |
| Z6 | 5 | Major | Hand-written Helm chart plus sync script | A13 |
| Z7 | 5 | Nit | "Open Questions: None" | A14 |
| Z8 | 5 | Nit | Code-level detail | N2 |
| Z9 | 5 | Nit | Store-level ConfigMap duplicates model ConfigMap | A3 |
| I1 | 5 | Major | Removal from Git does not revoke observed tuples | A7 |
| I2 | 5 | Major | Teardown: hang or leak; cluster Secret `patch` | A4 |
| I3 | 5 | Major | One unreachable server stalls everyone | A9 |
| I4 | 5 | Nit | Claim could restore store identity | A5 |
| I5 | 5 | Nit | Probe verdict cached; relies on error text | A6 |
| C1 | 6 | Major | CUJ 3 unclear for `ClusterFGAServer` tenants | A5 |
| C2 | 6 | Major | Warning conditions vs `Ready` undefined | A11 |
| C3 | 6 | Nit | "Ledger" undefined | A7, N1 |
| C4 | 6 | Nit | Secret-name index missing | A1 |
| C5 | 6 | Nit | `internal/tuples` missing from Components | N1 |
| C6 | 6 | Nit | `Succeeded`/`Progressing` unexplained | A11 |
| C7 | 6 | Nit | `conditionHash` input undefined | A8 |
| C8 | 6 | Nit | kstatus, Velero, crd-ref-docs unlinked | N1 |
| K1 | 7 | Major | No Risks & Mitigations section | A15 |
| K2 | 7 | Major | A5 excluded, not evaluated | A12 |
| K3 | 7 | Major | Rejections without rationale | A16 |
| K4 | 7 | Major | Open Questions / Approved contradict body | A14 |
| K5 | 7 | Major | Reconciler count wrong | A18 |
| K6 | 7 | Major | Probe rests on unverified order and error text | A6 |
| K7 | 7 | Major | Model hash breaks G4/G2 | A10 |
| K8 | 7 | Major | ConfigMap conflict blind under filtered cache | A3 |
| K9 | 7 | Major | Cluster-wide Secret `patch` | A4 |
| K10 | 7 | Major | Security decisions trust `status` | A5 |
| K11 | 7 | Major | Revocation fails after `LedgerRebuilt` | A7 |
| K12 | 7 | Major | Condition change not atomic | A8 |
| K13 | 7 | Major | Tenant endpoints stall operator / SSRF via status | A9 |
| K14 | 7 | Major | Additional Resources / Future Improvements nested in NFR | A18 |
| K15 | 7 | Major | Missing links, dangling `docs/operations.md` | A17 |
| K16 | 7 | Major | "Verified" overclaims evidence | A17 |
| K17 | 7 | Major | "Silently loses" overstated | A17 |
| K18 | 7 | Major | G3 contradicts `FGAStoreClaim` exception | A5, A18 |
| K19 | 7 | Major | Load estimate without numbers | A17 |
| K20 | 7 | Major | Downgrade claim untested | A17 |
| K21 | 7 | Nit | Store and models created before probe | A6 |
| K22 | 7 | Nit | Overlap check misses sets with no status | A7 |
| K23 | 7 | Nit | CEL cost of uniqueness rule | A22 |
| K24 | 7 | Nit | Lifecycle and quota gaps, 1.33 floor | A4, A5 |
| K25 | 7 | Nit | O4 unsourced | A14 |
| K26 | 7 | Nit | Probe prose inside a sub-bullet | N3 |
| K27 | 7 | Nit | Lead-in labels inconsistent | N3 |
| K28 | 7 | Nit | YAML skeletons inconsistent | N3 |
| K29 | 7 | Nit | Alternative IDs O2b/O2c | A4 |
| K30 | 7 | Nit | Heading capitalisation | N3 |
| K31 | 7 | Nit | Wrap width | N3 |
| K32 | 7 | Nit | Horizontal rules | N3 |
| K33 | 7 | Nit | Architecture heading name | N3 |
| K34 | 7 | Nit | "Milliseconds wide" | N4 |
| K35 | 7 | Nit | Write-limit unit | N4 |
| K36 | 7 | Nit | Filler phrasing | N4 |
| K37 | 7 | Nit | Precision gaps | N4 |
| F1 | 8 | Major | Settle scope first | A4-A8, A15 |
| F2 | 8 | Major | `Retain`-only + no shared servers = no finalizers | A4 |
| F3 | 8 | Major | Adopt O1 | A6 |
| F4 | 8 | Major | Remove owned/observed split | A7 |
| F5 | 8 | Major | Drop conditional tuples | A8 |
| F6 | 8 | Nit | Which conditions affect `Ready` | A7, A11 |
| F7 | 8 | Major | Cheap stall defaults | A9 |
| F8 | 8 | Nit | No source-level hash needed | A10 |
| F9 | 8 | Nit | Use list-map keys | A22 |
| F10 | 8 | Nit | Keep ConfigMap conflict fix | A3 |
| F11 | 8 | Nit | Follow-ups after the cut | A4, A16 |
| R1 | 9 | Blocker | Secret watch contradicts RBAC and cache | A1 |
| R2 | 9 | Blocker | RBAC missing verbs | A2 |
| R3 | 9 | Blocker | ConfigMap conflicts undetectable | A3 |
| R4 | 9 | Major | No phases | A19 |
| R5 | 9 | Major | File list vs Kubebuilder output | A20 |
| R6 | 9 | Major | Dependencies unpinned; flux decision open | A14, A20 |
| R7 | 9 | Major | Generics vs two structs open | A14 |
| R8 | 9 | Major | Auth transport, CA, raw calls unspecified | A21, A6 |
| R9 | 9 | Major | `Client` interface not valid Go | A21 |
| R10 | 9 | Major | Fake cannot be injected | A21 |
| R11 | 9 | Major | Secret finalizer lifecycle and race | A1, A4, A23 |
| R12 | 9 | Major | Missing deletion-chain watches | A4, A23 |
| R13 | 9 | Major | No server-resolution helper; incomplete cache key | A1, A6, A21 |
| R14 | 9 | Major | Hash and canonicalisation undefined | A8, A10 |
| R15 | 9 | Major | Missing reason, event and finalizer constants | A11 |
| R16 | 9 | Major | No CEL tests; coverage not enforced | A22 |
| R17 | 9 | Major | Stale claim read after `AlreadyExists` | A5 |
| R18 | 9 | Major | CEL uniqueness cost | A22 |
| R19 | 9 | Major | kstatus `Reconciling` vs outage | A11 |
| R20 | 9 | Major | Helm metrics-auth RBAC; generator | A13 |
| R21 | 9 | Major | Helm CRD handling | A13 |
| R22 | 9 | Major | Run-on test list | A22 |
| R23 | 9 | Nit | Release versioning | N5 |
| R24 | 9 | Nit | Smaller behavioural gaps | N5 |
| R25 | 9 | Nit | `FGAStoreClaim` scaffolding | A5 |
| R26 | 9 | Nit | Test environment versions unpinned | A20 |
| R27 | 9 | Nit | Hand-written globs | N5 |
| R28 | 9 | Nit | Numbering and cross-references | N5 |
| R29 | 9 | Nit | Markdown defects | N5 |
| R30 | 9 | Nit | Wording clarity | N5 |
| R31 | 9 | Nit | Tooling signature | N5 |
