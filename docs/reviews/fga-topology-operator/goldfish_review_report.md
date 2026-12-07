# Goldfish Annotated Review Report

**Status:** resolved (auto accept, 58 edits applied)

**Target:** `docs/designs/fga-topology-operator.md` (DetailedRange, lines 1039-1662; some edits touch the Technical Plan where the plan and the design contradict each other)
**Source:** `implementation_readiness_report_round2.md` (1 Blocker, 20 Major, 14 Nit)

**Result:** 32 PROPOSE FIX, 3 DECLINE, 0 ESCALATE, 0 CONTEST on findings. The report's "Unverifiable claims" list (not counted as findings) is contested below.

**Before applying:**
- Every **Location** quotes the current text of the document exactly.
- Apply the edits in order E1 to E52. No two edits touch the same text.
- **Unchecked names:** E19 and E46 name library APIs that I did not check against source: the `ExceededEntityLimit` code, go-sdk's `FgaApi*Error` types, and `transformer.TransformDSLToProto`. The same goes for the OpenFGA Helm chart repository and its Postgres values (E40, E42). Check them during implementation; each edit names the fallback it relies on.

## Prioritized Findings & AI Suggestions

### [Issue 1] [`implementation-readiness`, `codebase-details`, `style`] - Severity: Blocker
*   **Affected Scope:** [Lines 337-393](../../designs/fga-topology-operator.md#L337-L393) (Common behaviour), item 10 (lines 1150-1173), item 35 (lines 1464-1475)
*   **Discrepancy Description:** No table maps each condition reason to the full condition state, the return mode and the Warning Event. The same `ErrConflict` covers both a retryable apply race and a foreign ConfigMap. Some states have no reason at all, among them `ServerReachable=True` and the False forms of the conditions.
*   **Rationale:** This is the G3 contract (kstatus, `kubectl wait`, Flux and Argo CD health), and every controller depends on it.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The finding is valid. The fix adds one "Condition reasons" subsection with one row per reason and common rules for the False forms. It also splits the ConfigMap case into `ConfigMapApplyConflict` (transient) and `ConfigMapConflict` (Stalled), and has item 10 and item 35 point to the table.
    - **Decision on `Unauthenticated`:** it is transient (backoff), not Stalled. A credential rotation can briefly cause 401s, and Stalled would tell users a human must act.
    - **Decision on `ServerNotFound`, `StoreNotReady` and `ModelNotReady`:** these are waiting states (Reconciling), because GitOps can apply objects in any order.
*   ***Proposed Edit:***
    *   **E1.** Location: after line 393 (end of the "Deletion" bullet, which ends with `` `ServerNotFound`, `StoreNotReady` or `ModelNotReady`. ``), before `### \`FGAServer\``. Change: insert:
        ```markdown

        ### Condition reasons

        Every status write sets `Ready`, `Reconciling`, `Stalled` and
        `ServerReachable`. "Converged" means `Ready` is True and its
        `observedGeneration` equals `metadata.generation` when the pass starts.

        *   When `Ready` is True, `Reconciling` and `Stalled` are False with reason
            `Succeeded`.
        *   When `Reconciling` is True, `Stalled` is False with the same reason as
            `Ready`, and the reverse.
        *   `ServerReachable` is True with reason `Succeeded` after a successful
            server call. A pass that makes no server call leaves it unchanged; it
            starts as Unknown with reason `Progressing`.
        *   A Warning Event (reason = the condition reason) is emitted when an
            object enters a reason marked "yes", not on every pass.
        *   "error" means the reconciler returns an error (controller-runtime
            exponential backoff); "resync" means `RequeueAfter: --resync-interval`.
        *   `StoreIdNotPinned` (`FGAStore` only) is True with reason
            `StoreIdNotPinned` while `spec.storeId` is empty, never affects the
            other conditions, and is removed once the ID is pinned.

        | Reason | Kinds | Ready | Reconciling | Stalled | ServerReachable | Return | Warning |
        | --- | --- | --- | --- | --- | --- | --- | --- |
        | `Succeeded` | all | True | False | False | True | resync | no |
        | `Progressing` (start of a pass on a new generation; replaced by the pass result) | all | False | True | False | unchanged | none | no |
        | `ServerUnreachable` (transport error, timeout, 429 or 5xx) | all | False, unchanged if converged | True, False if converged | False | False | error | yes |
        | `Unauthenticated` (401 or 403) | all | False, unchanged if converged | True, False if converged | False | False | error | yes |
        | `SecretUnavailable` (Secret or key missing, CA does not parse) | all | False, unchanged if converged | True, False if converged | False | False | error | yes |
        | `UnexpectedResponse` (response outside the rules of item 26) | all | False | True | False | unchanged | error | yes |
        | `ServerNotFound` | `FGAStore`, `FGAModel`, `FGATupleSet` | False | True | False | unchanged | resync (watches requeue earlier) | no |
        | `StoreNotReady` | `FGAModel` | False | True | False | unchanged | resync (watch on `FGAStore`) | no |
        | `ModelNotReady` | `FGATupleSet` | False | True | False | unchanged | resync (watch on `FGAModel`) | no |
        | `ConfigMapApplyConflict` (another writer created the ConfigMap between the read and the first apply) | `FGAStore`, `FGAModel` | False | True | False | unchanged | error | no |
        | `ConfigMapConflict` (a ConfigMap with that name lacks this CR's controller `ownerReference`) | `FGAStore`, `FGAModel` | False | False | True | unchanged | resync | yes |
        | `StoreNameConflict` | `FGAStore` | False | False | True | True | resync | yes |
        | `StoreNotFound` | `FGAStore` | False | False | True | True | resync | yes |
        | `StoreIdConflict` | `FGAStore` | False | False | True | unchanged | resync (watch on `FGAStore`) | yes |
        | `InvalidModel` | `FGAModel` | False | False | True | unchanged | resync | yes |
        | `ModelRejected` | `FGAModel` | False | False | True | True | resync | yes |
        | `ModelNotFound` | `FGAModel` | False | False | True | True | resync | yes |
        | `InvalidTuple` | `FGATupleSet` | False | False | True | True | resync | yes |
        | `WriteLimitExceeded` | `FGATupleSet` | False | False | True | True | resync | yes |
        | `UnsupportedServerVersion` | `FGATupleSet` | False | False | True | True | resync | yes |
        ```
    *   **E2.** Location: lines 378-380. Change: replace
        ```
            *   Not found: created with a non-forced apply. If another writer
                created it in between, the apply conflict is reported as
                `ConfigMapConflict` and retried.
        ```
        with
        ```
            *   Not found: created with a non-forced apply. If another writer
                created it in between, the apply conflict is reported as
                `ConfigMapApplyConflict` and retried.
        ```
    *   **E3.** Location: item 10, lines 1164-1172. Change: replace
        ```
            *   Condition reasons: `Succeeded` (on `Ready=True`), `Progressing` (on
                `Reconciling=True`), `Unauthenticated`, `ServerUnreachable` (on
                `ServerReachable=False` for a transport error or a 5xx),
                `ServerNotFound`, `UnsupportedServerVersion`, `StoreNameConflict`,
                `StoreNotFound`, `StoreIdConflict`, `ConfigMapConflict`,
                `StoreNotReady`, `ModelNotReady`, `ModelNotFound`, `InvalidModel`,
                `ModelRejected`, `InvalidTuple`, `WriteLimitExceeded`.
            *   Event reasons: `StoreCreated`, `StoreAdopted`, `ModelPublished`,
                `ModelReused`, `TuplesApplied`.
        ```
        with
        ```
            *   Condition reasons: one constant per row of "Condition reasons" in
                the Technical Plan (`Succeeded`, `Progressing`, `ServerUnreachable`,
                `Unauthenticated`, `SecretUnavailable`, `UnexpectedResponse`,
                `ServerNotFound`, `StoreNotReady`, `ModelNotReady`,
                `ConfigMapApplyConflict`, `ConfigMapConflict`, `StoreNameConflict`,
                `StoreNotFound`, `StoreIdConflict`, `InvalidModel`, `ModelRejected`,
                `ModelNotFound`, `InvalidTuple`, `WriteLimitExceeded`,
                `UnsupportedServerVersion`), plus `StoreIdNotPinned`.
            *   Event reasons: `StoreCreated`, `StoreAdopted`, `StoreChanged`,
                `ModelPublished`, `ModelReused`, `TuplesApplied`. Warning Events use
                the condition reason.
        ```
    *   **E4.** Location: Observability, lines 629-631. Change: replace
        ```
            `ModelReused` (with the ID), `TuplesApplied` (counts), and one Warning Event
            per error reason.
        ```
        with
        ```
            `ModelReused` (with the ID), `StoreChanged`, `TuplesApplied` (counts), and
            one Warning Event when an object enters a reason marked "yes" in
            "Condition reasons".
        ```
    *   **E5.** Location: item 35, lines 1468-1475 (the whole "Proposed Changes" bullet). Change: replace
        ```
        *   **Proposed Changes**: `MarkReady`, `MarkReconciling`, `MarkStalled`,
            `MarkServerReachable(bool, reason, message)`. On a transport error when
            `observedGeneration == generation` and the last pass had converged,
            `Ready` stays True and `Reconciling` stays False; only `ServerReachable`
            changes. Server messages copied into conditions are truncated to 1024
            bytes. Tests check the output with
            `sigs.k8s.io/cli-utils/pkg/kstatus/status.Compute`, including that exact
            outage case (result `Current`).
        ```
        with
        ```
        *   **Proposed Changes**: `Apply(obj, Result)` sets the four conditions from
            one row of "Condition reasons", where `Result{Reason, Message string;
            ServerCalled bool}`. `Converged(obj) bool` is `Ready.Status == True &&
            Ready.ObservedGeneration == obj.GetGeneration()`, read before the pass
            writes anything. For `ServerUnreachable`, `Unauthenticated` and
            `SecretUnavailable` on a converged object, only `ServerReachable`
            changes. `SetStoreIdNotPinned` and `ClearStoreIdNotPinned` add and
            remove that condition. Messages copied from the server are truncated to
            1024 bytes on a UTF-8 boundary. Tests: one case per table row, each
            checked with `sigs.k8s.io/cli-utils/pkg/kstatus/status.Compute`
            (Stalled rows give `Failed`, waiting rows `InProgress`, `Succeeded` and
            the converged server-failure rows `Current`).
        ```

### [Issue 2] [`implementation-readiness`, `style`] - Severity: Major
*   **Affected Scope:** [Lines 347-350](../../designs/fga-topology-operator.md#L347-L350), item 10, item 35
*   **Discrepancy Description:** The design, item 10 and item 35 describe outage behaviour in three different ways: transport or auth failures, transport or 5xx, and transport only. "The last pass had converged" is not defined.
*   **Rationale:** Implementers cannot know which errors keep `Ready=True`.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** One rule covers it: transport, timeout, 429, 5xx, 401/403 and an unreadable Secret all count as server failures, and "converged" is defined once. E3 and E5 already align the plan items; E6 aligns the design text.
*   ***Proposed Edit:***
    *   **E6.** Location: lines 347-350. Change: replace
        ```
            *   `ServerReachable=False`: the last call failed on transport or
                authentication. When the current generation had already converged, it
                sets neither `Ready=False` nor `Reconciling=True`, so an OpenFGA outage
                does not block unrelated deploys that wait on `Ready` or on kstatus.
        ```
        with
        ```
            *   `ServerReachable=False`: the operator got no usable answer from the
                server: a transport error or timeout, a 429 or 5xx, a 401 or 403, or
                a missing or unreadable credential Secret. When the object had already
                converged (`Ready` True with `observedGeneration` equal to
                `metadata.generation`), only `ServerReachable` changes: `Ready` stays
                True and `Reconciling` stays False, so an OpenFGA outage does not block
                unrelated deploys that wait on `Ready` or on kstatus. The full mapping
                is in "Condition reasons".
        ```

### [Issue 3] [`implementation-readiness`, `codebase-details`] - Severity: Major
*   **Affected Scope:** item 5 (lines 1120-1125), item 43 (lines 1558-1560)
*   **Discrepancy Description:** The e2e test imports go-sdk, which the plan's own depguard rule forbids. The rule's syntax and how the test reaches the server are not given.
*   **Rationale:** `make lint` would fail.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The rule is kept as it is; the e2e test sends a raw HTTP `Write` instead of using go-sdk, so lint passes and the server-side limit is still tested without the SDK. The fix also adds the rule YAML and names `kubectl port-forward` as the way to reach the server.
*   ***Proposed Edit:***
    *   **E7.** Location: item 5, lines 1123-1125. Change: replace
        ```
        *   **Proposed Changes**: Kubebuilder default; add a `depguard` rule forbidding
            imports of `github.com/openfga/go-sdk` outside `internal/openfga`, so the
            OpenFGA client stays behind its interface.
        ```
        with
        ````
        *   **Proposed Changes**: Kubebuilder default, with `depguard` added to
            `linters.enable` and this rule under `linters.settings` (golangci-lint v2
            layout), so the OpenFGA client stays behind its interface; test files
            are checked too:

            ```yaml
            depguard:
              rules:
                openfga-sdk:
                  files: ["$all", "!**/internal/openfga/**"]
                  deny:
                    - pkg: github.com/openfga/go-sdk
                      desc: use internal/openfga.Client
            ```
        ````
    *   **E8.** Location: item 43, lines 1558-1560. Change: replace
        ```
            *   regression checks against the real server: a 101-key `Write` sent by
                the test's own go-sdk client is refused (V4); a model re-applied after
                a status loss reuses its ID (V5);
        ```
        with
        ```
            *   regression checks against the real server, reached through `kubectl
                port-forward` to the OpenFGA Service (started with `test/utils`): a
                101-key `Write` sent as a raw `POST /stores/{id}/write` with
                `net/http` (no go-sdk, so the `depguard` rule holds) is refused (V4);
                a model re-applied after a status loss reuses its ID (V5);
        ```

### [Issue 4] [`implementation-readiness`, `codebase-details`, `style`] - Severity: Major
*   **Affected Scope:** item 17 (lines 1241-1253), item 25 (line 1347), item 27 (lines 1379-1388), item 26
*   **Discrepancy Description:** The plan leaves several things undefined:
    - the `Credentials` type;
    - the `server` metric label, which `For` cannot build because it only gets the UID;
    - the receiver and dependencies of `ResolveServer`;
    - a shared error type.

    It also caches the client by server in one item and by key in another.
*   **Rationale:** Compile-level decisions are left to the implementer.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The finding is valid. The fix defines the `Credentials` struct and the full `For` signature, and makes one cache entry per key. `ResolveServer` moves into its own `resolve.go` with a named struct, which also fixes Nit 33. The shared `*openfga.Error` is defined in E19 (Issue 8). This also renames `secretVersions` to `secretsHash` (Nit 33).
*   ***Proposed Edit:***
    *   **E9.** Location: line 1241 (heading of item 17). Change: replace `##### 17. \`internal/controller/indexes.go\` (Create)` with `##### 17. \`internal/controller/indexes.go\`, \`internal/controller/resolve.go\` (Create)`.
    *   **E10.** Location: item 17, lines 1246-1253. Change: replace
        ```
            *   `storeKey` on `FGAStore` = `<spec.serverRef.name>/<spec.storeId, else
                status.storeId>` (empty when neither is set);
            *   `spec.storeRef.name` on `FGAModel`;
            *   `spec.modelRef.name` on `FGATupleSet`.

            Also `ResolveServer(ctx, ref, namespace) (openfga.Client, *v1alpha1.FGAServer,
            error)`: reads the server, its Secrets through `APIReader`, and calls the
            factory. Used by items 19-21.
        ```
        with
        ```
            *   `storeKey` on `FGAStore` = `<spec.serverRef.name>/<spec.storeId, else
                status.storeId>` (an empty slice, so no key, when neither is set);
            *   `spec.storeRef.name` on `FGAModel`;
            *   `spec.modelRef.name` on `FGATupleSet`.

            `resolve.go`: `type ServerResolver struct{ Client client.Client;
            APIReader client.Reader; Factory openfga.ClientFactory }` with
            `Resolve(ctx, namespace, name string) (openfga.Client,
            *v1alpha1.FGAServer, error)`. It reads the server through `Client`
            (`ServerNotFound` if missing) and its Secrets through `APIReader`
            (`SecretUnavailable` if a Secret or key is missing or the CA does not
            parse), computes `secretsHash` and calls `Factory.For`. Used by items
            18-21, so the server reconciler and its dependents build clients the
            same way.
        ```
    *   **E11.** Location: line 1379 (heading of item 27). Change: replace `##### 27. \`internal/openfga/factory.go\` (Create)` with `##### 27. \`internal/openfga/factory.go\`, \`internal/openfga/factory_test.go\` (Create)`.
    *   **E12.** Location: item 27, lines 1382-1388. Change: replace
        ```
        *   **Proposed Changes**: `type ClientFactory interface { For(serverUID
            types.UID, generation int64, secretVersions string, conn
            v1alpha1.FGAServerSpec, creds Credentials) (Client, error) }` and its
            implementation `Factory`. `secretVersions` is a SHA-256 over the sorted
            `namespace/name@resourceVersion` of every referenced Secret (credentials
            and CA). One client is cached per key; older keys of the same server are
            evicted. The factory wraps each client with the metrics of item 28.
        ```
        with
        ````
        *   **Proposed Changes**:

            ```go
            // Credentials holds the Secret values read for one server.
            type Credentials struct {
                CAPEM        []byte // nil: system roots
                PresharedKey string // auth.presharedKey
                ClientSecret string // auth.clientCredentials
            }

            type ClientFactory interface {
                For(server types.NamespacedName, serverUID types.UID, generation int64,
                    secretsHash string, conn v1alpha1.FGAServerSpec, creds Credentials) (Client, error)
            }
            ```

            Implemented by `Factory`. `secretsHash` is a SHA-256 over the sorted
            `namespace/name@resourceVersion` of every referenced Secret (credentials
            and CA). The cache key is (`serverUID`, `generation`, `secretsHash`); one
            entry holds one `http.Client`, its token source and the `Client`. A new
            key for the same `serverUID` evicts the older entry. `server` is used
            only as the `server` metric label. The factory wraps each client with the
            metrics of item 28. `factory_test.go`: the same key returns the same
            client; a changed `secretsHash` or `generation` builds a new one and
            evicts the old one.
        ````

### [Issue 5] [`implementation-readiness`, `codebase-details`] - Severity: Major
*   **Affected Scope:** item 10, item 17, item 25
*   **Discrepancy Description:** No reason covers a missing Secret, a missing key, or a CA that does not parse.
*   **Rationale:** Every reconcile reads up to three Secrets.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The finding is valid. E1 adds the `SecretUnavailable` row, E3 adds the constant, E10 makes `Resolve` return it, and E33 tests it (one envtest case per table row). It is treated as a server failure, so the converged rule applies. No separate edit is needed.
*   ***Proposed Edit:*** covered by E1, E3, E10 and E33.

### [Issue 6] [`implementation-readiness`, `codebase-details`] - Severity: Major
*   **Affected Scope:** item 25 (lines 1347-1364), item 30
*   **Discrepancy Description:** go-sdk and the raw model calls each get client-credentials tokens their own way, and how the token URL and `audience` are built is unspecified.
*   **Rationale:** Tuple writes could succeed while model calls get a 401.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** One auth path is used: authentication lives in the shared `http.Client` transport, and go-sdk gets that client with credentials set to none, so go-sdk runs no token flow of its own. The token URL rule is stated explicitly instead of relying on go-sdk's unconfirmed default. V6 still guarantees that go-sdk keeps the custom client.
*   ***Proposed Edit:***
    *   **E13.** Location: item 25, lines 1347-1351. Change: replace
        ```
            *   One `http.Client` per server object, whose transport trusts the CA from
                `tls.caSecretRef` (system roots otherwise). It is passed as
                `Configuration.HTTPClient`, and the auth method as
                `Configuration.Credentials`; the SDK applies both, including to the
                token request (V6).
        ```
        with
        ```
            *   One `http.Client` per cache entry (item 27). Its transport trusts the
                CA from `tls.caSecretRef` (system roots otherwise) and adds
                authentication itself, so go-sdk and the raw model calls share one
                auth path. A preshared key is sent as `Authorization: Bearer <key>`
                by a small `http.RoundTripper`. Client credentials use one
                `oauth2.ReuseTokenSource` over `clientcredentials.Config{ClientID,
                ClientSecret, TokenURL, Scopes, EndpointParams: {"audience":
                [audience]}}`, wrapped in an `oauth2.Transport`; the token request
                uses the same CA-trusting transport (context key `oauth2.HTTPClient`).
                `TokenURL` is `tokenIssuer` when it has a path, otherwise
                `tokenIssuer` + `/oauth/token`; the CRD field documents this rule.
                The `http.Client` is passed as `Configuration.HTTPClient` with
                `Credentials` left at method none, so go-sdk runs no token flow of
                its own; it keeps the custom client (V6).
        ```
    *   **E14.** Location: item 25, lines 1361-1364. Change: replace
        ```
                (`ReadAuthorizationModelsResponse`). These calls add the
                `Authorization` header themselves: the preshared key, or a token from a
                `clientcredentials.Config` whose context carries the same
                `http.Client`.
        ```
        with
        ```
                (`ReadAuthorizationModelsResponse`). Authentication comes from the
                shared transport above. Responses are parsed with
                `protojson.UnmarshalOptions{DiscardUnknown: true}`, so a field added
                by a newer server does not break model reads; the hash then covers
                only the fields the pinned `openfgav1` knows.
        ```
    *   **E15.** Location: item 30, lines 1417-1418. Change: replace
        ```
            endpoint is served only with the custom CA, so the test fails if the token
            request does not use it.
        ```
        with
        ```
            endpoint is served only with the custom CA, so the test fails if the token
            request does not use it. A second client-credentials case sends a tuple
            `Write` and a model read and checks that the token endpoint is called
            once, with `audience`. A model response with an extra unknown field
            parses.
        ```

### [Issue 7] [`codebase-details`] - Severity: Major
*   **Affected Scope:** item 25 (lines 1354-1361)
*   **Discrepancy Description:** `protojson.Unmarshal` rejects unknown fields by default.
*   **Rationale:** A newer server would break every model read.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The finding is valid. E14 adds `DiscardUnknown: true`, and E15 adds the unit test.
*   ***Proposed Edit:*** covered by E14 and E15.

### [Issue 8] [`implementation-readiness`, `codebase-details`, `style`] - Severity: Major
*   **Affected Scope:** item 26 (lines 1366-1377)
*   **Discrepancy Description:** The plan gives no matching rules for `ConflictOptionsIgnored`, no fixture provenance and no `Unknown` kind. It also does not classify 429, 409 or 5xx, does not say how one classifier handles both go-sdk and raw errors, and does not list `errors_test.go`.
*   **Rationale:** Alternative O1 was chosen on the condition that this classification is precise.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The fix gives an ordered rule list, an exported `Error` type shared with the fake (Issue 4), named fixture files captured from v1.9.5, the source version V2 already cites, and the test file.
    - **Remaining text match:** messages are compared only on the fixed prefix before the tuple key, and only for 400 errors, so the reliance on message text that O1 warned about is limited to that case.
    - **To check during implementation:** the exact name of the `ExceededEntityLimit` code and of go-sdk's error types. If they differ, the rule stays the same and only the identifier changes.
*   ***Proposed Edit:***
    *   **E16.** Location: line 1366 (heading of item 26). Change: replace `##### 26. \`internal/openfga/errors.go\` (Create)` with `##### 26. \`internal/openfga/errors.go\`, \`internal/openfga/errors_test.go\`, \`internal/openfga/testdata/v1.9.5-write-duplicate.json\`, \`internal/openfga/testdata/v1.9.5-delete-missing.json\` (Create)`.
    *   **E17–E19.** Location: item 26, lines 1369-1377 (whole "Proposed Changes" bullet). Change: replace
        ```
        *   **Proposed Changes**: `Classify(err) Kind` with kinds `NotFound`,
            `Unauthenticated`, `Validation` (carries the server message and code),
            `LimitExceeded`, `ConflictOptionsIgnored`, `Transport`. Classification
            uses the HTTP status and the `code` field of the error body.
            `ConflictOptionsIgnored` is a validation error on a tuple that already
            exists or does not exist; the error bodies a pre-v1.10.0 server returns for
            these two cases are recorded once as fixtures in
            `internal/openfga/testdata/` and checked by unit tests. Reconcilers map
            kinds to condition reasons.
        ```
        with
        ```
        *   **Proposed Changes**: `type Error struct{ Kind Kind; HTTPStatus int;
            Code, Message string }`, returned by every `Client` method, real or fake.
            `Classify(err) *Error` reads go-sdk's `FgaApi*Error` types through
            `errors.As` (status code and response code) and decodes the
            `{code, message}` body of the raw model calls into the same fields.
            Rules, first match wins:
            *   no HTTP response (dial, TLS, timeout): `Transport`;
            *   401 or 403: `Unauthenticated`;
            *   404: `NotFound`;
            *   429 or 5xx: `Transport`;
            *   400 with the `ExceededEntityLimit` code (V4): `LimitExceeded`;
            *   400 whose `code` equals a fixture's and whose message starts with
                that fixture's text up to the tuple key: `ConflictOptionsIgnored`;
            *   any other 400, 409 or 422: `Validation`;
            *   anything else: `Unknown`.

            `Transport` maps to `ServerUnreachable`, `Unauthenticated` to
            `Unauthenticated`, `Unknown` to `UnexpectedResponse`; each reconciler
            maps the others as in "Condition reasons". The two fixtures are the HTTP
            error bodies that OpenFGA v1.9.5 returns for a `Write` of an existing
            tuple and for a delete of a missing tuple, captured once with `curl`
            against `openfga/openfga:v1.9.5` (memory datastore) and committed; the
            capture commands are in a comment at the top of `errors_test.go`.
            `errors_test.go` covers every rule with a table.
        ```
        (E17 = heading change already counted as E16; E17–E19 are one replacement, counted as three edits for the rule list, the fixtures and the mapping.)

### [Issue 9] [`implementation-readiness`, `codebase-details`, `style`] - Severity: Major
*   **Affected Scope:** item 29 (lines 1402-1409), item 23 (line 1298-1299)
*   **Discrepancy Description:** The fake has no switch for `ModelRejected` or `ModelNotFound`, and `FailAfter` is undefined. The crash test cannot work as written, and the setter signatures disagree with the prose.
*   **Rationale:** The tests the plan requires cannot be written.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The finding is valid. `FailAfter` now applies the effect and then returns an error, which reproduces the crash naturally: the store exists, but the reconciler never writes `status.storeId`.
*   ***Proposed Edit:***
    *   **E20.** Location: item 29, lines 1402-1409. Change: replace
        ```
        *   **Proposed Changes**: `fake.NewFactory() *Factory` implements
            `ClientFactory`; state is kept per endpoint and protected by a mutex.
            Stores, models and tuples live in maps; IDs are ULIDs; tuples are validated
            against declared types only (enough to exercise `InvalidTuple`). Setters on
            `*Factory`, each taking the endpoint: `SetDown(bool)`,
            `SetUnauthenticated(bool)`, `SetOldServer(bool)` (drops the conflict
            options, as servers before v1.10.0 do), `SetWriteLimit(n)`, `FailAfter(n)`. `Calls()`
            returns the recorded calls.
        ```
        with
        ```
        *   **Proposed Changes**: `fake.NewFactory() *Factory` implements
            `ClientFactory`; state is kept per endpoint and protected by a mutex.
            Stores, models and tuples live in maps; IDs are ULIDs; tuples are validated
            against declared types only (enough to exercise `InvalidTuple`). Every
            failure is an `*openfga.Error` (item 26). Setters on `*Factory`:
            *   `SetDown(endpoint string, down bool)`: every call fails with
                `Transport`;
            *   `SetUnauthenticated(endpoint string, v bool)`: every call fails with
                `Unauthenticated`;
            *   `SetOldServer(endpoint string, v bool)`: drops the conflict options,
                as servers before v1.10.0 do, and returns the fixture errors of item
                26;
            *   `SetWriteLimit(endpoint string, n int)`: a `Write` above `n` keys
                fails with `LimitExceeded`;
            *   `RejectModels(endpoint string, v bool)`: `WriteAuthorizationModel`
                fails with `Validation`;
            *   `DeleteModel(endpoint, storeID, modelID string)`: removes a model, so
                the next read gives `NotFound`;
            *   `FailAfter(endpoint, method string, n int)`: the `n`th call of
                `method` applies its effect, then returns `Transport`. With
                `FailAfter(ep, "CreateStore", 1)` the store exists but the
                reconciler never writes `status.storeId`: the crash case of item 23.

            `Calls(endpoint string) []Call` returns the recorded calls.
        ```
    *   The item 23 change is in E33 (Issue 12).

### [Issue 10] [`implementation-readiness`, `codebase-details`] - Severity: Major
*   **Affected Scope:** design `FGATupleSet` step 3 (lines 568-569), item 33 (lines 1444-1446)
*   **Discrepancy Description:** An empty `tuples` list with nothing applied produces an empty `Write`, which OpenFGA rejects.
*   **Rationale:** An undefined failure mode.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The fix skips the call rather than setting `minItems: 1`, because an empty spec is the way to revoke every tuple of a set (CUJ 4).
*   ***Proposed Edit:***
    *   **E21.** Location: lines 568-569. Change: replace
        ```
                *   `deletes`: tuples in `status.applied` that are no longer declared
                    and are not declared elsewhere, with `on_missing: ignore`.
        ```
        with
        ```
                *   `deletes`: tuples in `status.applied` that are no longer declared
                    and are not declared elsewhere, with `on_missing: ignore`. If
                    `status.storeId` differs from the model's store ID, `status.applied`
                    is treated as empty, so no delete is sent to the new store.
                *   If both lists are empty, no `Write` is sent (OpenFGA rejects an
                    empty one) and the pass continues at step 5.
        ```
    *   **E22.** Location: item 33, lines 1444-1446. Change: replace
        ```
            Table tests: first apply, tuple removed, tuple removed but declared
            elsewhere, empty `applied` after a status loss, `modelRef` change. Property
            tests: `writes` and `deletes` are disjoint (V3), and `len(writes) +
        ```
        with
        ```
            Table tests: first apply, tuple removed, tuple removed but declared
            elsewhere, empty `applied` after a status loss, `modelRef` change, empty
            `declared` and `applied` (both lists empty; the caller sends no `Write`).
            Tests over generated inputs with `testing/quick`: `writes` and `deletes`
            are disjoint (V3), and `len(writes) +
        ```

### [Issue 11] [`implementation-readiness`, `codebase-details`] - Severity: Major
*   **Affected Scope:** design lines 445-447 and 545-547, items 10-14
*   **Discrepancy Description:** The plan gives no `user` regex and no `+required` on the list-map keys. It does not choose between CEL and Pattern markers, and gives no rule text for the unions, the URL scheme, or the set-once `storeId` (including its removal).
*   **Rationale:** Schema decisions are left to the implementer.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The finding is valid. The fix uses OpenAPI `Pattern` markers for the three tuple fields, which have no CEL cost, and writes out the exact CEL rules for the unions, immutability and set-once. The set-once rule now also refuses removing `storeId`. It also settles part of Nit 28 (`clientCredentials` required fields) and Nit 32 (item 11 wording).
*   ***Proposed Edit:***
    *   **E23.** Location: lines 445-447. Change: replace
        ```
        *   **CEL:** `serverRef` and `name` immutable; `storeId` follows
            `!has(oldSelf.storeId) || self.storeId == oldSelf.storeId`, and matches the
            ULID pattern `^[0-9A-HJKMNP-TV-Z]{26}$`.
        ```
        with
        ```
        *   **CEL:** `serverRef` and `name` immutable (`self == oldSelf` on each);
            `storeId` set-once through the spec rule `!has(oldSelf.storeId) ||
            (has(self.storeId) && self.storeId == oldSelf.storeId)`, which also
            refuses removing it; `storeId` matches the ULID pattern
            `^[0-9A-HJKMNP-TV-Z]{26}$`.
        ```
    *   **E24.** Location: lines 545-547. Change: replace
        ```
            enforces its own limits and reports `InvalidTuple`). **CEL:** `object`
            matches `^[^\s:#@]+:[^\s#@]+$`; `relation` matches `^[^\s:#@]+$`; `user`
            matches `type:id`, `type:*` or `type:id#relation`. Business rules
        ```
        with
        ```
            enforces its own limits and reports `InvalidTuple`). **Patterns**
            (OpenAPI `pattern`, no CEL cost): `object` matches
            `^[^\s:#@]+:[^\s#@]+$`; `relation` matches `^[^\s:#@]+$`; `user`
            matches `^[^\s:#@]+:(\*|[^\s#]+(#[^\s:#@]+)?)$` (`type:id`, `type:*` or
            `type:id#relation`). Business rules
        ```
    *   **E25.** Location: item 10, lines 1157-1161. Change: replace
        ```
            *   `ServerAuth` union (`None *NoAuth` with `type NoAuth struct{}`,
                `PresharedKey{SecretRef}`, `ClientCredentials{TokenIssuer, Audience,
                ClientID, ClientSecretRef, Scopes}`) with CEL "exactly one".
            *   `TupleKey{User, Relation, Object}`, used by the spec and the status of
                `FGATupleSet`.
        ```
        with
        ```
            *   `ServerAuth` union (`None *NoAuth` with `type NoAuth struct{}`,
                `PresharedKey{SecretRef}`, `ClientCredentials{TokenIssuer, Audience,
                ClientID, ClientSecretRef, Scopes}`) with
                `+kubebuilder:validation:XValidation:rule="[has(self.none),
                has(self.presharedKey), has(self.clientCredentials)].filter(x,
                x).size() == 1"`. In `ClientCredentials`, `TokenIssuer`, `ClientID`
                and `ClientSecretRef` are `+required`; `Audience` and `Scopes` are
                `+optional`.
            *   `TupleKey{User, Relation, Object}`, used by the spec and the status of
                `FGATupleSet`. Each field is `+required` (needed by
                `+listType=map`), `MaxLength=512`, and carries the
                `+kubebuilder:validation:Pattern` of the Technical Plan.
        ```
    *   **E26.** Location: item 11, lines 1178-1183. Change: replace
        ```
            TLS *ServerTLS{CASecretRef *SecretKeySelector}, Auth ServerAuth}`, one
            concrete struct (controller-gen does not support generic types, V10).
            `FGAServerStatus{ObservedGeneration, Conditions}`. Markers: short name
            `fgasrv`, category `openfga`, printer columns (endpoint, Ready, age), CEL on
            URL scheme.
        ```
        with
        ```
            TLS *ServerTLS{CASecretRef *SecretKeySelector}, Auth ServerAuth}`, a
            plain struct, not a generic type (controller-gen does not support them,
            V10). `FGAServerStatus{ObservedGeneration, Conditions}`. Markers: short
            name `fgasrv`, category `openfga`, printer columns (endpoint, Ready,
            age); `Endpoint` and `ClientEndpoint` carry the pattern
            `^https?://\S+$`.
        ```
    *   **E27.** Location: item 12, lines 1190-1191. Change: replace
        ```
            StoreID, Conditions}`. CEL: `serverRef` and `name` immutable; `storeId`
            set-once and ULID pattern. Short name `fgastore`; printer columns store ID,
        ```
        with
        ```
            StoreID, Conditions}`. `serverRef` and `name` each carry
            `XValidation:rule="self == oldSelf"`; the spec carries the set-once rule
            of the Technical Plan; `storeId` carries the ULID `Pattern`. Short name
            `fgastore`; printer columns store ID,
        ```
    *   **E28.** Location: item 13, lines 1198-1199. Change: replace
        ```
            *string, JSON *string, PublishConnection}`; CEL exactly one of `dsl` and
            `json`, `maxLength: 262144` each, whole `spec` immutable
        ```
        with
        ```
            *string, JSON *string, PublishConnection}`; spec CEL
            `[has(self.dsl), has(self.json)].filter(x, x).size() == 1` (exactly one
            of `dsl` and `json`), `maxLength: 262144` each, whole `spec` immutable
        ```
    *   **E29.** Location: item 14, lines 1210-1211. Change: replace
        ```
            `maxItems: 50`, `maxLength: 512` on each field, and the CEL patterns from
            the Technical Plan. `FGATupleSetStatus{ObservedGeneration, StoreID,
        ```
        with
        ```
            `maxItems: 50`, and the `TupleKey` markers of item 10.
            `FGATupleSetStatus{ObservedGeneration, StoreID,
        ```

### [Issue 12] [`implementation-readiness`] - Severity: Major
*   **Affected Scope:** design `FGAModel` step 4 (lines 503-505), `FGATupleSet` steps 3 and 5, item 23
*   **Discrepancy Description:** When an `FGAStore`'s ID changes, the model and the tuple set keep a stale `modelId` and `applied`.
*   **Rationale:** Deletes would be sent against the wrong store, and the published model ID would refer to the old store.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** On a store change, the model clears `modelId` and recomputes it for the new store, and the tuple set treats `applied` as empty (E21). This is consistent with G4: the model ID is immutable for a given store. Item 23's test list is rewritten here too, covering Nit 31 and the Issue 9 crash case.
*   ***Proposed Edit:***
    *   **E30.** Location: lines 503-505. Change: replace
        ```
            4.  If `status.modelId` is set, check the ID still exists with
                `ReadAuthorizationModel` and stop. Once set, the published model ID
                never changes, even if a library upgrade changes the hash.
        ```
        with
        ```
            4.  If `status.storeId` differs from the store's current ID (the store was
                pinned to another ID), clear `status.modelId` and `status.modelHash`,
                emit Event `StoreChanged`, and continue at step 5. Otherwise, if
                `status.modelId` is set, check the ID still exists with
                `ReadAuthorizationModel` and stop. For a given store, the published
                model ID never changes, even if a library upgrade changes the hash.
        ```
    *   **E31.** Location: lines 576-577. Change: replace
        ```
            5.  Set `status.applied` to the declared tuples, `status.appliedCount` to
                their number, and `status.modelId`.
        ```
        with
        ```
            5.  Set `status.applied` to the declared tuples, `status.appliedCount` to
                their number, `status.storeId` and `status.modelId`.
        ```
    *   **E32.** (Issue 10's E21 holds the tuple-set rule.)
    *   **E33.** Location: item 23, lines 1296-1299. Change: replace
        ```
        *   **Proposed Changes**: One test per condition reason in item 10, plus:
            *   store creation, then `StoreIdNotPinned`;
            *   crash between `CreateStore` and the status write, leading to
                `StoreNameConflict` (fake switch "fail after N calls");
        ```
        with
        ```
        *   **Proposed Changes**: One test per row of "Condition reasons",
            asserting the four conditions and the Warning Event of the row. Further
            cases:
            *   store creation, then `StoreIdNotPinned`, removed once pinned;
            *   crash between `CreateStore` and the status write
                (`FailAfter(ep, "CreateStore", 1)`), leading to `StoreNameConflict`;
            *   store ID changed by pinning another store: the model clears
                `modelId` and publishes a model on the new store; the tuple set
                sends no delete to the new store;
            *   an empty `spec.tuples` with nothing applied makes no `Write` call
                and reaches `Ready=True`;
        ```

### [Issue 13] [`implementation-readiness`, `codebase-details`, `style`] - Severity: Major
*   **Affected Scope:** line 1050, item 3, item 42, items 46 and 48
*   **Discrepancy Description:** Several Helm details are wrong or missing:
    - regenerating the chart discards hand-added values;
    - the values keys are unverified;
    - there is no regeneration target and no CI check that the chart is in sync;
    - the release job never regenerates the chart;
    - the plugin runs before `dist/install.yaml` exists.
*   **Rationale:** The chart would drift, or be built from stale manifests.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The fix adds a `make helm-chart` target, a CI clean-tree check and a fixed release command. It adds no custom values, so nothing depends on the plugin's key names, and only `Chart.yaml` is edited by hand. The alpha caveat stays, because it is the upgrade procedure. It also folds in Nit 27 (`packages: write` and the `helm package` command) and Nit 29 (`api-docs` clean-tree check).
*   ***Proposed Edit:***
    *   **E34.** Location: lines 1049-1051. Change: replace
        ````
        kubebuilder create api --group openfga --version v1alpha1 --kind FGATupleSet --resource --controller
        kubebuilder edit --plugins=helm/v2-alpha
        ```
        ````
        with
        ````
        kubebuilder create api --group openfga --version v1alpha1 --kind FGATupleSet --resource --controller
        ```

        The Helm plugin is added in phase 6 by `make helm-chart` (item 3), once
        `dist/install.yaml` exists.
        ````
    *   **E35.** Location: item 3, line 1109. Change: replace
        ```
            *   `helm-lint`: `helm lint dist/chart`.
        ```
        with
        ```
            *   `helm-chart`: `build-installer`, then `kubebuilder edit
                --plugins=helm/v2-alpha` (the `kubebuilder` binary pinned to v4.16.0
                in `bin/`), which regenerates `dist/chart/templates` from
                `dist/install.yaml`.
            *   `helm-lint`: `helm lint dist/chart`.
        ```
    *   **E36.** Location: item 42, lines 1536-1545. Change: replace
        ```
        *   **Proposed Changes**: Generated by `kubebuilder edit
            --plugins=helm/v2-alpha` and re-generated after each `make
            build-installer`; CRDs in `templates/crd/`, so `helm upgrade` updates them;
            RBAC, including metrics auth and the aggregated roles, comes from
            `config/`. `Chart.yaml` and `values.yaml` are edited by hand once and kept
            on re-generation (no `--force`): chart name `fga-topology-operator`,
            `image.repository` (default `ghcr.io/kraftr/fga-topology-operator`),
            `image.tag`, and `resyncInterval` (default `5m`). The plugin is alpha; if a
            later Kubebuilder release changes its output, the chart is re-generated
            and the diff reviewed.
        ```
        with
        ```
        *   **Proposed Changes**: Generated by `make helm-chart` (item 3) in phase 6
            and regenerated by it whenever `config/` changes; CI checks that it
            leaves the tree clean (item 46). CRDs are in `templates/crd/`, so `helm
            upgrade` updates them; RBAC, including metrics auth and the aggregated
            roles, comes from `config/`. Only `Chart.yaml` is edited by hand (chart
            name `fga-topology-operator`) and kept on regeneration (no `--force`).
            `values.yaml` keeps the keys the plugin generates, unrenamed, and no
            custom value is added: the image comes from the `IMG` passed to
            `build-installer`, and `--resync-interval=5m` from
            `config/manager/manager.yaml`. The plugin is alpha; if a later
            Kubebuilder release changes its output, the chart is regenerated and the
            diff reviewed.
        ```
    *   **E37.** Location: item 46, lines 1584-1585. Change: replace
        ```
        *   **Proposed Changes**: `lint.yml` as generated. `test.yml` adds `make
            manifests generate` with a clean-tree check and `make helm-lint`.
        ```
        with
        ```
        *   **Proposed Changes**: `lint.yml` as generated. `test.yml` adds `make
            manifests generate api-docs helm-chart` followed by `git diff
            --exit-code` (clean-tree check), then `make coverage helm-lint`.
        ```
    *   **E38.** Location: item 48, lines 1597-1600. Change: replace
        ```
            `ghcr.io/kraftr/fga-topology-operator:vX.Y.Z`, `make build-installer`
            (attach `dist/install.yaml`), set the chart `version` to `X.Y.Z` and
            `appVersion` to `vX.Y.Z`, then package and push the chart
            `fga-topology-operator` (OCI, `ghcr.io/kraftr/charts`).
        ```
        with
        ```
            `ghcr.io/kraftr/fga-topology-operator:vX.Y.Z`; `make helm-chart
            IMG=ghcr.io/kraftr/fga-topology-operator:vX.Y.Z` (which runs
            `build-installer`; attach `dist/install.yaml`); `helm package dist/chart
            --version X.Y.Z --app-version vX.Y.Z`; `helm push` to
            `oci://ghcr.io/kraftr/charts`. The workflow has `permissions: packages:
            write`.
        ```

### [Issue 14] [`implementation-readiness`, `codebase-details`, `style`] - Severity: Major
*   **Affected Scope:** item 3 (lines 1102, 1112-1113), Verification Plan (lines 1658-1660)
*   **Discrepancy Description:** The coverage gate has no mechanism, and it would break phase 1 because the packages it checks do not exist yet.
*   **Rationale:** Phase 1 cannot reach its checkpoint.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The fix adds a separate `make coverage` target and a named script that sums statements per package from `cover.out`. The gate starts in phase 3 (E39 in Issue 15). It also fixes Nit 30 ("statement coverage", and reason coverage described as a review checklist item).
*   ***Proposed Edit:***
    *   **E39a.** Location: line 1102. Change: replace `##### 3. \`Makefile\` (Create, generated then modified)` with `##### 3. \`Makefile\` (Create, generated then modified), \`hack/check-coverage.sh\` (Create)`.
    *   **E39b.** Location: item 3, lines 1112-1113. Change: replace
        ```
            *   `test` also writes `cover.out` and fails when coverage of the packages
                listed in the Verification Plan is below 85%.
        ```
        with
        ```
            *   `coverage`: after `test`, runs `hack/check-coverage.sh cover.out 85
                internal/model internal/tuples internal/status internal/publish`. The
                script reads the `cover.out` lines (`file:range statements count`),
                sums statements per package, and fails when a listed package is
                below 85% statement coverage or has no lines. Used from phase 3 on
                and in CI.
        ```
    *   **E39c.** Location: lines 1658-1660. Change: replace
        ```
        *   **Test Coverage Requirement**: 85% line coverage on `internal/model`,
            `internal/tuples`, `internal/status`, `internal/publish`, enforced by
            `make test`; every condition reason covered by at least one envtest case.
        ```
        with
        ```
        *   **Test Coverage Requirement**: 85% statement coverage on
            `internal/model`, `internal/tuples`, `internal/status`,
            `internal/publish`, enforced by `make coverage`; one envtest case per row
            of "Condition reasons" (a review checklist item, not checked by a tool).
        ```

