# Comprehension Report

**Target:** `docs/designs/fga-topology-operator.md` (FeatureRange 1-1059, DetailedRange 1060-1637)
**Reviewer:** `egm-comprehension` (completed). The reviewer read the document alone, with no context files.
**Severity breakdown:** 0 Blocker, 2 Major, 6 Nit

## What this proposes

The document proposes a single Kubernetes operator, run once per cluster, that sets up and maintains what a backend needs on an OpenFGA server that already exists: a store, exact authorization model versions, and up to 50 bootstrap tuples per set. Teams declare this state in Git as six custom resource kinds:

- **`FGAServer` / `ClusterFGAServer`:** connection details for a server.
- **`FGAStore`:** owns one store.
- **`FGAModel`:** one immutable model version.
- **`FGATupleSet`:** a set of bootstrap tuples.
- **`FGAStoreClaim`:** a cluster-scoped lock so that only one namespace can own a store.

The operator re-checks everything on a timer (every 5 minutes by default) and fixes drift. It never creates a second store; a new store ID must be copied into `spec.storeId` once and committed. Each model version publishes its own ConfigMap with `FGA_API_URL`, `FGA_STORE_ID` and `FGA_MODEL_ID`, so old and new pods each keep their own model during a rolling update. It reports standard readiness conditions so Flux, Argo CD or `kubectl wait` can hold the backend until the CRs are ready.

Deletion is safe by default (`Retain`). `Delete` is refused at admission on stores the operator cannot prove it created. The operator tracks which tuples it wrote (`owned`) and which were already on the server (`observed`), and never deletes observed ones. It puts a finalizer on credential Secrets so cleanup still works when a whole namespace is deleted at once. Before the first tuple write on a server, it checks that the server is v1.10 or later.

## How the existing system works, per this document

There is no operator today; this is a new build. Each backend's store, model and admin tuples are created by hand or by Helm hook Jobs running `curl` or the `fga` CLI. These run once, report no status, can create a duplicate empty store after a re-run, and often have the backend read "the latest model", so a model write reaches old pods too.

The DetailedRange (lines 1060-1637) turns the design into a Kubebuilder v4 Go repository:

- **API types:** one file per kind.
- **Reconcilers:** one per kind; `FGAStoreClaim` has none.
- **Internal packages:** an OpenFGA client interface (go-sdk behind it, plus an in-memory fake), and separate packages for model compilation and hashing, tuple planning, claims, kstatus condition helpers, and ConfigMap publishing.
- **Manifests:** generated CRDs and RBAC, a default-installed admission policy that guards `Delete`, and a Helm chart checked against `config/` in CI.
- **Tests:** envtest per condition reason, and end-to-end tests on kind against OpenFGA v1.10.x and v1.9.5.
- **Docs:** README, consumer, security and operations guides, and a generated API reference.

## Findings

### C1. CUJ 3 rebuild path is unclear for tenants on a `ClusterFGAServer` - Severity: Major
- **Where:** CUJ 3 (lines 220-221), the claim rules (lines 470-474) and `FGAStoreClaim` (lines 636-640).
- **Gap:** CUJ 3 says that after a cluster rebuild "`FGAStore` adopts the pinned ID and re-creates its `FGAStoreClaim`".
  - Under step 3 (lines 429-430), a pinned ID with an empty status counts as an adoption (`createdByOperator` false).
  - Line 473 says "A claim is never created for an adoption on a `ClusterFGAServer`".
  - Claims are cluster-scoped objects created by the operator, so they are lost with the cluster unless the admin keeps the reservations in Git.
- **Why it matters:** CUJ 3 is only consistent if it assumes a namespaced `FGAServer`, as in CUJ 1, and it never says so. A reader cannot tell what a rebuild looks like for a tenant on a `ClusterFGAServer`. It may stay at `AdoptionNotAllowed` until the admin re-creates the reservations, which would contradict G2 ("re-syncing Git reaches the same store ID"). The CUJ or the operations guide (item 57) should name the server kind and state the admin step, if there is one.

### C2. Warning-type conditions and their effect on `Ready` are undefined - Severity: Major
- **Where:** `StoreIdNotPinned` (line 440), `DeletePolicyIgnored` (line 443), `TupleOwnershipConflict` (lines 589-590), `LedgerRebuilt` (line 595), and the condition types (lines 1161-1163).
- **Gap:** These four are listed as condition types next to `Ready`.
  - Two are described as "Warning", but Kubernetes conditions have no severity. Only Events have a Warning type, so it is unclear what "Warning" means here.
  - Only `StoreIdNotPinned` says it "does not affect `Ready`".
  - For `TupleOwnershipConflict` the document never says whether the set can still reach `Ready=True` while it skips tuples it declared.
- **Why it matters:** G3 makes `Ready` the contract that consumers wait on. A reader cannot tell whether a tuple set that silently skips some of its declared admin tuples counts as converged, and that decides whether `shop-app` gets applied.

### C3. "Ledger" is never defined - Severity: Nit
- **Where:** lines 595, 925, 932, 1433, 1613.
- **Gap:** The term appears in a condition name (`LedgerRebuilt`), in alternatives T1 and T2, and in test names, but is never defined. A reader can infer that it means the `status.owned` and `status.observed` lists.
- **Why it matters:** A one-line definition next to the `FGATupleSet` status block (lines 550-551) would remove the guesswork.

### C4. Secret-name index is referenced but not listed - Severity: Nit
- **Where:** item 20 (line 1266) against item 19 (lines 1253-1257), and item 24a (line 1310).
- **Gap:** The server reconciler watches Secrets "through a map function on the index of secret names". `indexes.go` lists no index on secret names.
- **Why it matters:** An implementer reading the plan cannot find where that index is defined or what it indexes.

### C5. `internal/tuples` is missing from the architecture's package list - Severity: Nit
- **Where:** the Components package list (lines 293-305) against items 23 and 36 (lines 1289, 1427).
- **Gap:** `internal/tuples` holds the core tuple logic (overlap, classification, write building), but it is missing from the architecture's package list.
- **Why it matters:** The architecture section is the reader's map of the codebase, and this package appears only in the implementation plan.

### C6. Reasons `Succeeded` and `Progressing` are unexplained - Severity: Nit
- **Where:** reason constants (line 1169).
- **Gap:** These reasons appear only in the constants list. The FeatureRange never says which condition carries them or when they are set.
- **Why it matters:** Item 26 requires one test per listed reason, so the reader needs their meaning.

### C7. `conditionHash` input is undefined - Severity: Nit
- **Where:** `conditionHash` (line 550) and `ConditionHash(c)` (line 1433).
- **Gap:** The document never says what is hashed: the condition name, its context, or both, and in what form.
- **Why it matters:** Step 7 (lines 610-612) detects condition changes by comparing this hash. A reader cannot tell whether a change to only the `context` counts as a condition change.

### C8. External terms named without a link or gloss - Severity: Nit
- **Where:** kstatus (lines 69, 302, 1453), Velero (line 934) and `crd-ref-docs` (line 1104).
- **Gap:** These are named without a link or a one-line gloss. kstatus matters most: G3 relies on "kstatus-compliant" semantics (for example, how `Reconciling` and `Stalled` are read by Flux and Argo CD).
- **Why it matters:** A link to the kstatus conventions would make the readiness contract self-contained.

## Reviewer's closing note

The rest of the document reads clearly on its own. Project terms (claim, adoption, effective `Delete`, server key, the version probe, remote-cleanup finalizer) are defined where they are first used. The "Verified upstream behaviour" items (V1 to V5) back the non-obvious OpenFGA facts the design relies on.
