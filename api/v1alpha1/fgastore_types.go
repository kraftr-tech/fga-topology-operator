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

// FGAStoreSpec declares the owner of one OpenFGA store.
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.storeId) || (has(self.storeId) && self.storeId == oldSelf.storeId)",message="storeId can be set once and then neither changed nor removed"
type FGAStoreSpec struct {
	// serverRef names an FGAServer in the same namespace. Immutable.
	// +required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable"
	ServerRef LocalObjectReference `json:"serverRef"`

	// name of the store on the server, 3 to 64 characters as OpenFGA
	// requires. Immutable.
	// +required
	// +kubebuilder:validation:MinLength=3
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^[a-zA-Z0-9\s.\-/^_&@]{3,64}$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="name is immutable"
	Name string `json:"name"`

	// storeId pins the store ID. Leave it empty on the first install: the
	// operator creates the store and reports the ID to copy here in the
	// StoreIdNotPinned condition. Once set it cannot change.
	// +optional
	// +kubebuilder:validation:Pattern=`^[0-9A-HJKMNP-TV-Z]{26}$`
	StoreID *string `json:"storeId,omitempty"`

	// publishConnection publishes FGA_API_URL and FGA_STORE_ID.
	// +optional
	PublishConnection PublishConnection `json:"publishConnection,omitzero"`
}

// FGAStoreStatus is the observed state of an FGAStore.
type FGAStoreStatus struct {
	// observedGeneration is the generation of the last completed pass.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// storeId is the ID of the store on the server.
	// +optional
	StoreID string `json:"storeId,omitempty"`

	// conditions: Ready, Reconciling, Stalled, ServerReachable and StoreIdNotPinned.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=fgastore,categories=openfga
// +kubebuilder:printcolumn:name="Store ID",type=string,JSONPath=`.status.storeId`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`,priority=1
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// FGAStore owns one OpenFGA store.
type FGAStore struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of FGAStore
	// +required
	Spec FGAStoreSpec `json:"spec"`

	// status defines the observed state of FGAStore
	// +optional
	Status FGAStoreStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// FGAStoreList contains a list of FGAStore
type FGAStoreList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []FGAStore `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &FGAStore{}, &FGAStoreList{})
		return nil
	})
}