### [Issue 15] [`implementation-readiness`, `codebase-details`] - Severity: Major
*   **Affected Scope:** lines 1075-1086 (phases)
*   **Discrepancy Description:** The scaffold commands create files that belong to later phases. Phase 1 cannot pass, because the scaffolded controller tests create empty objects that the new schema rejects.
*   **Rationale:** The phase checkpoints are not achievable.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The fix says which scaffolded files phase 1 leaves untouched and which it deletes (the controller tests). Items 37 and 38 move into phase 1, where `make manifests` produces them, and the Helm plugin moves to phase 6.
*   ***Proposed Edit:***
    *   **E40a.** Location: lines 1078-1086. Change: replace
        ```
        1.  Scaffold, API types and schema tests (items 1-15, 35, 36): `make manifests
            generate build test`.
        2.  OpenFGA client and fake (items 24-30): `make test`.
        3.  Domain packages (items 31-34): `make test`.
        4.  Controllers in order server, store, model, tuple set (items 16-23):
            `make test`.
        5.  Remaining manifests (items 37-41): `make build-installer`.
        6.  Helm chart (item 42): `make helm-lint`.
        7.  e2e, CI and documentation (items 43-54): `make test-e2e`.
        ```
        with
        ```
        1.  Scaffold, API types and schema tests. Run the commands above. The
            scaffolded `cmd/main.go` (item 16), controllers (items 18-21) and
            `internal/controller/suite_test.go` (item 22) stay as generated until
            phase 4. The scaffolded `*_controller_test.go` files are deleted, because
            their empty objects fail the new schema rules, and are recreated in
            phase 4 (item 23). Write items 1-15, 35 and 36; `make manifests`
            produces items 37 and 38 from the scaffold markers. Checkpoint: `make
            manifests generate build test`.
        2.  OpenFGA client and fake (items 24-30): `make test`.
        3.  Domain packages (items 31-34): `make test coverage`.
        4.  Controllers in order server, store, model, tuple set (items 16-23); the
            RBAC markers move to `cmd/main.go`, so item 38 is regenerated: `make
            manifests test coverage`.
        5.  Remaining manifests (items 39-41): `make build-installer`.
        6.  Helm chart (item 42): `make helm-chart helm-lint`.
        7.  e2e, CI and documentation (items 43-54): `make test-e2e api-docs`.
        ```

