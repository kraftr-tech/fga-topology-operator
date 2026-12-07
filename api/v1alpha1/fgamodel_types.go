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

// FGAModelSpec is one immutable authorization model version.
// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec is immutable: create a new FGAModel for a new model version"
// +kubebuilder:validation:XValidation:rule="[has(self.dsl), has(self.json)].filter(x, x).size() == 1",message="exactly one of dsl or json must be set"
type FGAModelSpec struct {
	// storeRef names an FGAStore in the same namespace.
	// +required
	StoreRef LocalObjectReference `json:"storeRef"`

	// dsl is the model in the OpenFGA DSL.
	// +optional
	// +kubebuilder:validation:MaxLength=262144
	DSL *string `json:"dsl,omitempty"`

	// json is the model in the OpenFGA JSON format
	// (schema_version, type_definitions, conditions).
	// +optional
	// +kubebuilder:validation:MaxLength=262144
	JSON *string `json:"json,omitempty"`

	// publishConnection publishes FGA_API_URL, FGA_STORE_ID and FGA_MODEL_ID.
	// +optional
	PublishConnection PublishConnection `json:"publishConnection,omitzero"`
}

// FGAModelStatus is the observed state of an FGAModel.
type FGAModelStatus struct {
	// observedGeneration is the generation of the last completed pass.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// storeId is the store the model was published to.
	// +optional
	StoreID string `json:"storeId,omitempty"`

	// modelId is the published authorization model ID.
	// +optional
	ModelID string `json:"modelId,omitempty"`

	// modelHash is the sha256 of the compiled model.
	// +optional
	ModelHash string `json:"modelHash,omitempty"`

	// conditions: Ready, Reconciling, Stalled and ServerReachable.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=fgamodel,categories=openfga
// +kubebuilder:printcolumn:name="Store ID",type=string,JSONPath=`.status.storeId`
// +kubebuilder:printcolumn:name="Model ID",type=string,JSONPath=`.status.modelId`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`,priority=1
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`,priority=1

// FGAModel is one immutable authorization model version of a store.
type FGAModel struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of FGAModel
	// +required
	Spec FGAModelSpec `json:"spec"`

	// status defines the observed state of FGAModel
	// +optional
	Status FGAModelStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// FGAModelList contains a list of FGAModel
type FGAModelList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []FGAModel `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &FGAModel{}, &FGAModelList{})
		return nil
	})
}
