/*
Copyright 2026 The FGA Topology Operator Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

// SecretKeySelector selects one key of a Secret in the namespace of the object
// that references it.
type SecretKeySelector struct {
	// name of the Secret, in the same namespace as the referencing object.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Name string `json:"name"`

	// key in the Secret's data.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Key string `json:"key"`
}

// LocalObjectReference references an object of a known kind in the same namespace.
type LocalObjectReference struct {
	// name of the referenced object.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Name string `json:"name"`
}

// ConfigMapTarget names the ConfigMap the operator publishes.
type ConfigMapTarget struct {
	// name of the ConfigMap, created in the namespace of the object. The
	// operator refuses to write a ConfigMap it does not own.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`
	Name string `json:"name"`
}

// PublishConnection says where the operator publishes connection details for consumers.
type PublishConnection struct {
	// configMap, when set, is a ConfigMap kept up to date with the connection
	// details (FGA_API_URL, FGA_STORE_ID, and FGA_MODEL_ID for a model). It is
	// deleted with the object that publishes it.
	// +optional
	ConfigMap *ConfigMapTarget `json:"configMap,omitempty"`
}

// NoAuth selects unauthenticated access to the OpenFGA server.
type NoAuth struct{}

// PresharedKeyAuth authenticates with an OpenFGA preshared key, sent as
// `Authorization: Bearer <key>`.
type PresharedKeyAuth struct {
	// secretRef selects the key in a Secret of the same namespace.
	// +required
	SecretRef SecretKeySelector `json:"secretRef"`
}

// ClientCredentialsAuth authenticates with the OIDC client-credentials flow.
type ClientCredentialsAuth struct {
	// tokenIssuer is the token issuer. When it is a URL with a path, it is used
	// as the token URL; otherwise `/oauth/token` is appended (for example
	// `https://issuer.example.com` gives `https://issuer.example.com/oauth/token`).
	// A value without a scheme is treated as `https://`.
	// +required
	// +kubebuilder:validation:MinLength=1
	TokenIssuer string `json:"tokenIssuer"`

	// audience sent as the `audience` parameter of the token request.
	// +optional
	Audience string `json:"audience,omitempty"`

	// clientId of the operator's OIDC client.
	// +required
	// +kubebuilder:validation:MinLength=1
	ClientID string `json:"clientId"`

	// clientSecretRef selects the client secret in a Secret of the same namespace.
	// +required
	ClientSecretRef SecretKeySelector `json:"clientSecretRef"`

	// scopes requested with the token.
	// +optional
	Scopes []string `json:"scopes,omitempty"`
}

// ServerAuth is the authentication method used to call the OpenFGA server.
// Exactly one method must be set.
// +kubebuilder:validation:XValidation:rule="[has(self.none), has(self.presharedKey), has(self.clientCredentials)].filter(x, x).size() == 1",message="exactly one of none, presharedKey or clientCredentials must be set"
type ServerAuth struct {
	// none disables authentication.
	// +optional
	None *NoAuth `json:"none,omitempty"`

	// presharedKey authenticates with a preshared key.
	// +optional
	PresharedKey *PresharedKeyAuth `json:"presharedKey,omitempty"`

	// clientCredentials authenticates with the OIDC client-credentials flow.
	// +optional
	ClientCredentials *ClientCredentialsAuth `json:"clientCredentials,omitempty"`
}

// TupleKey is one relationship tuple without a condition.
type TupleKey struct {
	// user is `type:id`, `type:*` or `type:id#relation`.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	// +kubebuilder:validation:Pattern=`^[^\s:#@]+:(\*|[^\s#]+(#[^\s:#@]+)?)$`
	User string `json:"user"`

	// relation is a relation name of the object's type.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	// +kubebuilder:validation:Pattern=`^[^\s:#@]+$`
	Relation string `json:"relation"`

	// object is `type:id`.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	// +kubebuilder:validation:Pattern=`^[^\s:#@]+:[^\s#@]+$`
	Object string `json:"object"`
}

// String renders the tuple as `user relation object`.
func (t TupleKey) String() string {
	return t.User + " " + t.Relation + " " + t.Object
}

// Condition types set on every kind.
const (
	// ConditionReady is True when the current generation has converged on the server.
	ConditionReady = "Ready"
	// ConditionReconciling is True while work on the current generation is in progress.
	ConditionReconciling = "Reconciling"
	// ConditionStalled is True when a human must act.
	ConditionStalled = "Stalled"
	// ConditionServerReachable is False when the operator got no usable answer from the server.
	ConditionServerReachable = "ServerReachable"
	// ConditionStoreIDNotPinned is True on an FGAStore while spec.storeId is empty.
	ConditionStoreIDNotPinned = "StoreIdNotPinned"
)

// Condition reasons, one per row of the "Condition reasons" table of the design.
const (
	ReasonSucceeded              = "Succeeded"
	ReasonProgressing            = "Progressing"
	ReasonServerUnreachable      = "ServerUnreachable"
	ReasonUnauthenticated        = "Unauthenticated"
	ReasonSecretUnavailable      = "SecretUnavailable"
	ReasonUnexpectedResponse     = "UnexpectedResponse"
	ReasonServerNotFound         = "ServerNotFound"
	ReasonStoreNotReady          = "StoreNotReady"
	ReasonModelNotReady          = "ModelNotReady"
	ReasonConfigMapApplyConflict = "ConfigMapApplyConflict"
	ReasonConfigMapConflict      = "ConfigMapConflict"
	ReasonStoreNameConflict      = "StoreNameConflict"
	ReasonStoreNotFound          = "StoreNotFound"
	ReasonStoreIDConflict        = "StoreIdConflict"
	ReasonInvalidModel           = "InvalidModel"
	ReasonModelRejected          = "ModelRejected"
	ReasonModelNotFound          = "ModelNotFound"
	ReasonInvalidTuple           = "InvalidTuple"
	ReasonWriteLimitExceeded     = "WriteLimitExceeded"
	ReasonUnsupportedServer      = "UnsupportedServerVersion"
	ReasonStoreIDNotPinned       = "StoreIdNotPinned"
)

// Event reasons of Normal events. Warning events use the condition reason.
const (
	EventStoreCreated   = "StoreCreated"
	EventStoreAdopted   = "StoreAdopted"
	EventStoreChanged   = "StoreChanged"
	EventModelPublished = "ModelPublished"
	EventModelReused    = "ModelReused"
	EventTuplesApplied  = "TuplesApplied"
)

// Labels and keys published by the operator.
const (
	// LabelManagedBy marks the ConfigMaps the operator publishes.
	LabelManagedBy = "openfga.kraftr.io/managed-by"
	// ManagedByValue is the value of LabelManagedBy.
	ManagedByValue = "fga-topology-operator"

	// KeyAPIURL is the ConfigMap key holding the server URL for consumers.
	KeyAPIURL = "FGA_API_URL"
	// KeyStoreID is the ConfigMap key holding the store ID.
	KeyStoreID = "FGA_STORE_ID"
	// KeyModelID is the ConfigMap key holding the authorization model ID.
	KeyModelID = "FGA_MODEL_ID"
)