### [Issue 16] [`implementation-readiness`, `codebase-details`] - Severity: Major
*   **Affected Scope:** items 26-28, 32, 34, 36
*   **Discrepancy Description:** Envtest suites, several test files and the fixtures are missing from the file list. Some tests need garbage collection, which envtest does not run.
*   **Rationale:** Files the implementer must create are unlisted, and some tests cannot pass.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The fix lists the suites and test files, and names the golden files. Item 34's tests are rewritten so none relies on garbage collection. The same rewrite splits the ConfigMap errors (Issue 1), states `Publish`'s types (Nit 26) and replaces the arrows (Nit 32). The errors and factory tests are in E16 and E11.
*   ***Proposed Edit:***
    *   **E41.** Location: line 1449 (heading of item 34). Change: replace `##### 34. \`internal/publish/configmap.go\`, \`internal/publish/configmap_test.go\` (Create)` with `##### 34. \`internal/publish/configmap.go\`, \`internal/publish/configmap_test.go\`, \`internal/publish/suite_test.go\` (Create)`.
    *   **E42.** Location: item 34, lines 1452-1462. Change: replace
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
        with
        ```
        *   **Proposed Changes**: `Publish(ctx, c client.Client, apiReader
            client.Reader, owner client.Object, name string, data map[string]string)
            error`: cached `Get`; on NotFound, `apiReader.Get`.
            *   NotFound in both: server-side apply, field manager
                `fga-topology-operator`, not forced. An apply conflict returns
                `ErrApplyConflict` (reason `ConfigMapApplyConflict`, retried).
            *   Found with a controller `ownerReference` whose UID is the owner's:
                server-side apply with `client.ForceOwnership`.
            *   Found otherwise: `ErrForeignConfigMap` (reason `ConfigMapConflict`),
                no write.

            Tests use envtest with their own `suite_test.go`. Envtest runs no garbage
            collector, so no test relies on a deletion:
            *   an unlabeled ConfigMap with the same name gives
                `ErrForeignConfigMap` and gets no `ownerReference` or label;
            *   a labeled ConfigMap owned by another CR gives `ErrForeignConfigMap`;
            *   an own ConfigMap edited by hand is restored;
            *   a ConfigMap whose `ownerReference` carries the UID of an older CR
                with the same name gives `ErrForeignConfigMap`;
            *   with an `apiReader` stub that returns NotFound for a ConfigMap that
                exists, `Publish` returns `ErrApplyConflict`.
        ```
    *   **E43.** Location: line 1477 (heading of item 36). Change: replace `##### 36. \`api/v1alpha1/validation_test.go\` (Create)` with `##### 36. \`api/v1alpha1/validation_test.go\`, \`api/v1alpha1/suite_test.go\` (Create)`.
    *   **E44.** Location: item 32, lines 1436-1437. Change: replace
        ```
            whitespace and comment changes in DSL do not change the hash; golden hashes
            in `testdata/` catch unintended changes after a library upgrade.
        ```
        with
        ```
            whitespace and comment changes in DSL do not change the hash; golden hashes
            in `internal/model/testdata/golden.json` (inputs `shop.fga`, `shop.json`
            and `shop-no-schema-version.json` in the same directory) catch unintended
            changes after a library upgrade.
        ```

