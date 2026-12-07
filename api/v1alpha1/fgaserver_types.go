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

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// ServerTLS configures TLS towards the OpenFGA server.
type ServerTLS struct {
	// caSecretRef selects a PEM bundle of CAs.
	// when set, only these CAs are trusted for the server and the token issuer.
	// When unset, the system roots are used.
	// +optional
	CASecretRef *SecretKeySelector `json:"caSecretRef,omitempty"`
}

// FGAServerSpec is a connection to an existing OpenFGA server.
type FGAServerSpec struct {
	// endpoint is the URL the operator uses to reach the OpenFGA HTTP API.
	// +required
	// +kubebuilder:validation:MaxLength=2048
	// +kubebuilder:validation:Pattern=`^https?://\S+$`
	Endpoint string `json:"endpoint"`

	// clientEndpoint is the URL published to consumers as FGA_API_URL.
	// Defaults to endpoint.
	// +optional
	// +kubebuilder:validation:MaxLength=2048
	// +kubebuilder:validation:Pattern=`^https?://\S+$`
	ClientEndpoint string `json:"clientEndpoint,omitempty"`

	// tls configures the CA trusted for the server and the token issuer.
	// +optional
	TLS *ServerTLS `json:"tls,omitempty"`

	// auth is the authentication method. Exactly one method must be set.
	// +required
	Auth ServerAuth `json:"auth"`
}

// FGAServerStatus is the observed state of an FGAServer.
type FGAServerStatus struct {
	// observedGeneration is the generation of the last completed pass.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// conditions: Ready, Reconciling, Stalled and ServerReachable.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=fgasrv,categories=openfga
// +kubebuilder:printcolumn:name="Endpoint",type=string,JSONPath=`.spec.endpoint`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`,priority=1
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// FGAServer is a connection to an existing OpenFGA server (v1.10.0 or later).
type FGAServer struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of FGAServer
	// +required
	Spec FGAServerSpec `json:"spec"`

	// status defines the observed state of FGAServer
	// +optional
	Status FGAServerStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// FGAServerList contains a list of FGAServer
type FGAServerList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []FGAServer `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &FGAServer{}, &FGAServerList{})
		return nil
	})
}
