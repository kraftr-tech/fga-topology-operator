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

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// StatusConditions returns a pointer to the conditions of the object's status.
func (o *FGAServer) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// SetObservedGeneration sets status.observedGeneration.
func (o *FGAServer) SetObservedGeneration(g int64) { o.Status.ObservedGeneration = g }

// StatusConditions returns a pointer to the conditions of the object's status.
func (o *FGAStore) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// SetObservedGeneration sets status.observedGeneration.
func (o *FGAStore) SetObservedGeneration(g int64) { o.Status.ObservedGeneration = g }

// StatusConditions returns a pointer to the conditions of the object's status.
func (o *FGAModel) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// SetObservedGeneration sets status.observedGeneration.
func (o *FGAModel) SetObservedGeneration(g int64) { o.Status.ObservedGeneration = g }

// StatusConditions returns a pointer to the conditions of the object's status.
func (o *FGATupleSet) StatusConditions() *[]metav1.Condition { return &o.Status.Conditions }

// SetObservedGeneration sets status.observedGeneration.
func (o *FGATupleSet) SetObservedGeneration(g int64) { o.Status.ObservedGeneration = g }