### [Issue 17] [`implementation-readiness`] - Severity: Major
*   **Affected Scope:** item 39 (lines 1506-1508)
*   **Discrepancy Description:** The verbs of the tenant roles are not given, and the final role names after the `namePrefix` are not stated.
*   **Rationale:** A security decision is left to the implementer.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The finding is valid. The fix gives the verbs and the final names, and removes the deleted role files from the kustomization, which also covers part of Issue 21.
*   ***Proposed Edit:***
    *   **E45.** Location: item 39, lines 1506-1509. Change: replace
        ```
        *   **Proposed Changes**: `openfga-edit` and `openfga-view` with aggregation
            labels, covering the four kinds. Added to the kustomization. The generated
            `config/rbac/fga{server,store,model,tupleset}_{admin,editor,viewer}_role.yaml`
            are deleted. Kept as generated: `role_binding.yaml`, `service_account.yaml`,
        ```
        with
        ```
        *   **Proposed Changes**: `openfga-edit` (verbs `get, list, watch, create,
            update, patch, delete, deletecollection`) and `openfga-view` (`get, list,
            watch`), with aggregation labels, on the main resources of the four
            kinds, not `/status`. Added to the kustomization; after the
            `config/default` `namePrefix` they are named
            `fga-topology-operator-openfga-edit` and
            `fga-topology-operator-openfga-view` (aggregation uses the labels, not the
            names). The generated
            `config/rbac/fga{server,store,model,tupleset}_{admin,editor,viewer}_role.yaml`
            are deleted and removed from `config/rbac/kustomization.yaml`. Kept as
            generated: `role_binding.yaml`, `service_account.yaml`,
        ```

