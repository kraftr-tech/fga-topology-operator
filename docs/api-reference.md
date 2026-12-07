# API Reference

## Packages
- [openfga.kraftr.io/v1alpha1](#openfgakraftriov1alpha1)


## openfga.kraftr.io/v1alpha1

Package v1alpha1 contains API Schema definitions for the openfga v1alpha1 API group.

### Resource Types
- [FGAModel](#fgamodel)
- [FGAServer](#fgaserver)
- [FGAStore](#fgastore)
- [FGATupleSet](#fgatupleset)



#### ClientCredentialsAuth



ClientCredentialsAuth authenticates with the OIDC client-credentials flow.



_Appears in:_
- [ServerAuth](#serverauth)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `tokenIssuer` _string_ | tokenIssuer is the token issuer. When it is a URL with a path, it is used<br />as the token URL; otherwise `/oauth/token` is appended (for example<br />`https://issuer.example.com` gives `https://issuer.example.com/oauth/token`).<br />A value without a scheme is treated as `https://`. |  | MinLength: 1 <br />Required: \{\} <br /> |
| `audience` _string_ | audience sent as the `audience` parameter of the token request. |  | Optional: \{\} <br /> |
| `clientId` _string_ | clientId of the operator's OIDC client. |  | MinLength: 1 <br />Required: \{\} <br /> |
| `clientSecretRef` _[SecretKeySelector](#secretkeyselector)_ | clientSecretRef selects the client secret in a Secret of the same namespace. |  | Required: \{\} <br /> |
| `scopes` _string array_ | scopes requested with the token. |  | Optional: \{\} <br /> |


#### ConfigMapTarget



ConfigMapTarget names the ConfigMap the operator publishes.



_Appears in:_
- [PublishConnection](#publishconnection)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `name` _string_ | name of the ConfigMap, created in the namespace of the object. The<br />operator refuses to write a ConfigMap it does not own. |  | MaxLength: 253 <br />MinLength: 1 <br />Pattern: `^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$` <br />Required: \{\} <br /> |


#### FGAModel



FGAModel is one immutable authorization model version of a store.





| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `openfga.kraftr.io/v1alpha1` | | |
| `kind` _string_ | `FGAModel` | | |
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.30/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  | Optional: \{\} <br /> |
| `spec` _[FGAModelSpec](#fgamodelspec)_ | spec defines the desired state of FGAModel |  | Required: \{\} <br /> |
| `status` _[FGAModelStatus](#fgamodelstatus)_ | status defines the observed state of FGAModel |  | Optional: \{\} <br /> |


#### FGAModelSpec



FGAModelSpec is one immutable authorization model version.



_Appears in:_
- [FGAModel](#fgamodel)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `storeRef` _[LocalObjectReference](#localobjectreference)_ | storeRef names an FGAStore in the same namespace. |  | Required: \{\} <br /> |
| `dsl` _string_ | dsl is the model in the OpenFGA DSL. |  | MaxLength: 262144 <br />Optional: \{\} <br /> |
| `json` _string_ | json is the model in the OpenFGA JSON format<br />(schema_version, type_definitions, conditions). |  | MaxLength: 262144 <br />Optional: \{\} <br /> |
| `publishConnection` _[PublishConnection](#publishconnection)_ | publishConnection publishes FGA_API_URL, FGA_STORE_ID and FGA_MODEL_ID. |  | Optional: \{\} <br /> |


#### FGAModelStatus



FGAModelStatus is the observed state of an FGAModel.



_Appears in:_
- [FGAModel](#fgamodel)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `observedGeneration` _integer_ | observedGeneration is the generation of the last completed pass. |  | Optional: \{\} <br /> |
| `storeId` _string_ | storeId is the store the model was published to. |  | Optional: \{\} <br /> |
| `modelId` _string_ | modelId is the published authorization model ID. |  | Optional: \{\} <br /> |
| `modelHash` _string_ | modelHash is the sha256 of the compiled model. |  | Optional: \{\} <br /> |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.30/#condition-v1-meta) array_ | conditions: Ready, Reconciling, Stalled and ServerReachable. |  | Optional: \{\} <br /> |


#### FGAServer



FGAServer is a connection to an existing OpenFGA server (v1.10.0 or later).





| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `openfga.kraftr.io/v1alpha1` | | |
| `kind` _string_ | `FGAServer` | | |
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.30/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  | Optional: \{\} <br /> |
| `spec` _[FGAServerSpec](#fgaserverspec)_ | spec defines the desired state of FGAServer |  | Required: \{\} <br /> |
| `status` _[FGAServerStatus](#fgaserverstatus)_ | status defines the observed state of FGAServer |  | Optional: \{\} <br /> |


#### FGAServerSpec



FGAServerSpec is a connection to an existing OpenFGA server.



_Appears in:_
- [FGAServer](#fgaserver)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `endpoint` _string_ | endpoint is the URL the operator uses to reach the OpenFGA HTTP API. |  | MaxLength: 2048 <br />Pattern: `^https?://\S+$` <br />Required: \{\} <br /> |
| `clientEndpoint` _string_ | clientEndpoint is the URL published to consumers as FGA_API_URL.<br />Defaults to endpoint. |  | MaxLength: 2048 <br />Pattern: `^https?://\S+$` <br />Optional: \{\} <br /> |
| `tls` _[ServerTLS](#servertls)_ | tls configures the CA trusted for the server and the token issuer. |  | Optional: \{\} <br /> |
| `auth` _[ServerAuth](#serverauth)_ | auth is the authentication method. Exactly one method must be set. |  | Required: \{\} <br /> |


#### FGAServerStatus



FGAServerStatus is the observed state of an FGAServer.



_Appears in:_
- [FGAServer](#fgaserver)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `observedGeneration` _integer_ | observedGeneration is the generation of the last completed pass. |  | Optional: \{\} <br /> |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.30/#condition-v1-meta) array_ | conditions: Ready, Reconciling, Stalled and ServerReachable. |  | Optional: \{\} <br /> |


#### FGAStore



FGAStore owns one OpenFGA store.





| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `openfga.kraftr.io/v1alpha1` | | |
| `kind` _string_ | `FGAStore` | | |
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.30/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  | Optional: \{\} <br /> |
| `spec` _[FGAStoreSpec](#fgastorespec)_ | spec defines the desired state of FGAStore |  | Required: \{\} <br /> |
| `status` _[FGAStoreStatus](#fgastorestatus)_ | status defines the observed state of FGAStore |  | Optional: \{\} <br /> |


#### FGAStoreSpec



FGAStoreSpec declares the owner of one OpenFGA store.



_Appears in:_
- [FGAStore](#fgastore)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `serverRef` _[LocalObjectReference](#localobjectreference)_ | serverRef names an FGAServer in the same namespace. Immutable. |  | Required: \{\} <br /> |
| `name` _string_ | name of the store on the server, 3 to 64 characters as OpenFGA<br />requires. Immutable. |  | MaxLength: 64 <br />MinLength: 3 <br />Pattern: `^[a-zA-Z0-9\s.\-/^_&@]\{3,64\}$` <br />Required: \{\} <br /> |
| `storeId` _string_ | storeId pins the store ID. Leave it empty on the first install: the<br />operator creates the store and reports the ID to copy here in the<br />StoreIdNotPinned condition. Once set it cannot change. |  | Pattern: `^[0-9A-HJKMNP-TV-Z]\{26\}$` <br />Optional: \{\} <br /> |
| `publishConnection` _[PublishConnection](#publishconnection)_ | publishConnection publishes FGA_API_URL and FGA_STORE_ID. |  | Optional: \{\} <br /> |


#### FGAStoreStatus



FGAStoreStatus is the observed state of an FGAStore.



_Appears in:_
- [FGAStore](#fgastore)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `observedGeneration` _integer_ | observedGeneration is the generation of the last completed pass. |  | Optional: \{\} <br /> |
| `storeId` _string_ | storeId is the ID of the store on the server. |  | Optional: \{\} <br /> |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.30/#condition-v1-meta) array_ | conditions: Ready, Reconciling, Stalled, ServerReachable and StoreIdNotPinned. |  | Optional: \{\} <br /> |


#### FGATupleSet



FGATupleSet declares up to 50 bootstrap tuples written against one model version.





| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `openfga.kraftr.io/v1alpha1` | | |
| `kind` _string_ | `FGATupleSet` | | |
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.30/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  | Optional: \{\} <br /> |
| `spec` _[FGATupleSetSpec](#fgatuplesetspec)_ | spec defines the desired state of FGATupleSet |  | Required: \{\} <br /> |
| `status` _[FGATupleSetStatus](#fgatuplesetstatus)_ | status defines the observed state of FGATupleSet |  | Optional: \{\} <br /> |


#### FGATupleSetSpec



FGATupleSetSpec declares bootstrap tuples written against one model version.



_Appears in:_
- [FGATupleSet](#fgatupleset)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `modelRef` _[LocalObjectReference](#localobjectreference)_ | modelRef names an FGAModel in the same namespace. The tuples are<br />written to its store and validated against its model. |  | Required: \{\} <br /> |
| `tuples` _[TupleKey](#tuplekey) array_ | tuples to keep on the server. Removing a tuple from this list deletes<br />it from the server, unless another FGATupleSet of the store declares it. |  | MaxItems: 50 <br />Optional: \{\} <br /> |


#### FGATupleSetStatus



FGATupleSetStatus is the observed state of an FGATupleSet.



_Appears in:_
- [FGATupleSet](#fgatupleset)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `observedGeneration` _integer_ | observedGeneration is the generation of the last completed pass. |  | Optional: \{\} <br /> |
| `storeId` _string_ | storeId the tuples were written to. |  | Optional: \{\} <br /> |
| `modelId` _string_ | modelId the tuples were validated against. |  | Optional: \{\} <br /> |
| `applied` _[TupleKey](#tuplekey) array_ | applied is the list of declared tuples at the last successful Write. |  | MaxItems: 50 <br />Optional: \{\} <br /> |
| `appliedCount` _integer_ | appliedCount is len(applied). |  | Optional: \{\} <br /> |
| `conditions` _[Condition](https://kubernetes.io/docs/reference/generated/kubernetes-api/v1.30/#condition-v1-meta) array_ | conditions: Ready, Reconciling, Stalled and ServerReachable. |  | Optional: \{\} <br /> |


#### LocalObjectReference



LocalObjectReference references an object of a known kind in the same namespace.



_Appears in:_
- [FGAModelSpec](#fgamodelspec)
- [FGAStoreSpec](#fgastorespec)
- [FGATupleSetSpec](#fgatuplesetspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `name` _string_ | name of the referenced object. |  | MaxLength: 253 <br />MinLength: 1 <br />Required: \{\} <br /> |


#### NoAuth



NoAuth selects unauthenticated access to the OpenFGA server.



_Appears in:_
- [ServerAuth](#serverauth)



#### PresharedKeyAuth



PresharedKeyAuth authenticates with an OpenFGA preshared key, sent as
`Authorization: Bearer <key>`.



_Appears in:_
- [ServerAuth](#serverauth)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `secretRef` _[SecretKeySelector](#secretkeyselector)_ | secretRef selects the key in a Secret of the same namespace. |  | Required: \{\} <br /> |


#### PublishConnection



PublishConnection says where the operator publishes connection details for consumers.



_Appears in:_
- [FGAModelSpec](#fgamodelspec)
- [FGAStoreSpec](#fgastorespec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `configMap` _[ConfigMapTarget](#configmaptarget)_ | configMap, when set, is a ConfigMap kept up to date with the connection<br />details (FGA_API_URL, FGA_STORE_ID, and FGA_MODEL_ID for a model). It is<br />deleted with the object that publishes it. |  | Optional: \{\} <br /> |


#### SecretKeySelector



SecretKeySelector selects one key of a Secret in the namespace of the object
that references it.



_Appears in:_
- [ClientCredentialsAuth](#clientcredentialsauth)
- [PresharedKeyAuth](#presharedkeyauth)
- [ServerTLS](#servertls)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `name` _string_ | name of the Secret, in the same namespace as the referencing object. |  | MaxLength: 253 <br />MinLength: 1 <br />Required: \{\} <br /> |
| `key` _string_ | key in the Secret's data. |  | MaxLength: 253 <br />MinLength: 1 <br />Required: \{\} <br /> |


#### ServerAuth



ServerAuth is the authentication method used to call the OpenFGA server.
Exactly one method must be set.



_Appears in:_
- [FGAServerSpec](#fgaserverspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `none` _[NoAuth](#noauth)_ | none disables authentication. |  | Optional: \{\} <br /> |
| `presharedKey` _[PresharedKeyAuth](#presharedkeyauth)_ | presharedKey authenticates with a preshared key. |  | Optional: \{\} <br /> |
| `clientCredentials` _[ClientCredentialsAuth](#clientcredentialsauth)_ | clientCredentials authenticates with the OIDC client-credentials flow. |  | Optional: \{\} <br /> |


#### ServerTLS



ServerTLS configures TLS towards the OpenFGA server.



_Appears in:_
- [FGAServerSpec](#fgaserverspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `caSecretRef` _[SecretKeySelector](#secretkeyselector)_ | caSecretRef selects a PEM bundle of CAs.<br />when set, only these CAs are trusted for the server and the token issuer.<br />When unset, the system roots are used. |  | Optional: \{\} <br /> |


#### TupleKey



TupleKey is one relationship tuple without a condition.



_Appears in:_
- [FGATupleSetSpec](#fgatuplesetspec)
- [FGATupleSetStatus](#fgatuplesetstatus)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `user` _string_ | user is `type:id`, `type:*` or `type:id#relation`. |  | MaxLength: 512 <br />MinLength: 1 <br />Pattern: `^[^\s:#@]+:(\*\|[^\s#]+(#[^\s:#@]+)?)$` <br />Required: \{\} <br /> |
| `relation` _string_ | relation is a relation name of the object's type. |  | MaxLength: 512 <br />MinLength: 1 <br />Pattern: `^[^\s:#@]+$` <br />Required: \{\} <br /> |
| `object` _string_ | object is `type:id`. |  | MaxLength: 512 <br />MinLength: 1 <br />Pattern: `^[^\s:#@]+:[^\s#@]+$` <br />Required: \{\} <br /> |


