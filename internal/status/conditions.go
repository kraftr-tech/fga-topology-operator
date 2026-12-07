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

// Package status sets the kstatus-compliant conditions (Ready, Reconciling,
// Stalled, ServerReachable) of every kind from one row of the "Condition
// reasons" table of the design.
package status

import (
	"unicode/utf8"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

// MaxMessageBytes is the maximum size of a condition message.
const MaxMessageBytes = 1024

// Object is a custom resource whose status carries conditions.
type Object interface {
	GetGeneration() int64
	StatusConditions() *[]metav1.Condition
	SetObservedGeneration(int64)
}

// Class groups the rows of the reason table by their effect on the conditions.
type Class int

const (
	// ClassReady sets Ready=True.
	ClassReady Class = iota
	// ClassWaiting sets Ready=False, Reconciling=True.
	ClassWaiting
	// ClassServerFailure is ClassWaiting with ServerReachable=False, except
	// on a converged object, where only ServerReachable changes.
	ClassServerFailure
	// ClassStalled sets Ready=False, Stalled=True.
	ClassStalled
)

// Reachability is the effect of a row on ServerReachable.
type Reachability int

const (
	// ReachUnchanged leaves ServerReachable as it is, unless the pass made a
	// successful server call (Result.ServerCalled), which sets it True.
	ReachUnchanged Reachability = iota
	// ReachTrue sets ServerReachable=True.
	ReachTrue
	// ReachFalse sets ServerReachable=False.
	ReachFalse
)

// Row is one row of the "Condition reasons" table.
type Row struct {
	Class     Class
	Reachable Reachability
	// Retry is true when the reconciler returns an error (exponential
	// backoff) rather than requeueing after the resync interval.
	Retry bool
	// Warning is true when entering this reason emits a Warning Event.
	Warning bool
}

// Rows maps each reason to its row.
var Rows = map[string]Row{
	// Succeeded sets ServerReachable=True through ServerCalled: a pass that
	// made no server call (an empty tuple set) leaves it unchanged.
	v1alpha1.ReasonSucceeded:              {Class: ClassReady},
	v1alpha1.ReasonProgressing:            {Class: ClassWaiting},
	v1alpha1.ReasonServerUnreachable:      {Class: ClassServerFailure, Reachable: ReachFalse, Retry: true, Warning: true},
	v1alpha1.ReasonUnauthenticated:        {Class: ClassServerFailure, Reachable: ReachFalse, Retry: true, Warning: true},
	v1alpha1.ReasonSecretUnavailable:      {Class: ClassServerFailure, Reachable: ReachFalse, Retry: true, Warning: true},
	v1alpha1.ReasonUnexpectedResponse:     {Class: ClassWaiting, Retry: true, Warning: true},
	v1alpha1.ReasonServerNotFound:         {Class: ClassWaiting},
	v1alpha1.ReasonStoreNotReady:          {Class: ClassWaiting},
	v1alpha1.ReasonModelNotReady:          {Class: ClassWaiting},
	v1alpha1.ReasonConfigMapApplyConflict: {Class: ClassWaiting, Retry: true},
	v1alpha1.ReasonConfigMapConflict:      {Class: ClassStalled, Warning: true},
	v1alpha1.ReasonStoreNameConflict:      {Class: ClassStalled, Reachable: ReachTrue, Warning: true},
	v1alpha1.ReasonStoreNotFound:          {Class: ClassStalled, Reachable: ReachTrue, Warning: true},
	v1alpha1.ReasonStoreIDConflict:        {Class: ClassStalled, Warning: true},
	v1alpha1.ReasonInvalidModel:           {Class: ClassStalled, Warning: true},
	v1alpha1.ReasonModelRejected:          {Class: ClassStalled, Reachable: ReachTrue, Warning: true},
	v1alpha1.ReasonModelNotFound:          {Class: ClassStalled, Reachable: ReachTrue, Warning: true},
	v1alpha1.ReasonInvalidTuple:           {Class: ClassStalled, Reachable: ReachTrue, Warning: true},
	v1alpha1.ReasonWriteLimitExceeded:     {Class: ClassStalled, Reachable: ReachTrue, Warning: true},
	v1alpha1.ReasonUnsupportedServer:      {Class: ClassStalled, Reachable: ReachTrue, Warning: true},
}

// Lookup returns the row of a reason. An unknown reason is treated as
// UnexpectedResponse.
func Lookup(reason string) Row {
	if r, ok := Rows[reason]; ok {
		return r
	}
	return Rows[v1alpha1.ReasonUnexpectedResponse]
}

// Result is the outcome of one reconcile pass.
type Result struct {
	Reason  string
	Message string
	// ServerCalled is true when the pass made at least one successful call
	// to the OpenFGA server.
	ServerCalled bool
}

// Converged reports whether Ready is True for the current generation.
// Call it before the pass writes any condition.
func Converged(obj Object) bool {
	c := meta.FindStatusCondition(*obj.StatusConditions(), v1alpha1.ConditionReady)
	return c != nil && c.Status == metav1.ConditionTrue && c.ObservedGeneration == obj.GetGeneration()
}

// Apply sets the four conditions of obj from res. converged must be the
// value of Converged(obj) at the start of the pass. It returns true when obj
// enters a reason that emits a Warning Event.
func Apply(obj Object, res Result, converged bool) (warn bool) {
	row := Lookup(res.Reason)
	conds := obj.StatusConditions()
	gen := obj.GetGeneration()
	msg := Truncate(res.Message)

	set := func(t string, s metav1.ConditionStatus, reason, message string) {
		meta.SetStatusCondition(conds, metav1.Condition{
			Type: t, Status: s, Reason: reason, Message: message, ObservedGeneration: gen,
		})
	}

	if meta.FindStatusCondition(*conds, v1alpha1.ConditionServerReachable) == nil {
		set(v1alpha1.ConditionServerReachable, metav1.ConditionUnknown, v1alpha1.ReasonProgressing, "No call made yet")
	}

	// The reason this result is compared with to decide whether the object
	// "enters" it.
	previous := ""
	if row.Class == ClassServerFailure {
		if c := meta.FindStatusCondition(*conds, v1alpha1.ConditionServerReachable); c != nil && c.Status == metav1.ConditionFalse {
			previous = c.Reason
		}
	} else if c := meta.FindStatusCondition(*conds, v1alpha1.ConditionReady); c != nil {
		previous = c.Reason
	}

	switch row.Reachable {
	case ReachTrue:
		set(v1alpha1.ConditionServerReachable, metav1.ConditionTrue, v1alpha1.ReasonSucceeded, "The server answered")
	case ReachFalse:
		set(v1alpha1.ConditionServerReachable, metav1.ConditionFalse, res.Reason, msg)
	case ReachUnchanged:
		if res.ServerCalled {
			set(v1alpha1.ConditionServerReachable, metav1.ConditionTrue, v1alpha1.ReasonSucceeded, "The server answered")
		}
	}

	if row.Class == ClassServerFailure && converged {
		// An outage does not turn a converged object to not Ready.
		return row.Warning && previous != res.Reason
	}

	switch row.Class {
	case ClassReady:
		set(v1alpha1.ConditionReady, metav1.ConditionTrue, res.Reason, msg)
		set(v1alpha1.ConditionReconciling, metav1.ConditionFalse, res.Reason, "")
		set(v1alpha1.ConditionStalled, metav1.ConditionFalse, res.Reason, "")
	case ClassWaiting, ClassServerFailure:
		set(v1alpha1.ConditionReady, metav1.ConditionFalse, res.Reason, msg)
		set(v1alpha1.ConditionReconciling, metav1.ConditionTrue, res.Reason, msg)
		set(v1alpha1.ConditionStalled, metav1.ConditionFalse, res.Reason, "")
	case ClassStalled:
		set(v1alpha1.ConditionReady, metav1.ConditionFalse, res.Reason, msg)
		set(v1alpha1.ConditionReconciling, metav1.ConditionFalse, res.Reason, "")
		set(v1alpha1.ConditionStalled, metav1.ConditionTrue, res.Reason, msg)
	}
	obj.SetObservedGeneration(gen)
	return row.Warning && previous != res.Reason
}

// SetStoreIDNotPinned sets the StoreIdNotPinned condition with the ID to copy.
func SetStoreIDNotPinned(obj Object, storeID string) {
	meta.SetStatusCondition(obj.StatusConditions(), metav1.Condition{
		Type:               v1alpha1.ConditionStoreIDNotPinned,
		Status:             metav1.ConditionTrue,
		Reason:             v1alpha1.ReasonStoreIDNotPinned,
		Message:            "Copy " + storeID + " into spec.storeId so that the store survives a loss of status",
		ObservedGeneration: obj.GetGeneration(),
	})
}

// ClearStoreIDNotPinned removes the StoreIdNotPinned condition.
func ClearStoreIDNotPinned(obj Object) {
	meta.RemoveStatusCondition(obj.StatusConditions(), v1alpha1.ConditionStoreIDNotPinned)
}

// Truncate cuts s to at most MaxMessageBytes on a UTF-8 boundary.
func Truncate(s string) string {
	if len(s) <= MaxMessageBytes {
		return s
	}
	cut := MaxMessageBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