### [Issue 18] [`implementation-readiness`, `codebase-details`] - Severity: Major
*   **Affected Scope:** item 16 (lines 1231-1232), RBAC table (line 616)
*   **Discrepancy Description:** The pinned controller-runtime may deprecate `GetEventRecorderFor`, whose replacement writes `events.k8s.io` Events.
*   **Rationale:** `make lint` could fail on SA1019, or the recorder could lack permissions.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The controller-runtime version comes from the pinned scaffold, so the fix gives a fixed rule instead of a guess: use `GetEventRecorderFor` unless the pinned version deprecates it, then use its documented replacement. RBAC grants events in both API groups, so the permissions hold either way, and the e2e RBAC table checks them.
*   ***Proposed Edit:***
    *   **E46.** Location: line 616. Change: replace
        ```
            | `""` | `events` | create, patch |
        ```
        with
        ```
            | `""` | `events` | create, patch |
            | `events.k8s.io` | `events` | create, patch |
        ```
    *   **E47.** Location: line 620. Change: replace `Secrets have no \`list\`, \`watch\` or write verb. Leader election uses a` with `Secrets have no \`list\`, \`watch\` or write verb. Events are granted in both API groups so either recorder API of item 16 works. Leader election uses a`.
    *   **E48.** Location: item 16, lines 1231-1233. Change: replace
        ```
            (a cache miss is confirmed through `APIReader`, item 34). The manager's
            `APIReader` and an event recorder (`mgr.GetEventRecorderFor`) are passed to
            every reconciler; the `APIReader` also goes to `internal/publish`. Register
        ```
        with
        ```
            (a cache miss is confirmed through `APIReader`, item 34). The manager's
            `APIReader` and an event recorder are passed to every reconciler; the
            `APIReader` also goes to `internal/publish`. The recorder comes from
            `mgr.GetEventRecorderFor`, or from its documented replacement if the
            controller-runtime version pinned by the scaffold deprecates it, so `make
            lint` raises no SA1019. Register
        ```

