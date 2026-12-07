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

// MaxTuplesPerSet is the maximum number of tuples of one FGATupleSet, so that
// one Write (declared tuples plus removed ones) stays within the server's
// default limit of 100 tuple keys.
const MaxTuplesPerSet = 50

// FGATupleSetSpec declares bootstrap tuples written against one model version.
type FGATupleSetSpec struct {
	// modelRef names an FGAModel in the same namespace. The tuples are
	// written to its store and validated against its model.
	// +required
	ModelRef LocalObjectReference `json:"modelRef"`

	// tuples to keep on the server. Removing a tuple from this list deletes
	// it from the server, unless another FGATupleSet of the store declares it.
	// +optional
	// +listType=map
	// +listMapKey=user
	// +listMapKey=relation
	// +listMapKey=object
	// +kubebuilder:validation:MaxItems=50
	Tuples []TupleKey `json:"tuples,omitempty"`
}

// FGATupleSetStatus is the observed state of an FGATupleSet.
type FGATupleSetStatus struct {
	// observedGeneration is the generation of the last completed pass.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// storeId the tuples were written to.
	// +optional
	StoreID string `json:"storeId,omitempty"`

	// modelId the tuples were validated against.
	// +optional
	ModelID string `json:"modelId,omitempty"`

	// applied is the list of declared tuples at the last successful Write.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=50
	Applied []TupleKey `json:"applied,omitempty"`

	// appliedCount is len(applied).
	// +optional
	AppliedCount int32 `json:"appliedCount,omitempty"`

	// conditions: Ready, Reconciling, Stalled and ServerReachable.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=fgatuples,categories=openfga
// +kubebuilder:printcolumn:name="Model",type=string,JSONPath=`.spec.modelRef.name`
// +kubebuilder:printcolumn:name="Applied",type=integer,JSONPath=`.status.appliedCount`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Reason",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].reason`,priority=1
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`,priority=1

// FGATupleSet declares up to 50 bootstrap tuples written against one model version.
type FGATupleSet struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of FGATupleSet
	// +required
	Spec FGATupleSetSpec `json:"spec"`

	// status defines the observed state of FGATupleSet
	// +optional
	Status FGATupleSetStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// FGATupleSetList contains a list of FGATupleSet
type FGATupleSetList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []FGATupleSet `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &FGATupleSet{}, &FGATupleSetList{})
		return nil
	})
}
