# Goldfish Annotated Review Report

**Status:** resolved (auto accept, 13 edits applied)

**Target:** `docs/designs/fga-topology-operator.md` (Blockers only: Technical Plan lines 326-337, 345-357, 661-665; Detailed Implementation Plan items 11, 18, 20, 24a, 30, 39, 41, 49)
**Source findings:** `consolidated_review_report.md` A1-A3 (raw R1-R3, with R11, R13, C4, K8, F10).

**Scope note:**
- These fixes assume the design keeps its current scope: `Delete` policy, claims and `ClusterFGAServer` stay.
- If you later choose `Retain` only (A4), drop E2, E8 and the `secrets: patch` line from E3. The rest of these edits still apply.
- Z9 (drop the store-level ConfigMap) is a scope change, so it is not applied here.

## Prioritized Findings & AI Suggestions

### [Issue 1] [`implementation-readiness`, `codebase-details`, `style`] - Severity: Blocker
*   **Title:** The Secret watch contradicts the RBAC and cache design, and relies on an undefined index.
*   **Affected Scope:** [Lines 326-329](../../designs/fga-topology-operator.md#L326-L329) (Credentials), [345-357](../../designs/fga-topology-operator.md#L345-L357) (Credential Secret protection), items 11, 20, 24a, 30.
*   **Discrepancy Description:**
    - Item 20 watches Secrets. That needs `list`/`watch`, but the Security model grants only `get`/`patch`, and item 18 takes Secrets out of the cache.
    - The "index of secret names" (items 20 and 24a) is never defined.
    - The client cache key holds one Secret `resourceVersion`, but a server can reference two Secrets (credentials and CA).
    - The finalizer lifecycle has two gaps: removal when a server switches Secrets, and an unguarded merge patch.
*   **Rationale:** As written, the manager either fails on RBAC errors at runtime, or its RBAC grows wider than the Security model says.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** Option A from the report: no Secret watch at all.
    - **Why A:** the Security model's main promise is that the operator does not list or watch every Secret in the cluster (lines 326-327, 663). Option B would break that promise.
    - **What it costs:** rotation of a credential or CA is picked up on the next reconcile of an object that uses the server, at most `--resync-interval` (5 min by default) later. This lag is written into the document.
    - **Why it still works:** every reconcile already reads Secrets through `APIReader`, so the only change is that the cache key covers every referenced Secret.
    - **What A means for the finalizer:**
      - the server reconciler is triggered by the dependents (store and tuple set), not by Secrets;
      - the Secrets the operator has protected are recorded in `status.protectedSecrets`, so it can release one that is no longer referenced;
      - the patch is guarded by `resourceVersion`.
    - **C4:** this also resolves C4, because the undefined index is no longer needed.
*   ***Proposed Edit:***
    *   **E1. Location:** Technical Plan, lines 326-329 (Credentials bullet). **Change:** replace with:
        ```
        *   **Credentials.** Secrets are read through the uncached `APIReader` on
            every reconcile that needs a client. The operator neither caches nor
            watches Secrets, and has no `list` or `watch` permission on them.
            OpenFGA clients are cached per server object, keyed by its UID, its
            `generation` and the `resourceVersion` of every Secret it references
            (credentials and CA). A rotated Secret is therefore used from the next
            reconcile of any object on that server, at most one
            `--resync-interval` after the rotation.
        ```
    *   **E2. Location:** Technical Plan, lines 353-357 (from "The server reconciler computes the set" to the end of the bullet). **Change:** replace with:
        ```
            finalizer. The server reconciler computes the set: list the stores of
            the server (index `spec.serverRef`), then the tuple sets of those
            stores (index `status.storeRef`). It runs when the server changes and
            when a store or tuple set of that server changes its
            `deletionPolicy`, its `createdByOperator` or finishes its deletion
            (watches on `FGAStore` and `FGATupleSet`, not on Secrets). The Secrets
            that carry the finalizer are recorded in the server's
            `status.protectedSecrets`. A Secret that the server no longer
            references, or every Secret when the server itself is deleted, loses
            the finalizer. Each patch carries the Secret's `resourceVersion` and is
            retried on conflict, so a finalizer added at the same time by another
            controller is never dropped. A Secret deleted and re-created under the
            same name gets the finalizer back at the next resync. Cost: the
            operator needs `patch` on Secrets cluster-wide, and if the operator is
            down a deleted Secret stays `Terminating` until it returns or someone
            removes the finalizer by hand.
        ```
    *   **E7. Location:** item 20, last sentence (lines 1265-1266). **Change:** replace "Watches Secrets referenced by servers through a map function on the index of secret names (metadata-only watch)." with:
        ```
        Does not watch Secrets (see "Credentials" in the Technical Plan).
            Watches `FGAStore` (map function: the store's `spec.serverRef`) and
            `FGATupleSet` (map function: its `status.storeRef`, then that store's
            `spec.serverRef`), with a predicate on changes to `deletionPolicy`,
            `status.createdByOperator` and `deletionTimestamp`, so
            `SyncSecretFinalizers` (item 24a) runs when a dependent's effective
            `Delete` changes or its cleanup finishes. On server deletion, calls
            `ReleaseSecretFinalizers` before removing its own finalizer.
        ```
    *   **E8. Location:** item 24a, Proposed Changes (lines 1305-1310). **Change:** replace with:
        ```
        *   **Proposed Changes**: `SyncSecretFinalizers(ctx, server)`: compute
            whether any dependent has an effective `Delete`; compute the target
            set (the credential and CA Secrets currently referenced, or empty);
            add `openfga.kraftr.io/credentials-in-use` to each Secret of the set
            and remove it from each Secret in `status.protectedSecrets` that is
            no longer in the set; then write the set to
            `status.protectedSecrets`. `ReleaseSecretFinalizers(ctx, server)`
            removes it from every Secret in `status.protectedSecrets`. Each patch
            is a JSON merge patch on `metadata.finalizers` that includes
            `metadata.resourceVersion` (optimistic lock), retried on conflict;
            a `NotFound` Secret is skipped. Called only by the server reconciler
            (triggers in item 20).
        ```
    *   **E9. Location:** item 11, Proposed Changes (line 1178). **Change:** replace "`FGAServerStatus{ObservedGeneration, Conditions}`." with "`FGAServerStatus{ObservedGeneration, Conditions, ProtectedSecrets []NamespacedSecretRef}` (`ProtectedSecrets`: Secrets that currently carry the `credentials-in-use` finalizer, item 24a; shared by `ClusterFGAServer`)."
    *   **E10. Location:** item 30, Proposed Changes (lines 1380-1383). **Change:** replace "`Factory.For(serverUID, generation, secretResourceVersion, conn, creds) (Client, error)`" with "`Factory.For(serverUID, generation, secretVersions, conn, creds) (Client, error)`, where `secretVersions` is a SHA-256 over the sorted `namespace/name@resourceVersion` of every referenced Secret (credentials and CA)".
    *   **E11. Location:** item 10, line 1170-1171 (constants). **Change:** replace "finalizer `openfga.kraftr.io/finalizer`;" with "finalizers `openfga.kraftr.io/finalizer` and `openfga.kraftr.io/credentials-in-use`;".

### [Issue 2] [`codebase-details`, `implementation-readiness`] - Severity: Blocker
*   **Title:** Operator RBAC is missing verbs the plan needs.
*   **Affected Scope:** [Lines 661-665](../../designs/fga-topology-operator.md#L661-L665) (Operator RBAC), item 41 (lines 1469-1474), item 49.
*   **Discrepancy Description:**
    - Server-side apply is a PATCH, but ConfigMaps get no `patch`.
    - The cached ConfigMap reads and the "owned ConfigMaps" watches need `get`/`list`/`watch`.
    - Finalizers on the custom resources need `update`/`patch` on the main resource.
    - `FGAStoreClaim` is read through the cache, which needs `get`/`list`/`watch`.
    - envtest does not enforce RBAC, so this would surface only in e2e or production.
*   **Rationale:** The operator would fail on its first apply in a real cluster, while `make test` passes.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The fix lists every rule once, in the Technical Plan, as the single source for the markers. Each rule is derived from a call the design makes:
    - **ConfigMaps:** `Get` through the cache needs `get`, `list` and `watch`. Server-side apply needs `patch`. The `create` verb is kept for the create path, and `delete` covers removing `publishConnection`.
    - **Custom resources:** the reconcilers add and remove finalizers, which needs `update` and `patch` on the main resource.
    - **`/finalizers` subresource:** setting `blockOwnerDeletion` on a ConfigMap's `ownerReference` needs `update` on the owner's `/finalizers` subresource under the `OwnerReferencesPermissionEnforcement` admission plugin.
    - **Events:** `create` and `patch` on core `events`, because the recorder patches repeated events.

    The test is moved where RBAC is actually enforced: an e2e `kubectl auth can-i` table against the operator's service account. It also checks the negative cases, which protect the Security model: no `list`/`watch` on Secrets.
*   ***Proposed Edit:***
    *   **E3. Location:** Security model, lines 661-665 (Operator RBAC bullet). **Change:** replace with:
        ```
        *   **Operator RBAC.** One ClusterRole, generated from `+kubebuilder:rbac`
            markers (item 41), with exactly these rules:

            | API group | Resources | Verbs |
            | --- | --- | --- |
            | `openfga.kraftr.io` | `fgaservers`, `clusterfgaservers`, `fgastores`, `fgamodels`, `fgatuplesets` | get, list, watch, update, patch |
            | `openfga.kraftr.io` | the same five, `/status` | get, update, patch |
            | `openfga.kraftr.io` | the same five, `/finalizers` | update |
            | `openfga.kraftr.io` | `fgastoreclaims` | get, list, watch, create, update, patch, delete |
            | `""` | `configmaps` | get, list, watch, create, update, patch, delete |
            | `""` | `secrets` | get, patch |
            | `""` | `events` | create, patch |

            `update`/`patch` on the main resources add and remove finalizers;
            `/finalizers` lets the operator set `blockOwnerDeletion` on published
            ConfigMaps. Secrets have no `list` or `watch`, and `patch` is used
            only to add and remove the `credentials-in-use` finalizer (RBAC cannot
            enforce that restriction). Leader election uses a namespaced Role on
            `coordination.k8s.io/leases` in the operator's namespace.
        ```
    *   **E12. Location:** item 41, Proposed Changes (lines 1472-1474). **Change:** replace with:
        ```
        *   **Proposed Changes**: Generated from `+kubebuilder:rbac` markers, one
            marker per row of the "Operator RBAC" table in the Technical Plan,
            placed in `cmd/main.go` so that no rule depends on which controller
            file declares it. `make manifests` must reproduce that table exactly;
            item 49 checks it against a live cluster, because envtest does not
            enforce RBAC.
        ```
    *   **E13. Location:** item 49, end of Proposed Changes (after "reuses its ID." on line 1549). **Change:** append:
        ```
        RBAC check: a table of `kubectl auth can-i --as
            system:serviceaccount:<ns>:<sa>` cases, one per row of the "Operator
            RBAC" table, plus the negative cases `list secrets` and
            `watch secrets` (must be `no`); and the operator log must contain no
            `forbidden` error after CUJ 1 to 6.
        ```

### [Issue 3] [`implementation-readiness`, `codebase-details`] - Severity: Blocker
*   **Title:** ConfigMap publishing cannot detect conflicts with unlabeled ConfigMaps.
*   **Affected Scope:** [Lines 330-337](../../designs/fga-topology-operator.md#L330-L337) (ConfigMap publication), item 18 (lines 1242-1243), item 39 (lines 1458-1460).
*   **Discrepancy Description:**
    - The cache only holds labeled ConfigMaps, so a cached `Get` of someone else's ConfigMap returns NotFound.
    - `Publish` then applies over that ConfigMap, or hits a field-manager conflict, instead of returning `ErrConflict`.
    - Deleting the CR could then garbage-collect the user's ConfigMap.
*   **Rationale:** The `ConfigMapConflict` rule in the design cannot work as specified.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The fix keeps the label-filtered cache, which limits memory to the operator's own objects. It confirms only cache misses with one uncached `APIReader` GET, which is cheap: one extra GET only when the ConfigMap is absent from the cache.
    - **Rule for forced applies:** a forced apply happens only when the existing object carries our controller `ownerReference` (same UID).
    - **Create path:** the first apply is not forced, so a ConfigMap created by someone else in the window between the GET and the apply produces an SSA conflict. That conflict is mapped to `ConfigMapConflict` rather than a takeover.
    - **Remaining edge case:** that racing ConfigMap holds exactly the same values. SSA would then take shared ownership and add our `ownerReference`. This is documented rather than prevented, because the window is one GET to one PATCH.
    - **Owner check:** the ownership test compares the owner's UID, not only the name, so a re-created CR with the same name does not inherit a ConfigMap from an older object.
*   ***Proposed Edit:***
    *   **E4. Location:** Technical Plan, lines 334-337 (from "The ConfigMap cache is restricted" to the end of the bullet). **Change:** replace with:
        ```
            `openfga.kraftr.io/managed-by: fga-topology-operator`. The ConfigMap
            cache is restricted to that label, so a cache miss does not prove the
            name is free: it is confirmed with one uncached `APIReader` GET.
            *   Not found: created with a non-forced apply. If another writer
                created it in between, the apply conflict is reported as
                `ConfigMapConflict` and retried.
            *   Found with a controller `ownerReference` to this CR (same UID):
                applied with `force: true`, so manual edits are overwritten.
            *   Found without it, labeled or not: not touched, `Ready=False`,
                reason `ConfigMapConflict`. Deleting the CR never deletes it.

            Residual case: a ConfigMap created by someone else between the GET and
            the first apply, with exactly the same keys and values, is shared
            rather than refused. A published ConfigMap is never emptied on error.
        ```
    *   **E5. Location:** item 18, lines 1242-1243. **Change:** replace "Cache options: Secrets excluded from the cache (`DisableFor`), ConfigMaps restricted to the `openfga.kraftr.io/managed-by` label." with "Cache options: Secrets excluded from the cache (`DisableFor`) and never watched; ConfigMaps restricted to the `openfga.kraftr.io/managed-by` label (a cache miss is confirmed through `APIReader`, item 39). The manager's `APIReader` is passed to every reconciler and to `internal/publish`."
    *   **E6. Location:** item 39, Proposed Changes (lines 1458-1460). **Change:** replace with:
        ```
        *   **Proposed Changes**: `Publish(ctx, c, apiReader, owner, name, data)
            error`: cached `Get`; on NotFound, `apiReader.Get`. NotFound in both:
            server-side apply, field manager `fga-topology-operator`, not forced;
            an SSA conflict returns `ErrConflict`. Found with a controller
            `ownerReference` whose UID is the owner's: server-side apply with
            `client.ForceOwnership`. Found otherwise: `ErrConflict`, no write.
            Tests (envtest): unlabeled ConfigMap with the same name → `ErrConflict`
            and the ConfigMap unchanged after the CR is deleted; labeled
            ConfigMap owned by another CR → `ErrConflict`; own ConfigMap edited by
            hand → restored; CR re-created with the same name → `ErrConflict` on
            the old ConfigMap until it is garbage-collected.
        ```

## Summary

| Issue | Severity | Suggestion | Edits |
| --- | --- | --- | --- |
| 1 Secret access model | Blocker | PROPOSE FIX | E1, E2, E7, E8, E9, E10, E11 |
| 2 Operator RBAC | Blocker | PROPOSE FIX | E3, E12, E13 |
| 3 ConfigMap conflict detection | Blocker | PROPOSE FIX | E4, E5, E6 |

No CONTEST, ESCALATE or DECLINE items. Applying all edits changes only the parts of the document listed under Target.