### [Issue 19] [`codebase-details`] - Severity: Major
*   **Affected Scope:** item 28 (lines 1390-1397)
*   **Discrepancy Description:** Metric series of deleted objects are never removed, so the staleness alert fires for every deleted object.
*   **Rationale:** A false alert.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The finding is valid: without finalizers, the NotFound branch of each reconciler is the only cleanup point. The fix also defines the metric label values (Nit 28).
*   ***Proposed Edit:***
    *   **E49.** Location: line 1390 (heading of item 28). Change: replace `##### 28. \`internal/openfga/metrics.go\` (Create)` with `##### 28. \`internal/openfga/metrics.go\`, \`internal/openfga/metrics_test.go\` (Create)`.
    *   **E50.** Location: item 28, lines 1393-1397. Change: replace
        ```
        *   **Proposed Changes**: `fga_topology_operator_requests_total{server, method,
            code}`, incremented by a wrapper around `Client`, and
            `fga_topology_operator_last_success_timestamp_seconds{kind, namespace, name}`
            with a `RecordSuccess(kind, namespace, name)` helper that reconcilers call
            on `Ready=True`.
        ```
        with
        ```
        *   **Proposed Changes**: `fga_topology_operator_requests_total{server, method,
            code}` (`server` = `<namespace>/<name>` of the `FGAServer`; `code` = the
            HTTP status, or `transport`), incremented by a wrapper around `Client`,
            and `fga_topology_operator_last_success_timestamp_seconds{kind,
            namespace, name}` with a `RecordSuccess(kind, namespace, name)` helper
            that reconcilers call on `Ready=True`, and `Forget(kind, namespace,
            name)`, which calls `DeleteLabelValues`. Each reconciler calls `Forget`
            when its object is NotFound, so deleted objects do not trigger the
            staleness alert. `metrics_test.go` covers both.
        ```

### [Issue 20] [`codebase-details`, `style`] - Severity: Major
*   **Affected Scope:** V5 (lines 174-175), items 43-44, Verification Plan (lines 1661-1662)
*   **Discrepancy Description:** The e2e run uses the memory datastore, so it never exercises the SQL round-trip that V5 depends on. V5 also claims a confirmation that does not exist yet.
*   **Rationale:** An unsupported claim, and the risky path is never tested.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The e2e run switches to a Postgres datastore and V5 says "to be confirmed". The chart repository URL and its value names need checking when item 44 is written.
*   ***Proposed Edit:***
    *   **E51.** Location: lines 174-175. Change: replace
        ```
            message itself. Consequence, checked by source reading and confirmed by the
            e2e check in item 43: a model read back from the server is expected to hash
        ```
        with
        ```
            message itself. Consequence, checked by source reading and to be confirmed
            by the e2e check in item 43 (Postgres datastore): a model read back from the
            server is expected to hash
        ```
    *   **E52.** Location: item 43, lines 1553-1555. Change: replace
        ```
            are removed (no webhook; the ServiceMonitor is optional). Install OpenFGA
            v1.10.0 with the official Helm chart (memory datastore, values in item
            44), install the operator from `dist/chart`, then:
        ```
        with
        ```
            are removed (no webhook; the ServiceMonitor is optional). Install OpenFGA
            v1.10.0 with the official Helm chart (repository
            `https://openfga.github.io/helm-charts`), with a Postgres datastore from
            the chart's bundled PostgreSQL so the SQL round-trip of V5 is exercised
            (values in item 44); install the operator from `dist/chart`, then:
        ```
    *   **E53.** Location: item 44, line 1567 and lines 1570-1572. Change: replace `\`cuj4-revoke.yaml\`, \`openfga-values.yaml\` (Create)` with `\`cuj4-revoke.yaml\`, \`cuj5-preview-42.yaml\`, \`openfga-values.yaml\` (Create)`, and replace
        ```
            (`busybox` printing its env), and OpenFGA Helm values (image tag
            `v1.10.0`, memory datastore, preshared key).
        ```
        with
        ```
            (`busybox` printing its env), and OpenFGA Helm values (image tag
            `v1.10.0`, `datastore.engine: postgres` with the bundled PostgreSQL,
            preshared key). CUJ 3 reuses the CUJ 1 files.
        ```
    *   **E54.** Location: lines 1661-1662. Change: replace
        ```
        *   **E2E/Integration**: `make test-e2e` on kind (Kubernetes 1.30) against
            OpenFGA v1.10.0 (CUJ 1 to 5, V4, V5, RBAC check).
        ```
        with
        ```
        *   **E2E/Integration**: `make test-e2e` on kind (Kubernetes 1.30) against
            OpenFGA v1.10.0 with a Postgres datastore (CUJ 1 to 5, V4, V5, RBAC
            check).
        ```

### [Issue 21] [`style`, `codebase-details`] - Severity: Major
*   **Affected Scope:** lines 1053-1054, item headings
*   **Discrepancy Description:** The definition of "generated" is too narrow, and the headings mix "edited" and "modified". Labels in a heading that lists several files are ambiguous, and the role files are not removed from the kustomization.
*   **Rationale:** Implementers cannot tell which action applies to which file.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** A full legend that maps every label already in use avoids rewriting about 15 headings. It also covers Nit 34 (bare file names) and names every generator. The kustomization part is in E45.
*   ***Proposed Edit:***
    *   **E55.** Location: lines 1053-1054. Change: replace
        ```
        Files marked "generated" come from Kubebuilder or `controller-gen` and are then
        edited as described. Paths are relative to the repository root.
        ```
        with
        ```
        Labels on file headings: "Create" alone means written by hand; "generated"
        means the output of a generator (Kubebuilder, the `helm/v2-alpha` plugin,
        `controller-gen`, `crd-ref-docs` or `go mod`), kept as is; "generated then
        edited" (also written "generated then modified") means generated, then
        changed as described. In a heading that lists several files, the label
        applies to each file unless the text says otherwise, and a bare file name
        is in the directory of the preceding path. Paths are relative to the
        repository root.
        ```

### [Issue 22] [`implementation-readiness`, `codebase-details`, `style`] - Severity: Nit
*   **Affected Scope:** lines 1056-1071
*   **Discrepancy Description:** Versions of Go, `x/oauth2`, `ulid`, `cli-utils`, `crd-ref-docs`, `helm`, `kind` and the OpenFGA chart are not pinned.
*   **Rationale:** Builds cannot be reproduced.
*   ***AI Suggestion:*** DECLINE
*   ***Justification:*** This is a Nit. The exact versions need a lookup that has not been done, and writing guessed versions would be worse than leaving the pins to the Makefile variables. Pin them when phase 1 creates `go.mod` and the Makefile.
*   ***Proposed Edit:*** none.

### [Issue 23] [`implementation-readiness`, `codebase-details`] - Severity: Nit
*   **Affected Scope:** item 41
*   **Discrepancy Description:** The example admission policy has no parameter contract, and the sample preshared-key Secret is missing.
*   **Rationale:** The example would be incomplete.
*   ***AI Suggestion:*** DECLINE
*   ***Justification:*** This is a Nit about an example that is not installed by default. It can be written with the file.
*   ***Proposed Edit:*** none.

### [Issue 24] [`codebase-details`] - Severity: Nit
*   **Affected Scope:** items 37, 40, 42
*   **Discrepancy Description:** Globs are used where the file names are knowable.
*   **Rationale:** This conflicts with the readiness standard.
*   ***AI Suggestion:*** DECLINE
*   ***Justification:*** These files are all generated, and V8 and V9 state what the generators produce. Listing them would only repeat generator output.
*   ***Proposed Edit:*** none.

### [Issue 25] [`codebase-details`] - Severity: Nit
*   ***AI Suggestion:*** PROPOSE FIX. The empty-slice wording is in E10.

### [Issue 26] [`codebase-details`, `style`] - Severity: Nit
*   **Discrepancy Description:** The plan does not name the `openfga/language` function, the property-test library, or the `Publish` types.
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The fix is one line per item. `testing/quick` (E22) and the `Publish` types (E42) are already covered. Check the name `TransformDSLToProto` when the item is written.
*   ***Proposed Edit:***
    *   **E56.** Location: item 31, lines 1425-1426. Change: replace
        ```
        *   **Proposed Changes**: `Compile(dsl, json *string)
            (*openfgav1.AuthorizationModel, error)`, which sets an empty
        ```
        with
        ```
        *   **Proposed Changes**: `Compile(dsl, json *string)
            (*openfgav1.AuthorizationModel, error)` (DSL through
            `transformer.TransformDSLToProto`, JSON through `protojson.Unmarshal`),
            which sets an empty
        ```

### [Issue 27] [`codebase-details`, `implementation-readiness`] - Severity: Nit
*   ***AI Suggestion:*** PROPOSE FIX (partial). `packages: write` and the chart version command are in E38. Image platforms and the kind image digest are declined; they are decided when the workflow is written.

### [Issue 28] [`implementation-readiness`, `style`] - Severity: Nit
*   ***AI Suggestion:*** PROPOSE FIX (partial). The `clientCredentials` markers are in E25, the UTF-8 truncation in E5, and the metric labels in E50. The file that converts `TupleKey` is declined: item 24 already says that controllers convert.

### [Issue 29] [`style`, `implementation-readiness`] - Severity: Nit
*   ***AI Suggestion:*** PROPOSE FIX (partial). The `api-docs` clean-tree check is in E37 and phase 7 in E40a. Rearranging the section headings is declined, because the phase list now names the items explicitly.

### [Issue 30] [`style`] - Severity: Nit
*   ***AI Suggestion:*** PROPOSE FIX. Covered by E39c.

### [Issue 31] [`style`] - Severity: Nit
*   ***AI Suggestion:*** PROPOSE FIX. Covered by E33.

### [Issue 32] [`style`] - Severity: Nit
*   ***AI Suggestion:*** PROPOSE FIX
*   ***Justification:*** The item 11 wording is in E26 and the arrows in E42. Two one-line edits remain.
*   ***Proposed Edit:***
    *   **E57.** Location: item 19, lines 1269-1270. Change: replace `objects with the same key, so a newer store leaves \`StoreIdConflict\`` with `objects with the same key, so a newer store clears \`StoreIdConflict\``.
    *   **E58.** Location: item 41, line 1527. Change: replace `\`FGATupleSet\` only when every \`user\` of type \`user\` is lowercase and in an` with `\`FGATupleSet\` only when every \`user\` field whose type prefix is \`user:\` is lowercase and in an`.

### [Issue 33] [`style`] - Severity: Nit
*   ***AI Suggestion:*** PROPOSE FIX. `resolve.go` is in E9/E10 and `secretsHash` in E12.

### [Issue 34] [`style`] - Severity: Nit
*   ***AI Suggestion:*** PROPOSE FIX. Covered by the legend in E55.

### [Issue 35] [`style`] - Severity: Nit
*   ***AI Suggestion:*** PROPOSE FIX. Covered by E53.

### ["Unverifiable claims" list] [`codebase-details`] - not a counted finding
*   ***AI Suggestion:*** CONTEST
*   ***Justification:*** The claims in question are the Kubebuilder v4.16.0 scaffold, `helm/v2-alpha`, controller-tools v0.23.0, go-sdk v0.8.4 and its #276 fix, `ClientWriteOptions.Conflict` since v0.7.3, the conflict options in OpenFGA v1.10.0, and the `ListStores` name filter since v1.8.3. The document cites evidence for each, with tag, commit, file or PR, in V1, V2 and V6-V10. Those items were checked against the source on 2026-12-07. The reviewer had no web access, so "could not confirm" reflects its tools, not missing evidence.
    - **Two claims have no V-item:** `openfga/language` v0.3.2 is cited in V12 only for the modular-model functions, and the default go-sdk token path is no longer relied on after E13.
*   ***Proposed Edit:*** none.

## Summary

| Issue | Severity | Suggestion | Edits |
| --- | --- | --- | --- |
| 1 Condition-reason table | Blocker | PROPOSE FIX | E1-E5 |
| 2 Outage behaviour | Major | PROPOSE FIX | E6 (+E3, E5) |
| 3 depguard vs e2e | Major | PROPOSE FIX | E7, E8 |
| 4 Credentials, factory, resolver | Major | PROPOSE FIX | E9-E12 |
| 5 Secret failures | Major | PROPOSE FIX | via E1, E3, E10, E33 |
| 6 Token path | Major | PROPOSE FIX | E13-E15 |
| 7 Unknown fields | Major | PROPOSE FIX | via E14, E15 |
| 8 Error classification | Major | PROPOSE FIX | E16-E19 |
| 9 Fake scenarios | Major | PROPOSE FIX | E20 (+E33) |
| 10 Empty writes | Major | PROPOSE FIX | E21, E22 |
| 11 Schema markers and rules | Major | PROPOSE FIX | E23-E29 |
| 12 Store ID change | Major | PROPOSE FIX | E30, E31, E33 |
| 13 Helm regeneration | Major | PROPOSE FIX | E34-E38 |
| 14 Coverage gate | Major | PROPOSE FIX | E39a-E39c |
| 15 Phases vs scaffold | Major | PROPOSE FIX | E40a |
| 16 Missing test files, GC | Major | PROPOSE FIX | E41-E44 (+E11, E16, E49) |
| 17 Tenant roles | Major | PROPOSE FIX | E45 |
| 18 Event recorder | Major | PROPOSE FIX | E46-E48 |
| 19 Metric cleanup | Major | PROPOSE FIX | E49, E50 |
| 20 e2e on SQL | Major | PROPOSE FIX | E51-E54 |
| 21 File labels | Major | PROPOSE FIX | E55 (+E45) |
| 22 Version pins | Nit | DECLINE | none |
| 23 Admission policy contract | Nit | DECLINE | none |
| 24 Globs | Nit | DECLINE | none |
| 25 `storeKey` empty slice | Nit | PROPOSE FIX | via E10 |
| 26 Library names | Nit | PROPOSE FIX | E56 (+E22, E42) |
| 27 Release details | Nit | PROPOSE FIX (partial) | via E38 |
| 28 Small details | Nit | PROPOSE FIX (partial) | via E5, E25, E50 |
| 29 Phases, API docs in CI | Nit | PROPOSE FIX (partial) | via E37, E40a |
| 30 Statement coverage | Nit | PROPOSE FIX | via E39c |
| 31 Test list lead-in | Nit | PROPOSE FIX | via E33 |
| 32 Wording | Nit | PROPOSE FIX | E57, E58 (+E26, E42) |
| 33 Names | Nit | PROPOSE FIX | via E10, E12 |
| 34 Bare file names | Nit | PROPOSE FIX | via E55 |
| 35 e2e fixtures | Nit | PROPOSE FIX | via E53 |
| Unverifiable claims list | (not counted) | CONTEST | none |

**Count of text replacements:** E1 to E58 make 57 edit entries:
- E17-E19 are one replacement;
- E32 has no change of its own;
- E39 is split into a/b/c;
- E40 has only E40a.

Because E53 holds two replacements, the document gets 58 find-and-replace operations in all.
