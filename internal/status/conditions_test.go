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

package status

import (
	"strings"
	"testing"
	"unicode/utf8"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	kstatus "sigs.k8s.io/cli-utils/pkg/kstatus/status"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

func newStore(gen int64) *v1alpha1.FGAStore {
	s := &v1alpha1.FGAStore{}
	s.APIVersion = v1alpha1.GroupVersion.String()
	s.Kind = "FGAStore"
	s.Name = "s"
	s.Namespace = "ns"
	s.Generation = gen
	return s
}

func compute(t *testing.T, obj runtime.Object) kstatus.Status {
	t.Helper()
	u, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		t.Fatal(err)
	}
	res, err := kstatus.Compute(&unstructured.Unstructured{Object: u})
	if err != nil {
		t.Fatal(err)
	}
	return res.Status
}

func cond(obj Object, t string) *metav1.Condition {
	return meta.FindStatusCondition(*obj.StatusConditions(), t)
}

func TestEveryRow(t *testing.T) {
	for reason, row := range Rows {
		t.Run(reason, func(t *testing.T) {
			obj := newStore(1)
			converged := Converged(obj)
			Apply(obj, Result{Reason: reason, Message: "m"}, converged)

			ready := cond(obj, v1alpha1.ConditionReady)
			rec := cond(obj, v1alpha1.ConditionReconciling)
			stalled := cond(obj, v1alpha1.ConditionStalled)
			sr := cond(obj, v1alpha1.ConditionServerReachable)
			if ready == nil || rec == nil || stalled == nil || sr == nil {
				t.Fatalf("missing condition: %+v", obj.Status.Conditions)
			}
			if ready.Reason != reason || rec.Reason != reason || stalled.Reason != reason {
				t.Errorf("reasons not aligned: %s %s %s", ready.Reason, rec.Reason, stalled.Reason)
			}
			want := map[Class][3]metav1.ConditionStatus{
				ClassReady:         {metav1.ConditionTrue, metav1.ConditionFalse, metav1.ConditionFalse},
				ClassWaiting:       {metav1.ConditionFalse, metav1.ConditionTrue, metav1.ConditionFalse},
				ClassServerFailure: {metav1.ConditionFalse, metav1.ConditionTrue, metav1.ConditionFalse},
				ClassStalled:       {metav1.ConditionFalse, metav1.ConditionFalse, metav1.ConditionTrue},
			}[row.Class]
			if ready.Status != want[0] || rec.Status != want[1] || stalled.Status != want[2] {
				t.Errorf("got Ready=%s Reconciling=%s Stalled=%s, want %v", ready.Status, rec.Status, stalled.Status, want)
			}
			switch row.Reachable {
			case ReachTrue:
				if sr.Status != metav1.ConditionTrue {
					t.Errorf("ServerReachable=%s, want True", sr.Status)
				}
			case ReachFalse:
				if sr.Status != metav1.ConditionFalse || sr.Reason != reason {
					t.Errorf("ServerReachable=%s/%s, want False/%s", sr.Status, sr.Reason, reason)
				}
			case ReachUnchanged:
				if sr.Status != metav1.ConditionUnknown {
					t.Errorf("ServerReachable=%s, want Unknown", sr.Status)
				}
			}
			if obj.Status.ObservedGeneration != 1 {
				t.Errorf("observedGeneration=%d", obj.Status.ObservedGeneration)
			}

			wantK := map[Class]kstatus.Status{
				ClassReady:         kstatus.CurrentStatus,
				ClassWaiting:       kstatus.InProgressStatus,
				ClassServerFailure: kstatus.InProgressStatus,
				ClassStalled:       kstatus.FailedStatus,
			}[row.Class]
			if got := compute(t, obj); got != wantK {
				t.Errorf("kstatus=%s, want %s", got, wantK)
			}
		})
	}
}

func TestServerFailureOnConvergedObject(t *testing.T) {
	for _, reason := range []string{v1alpha1.ReasonServerUnreachable, v1alpha1.ReasonUnauthenticated, v1alpha1.ReasonSecretUnavailable} {
		t.Run(reason, func(t *testing.T) {
			obj := newStore(2)
			Apply(obj, Result{Reason: v1alpha1.ReasonSucceeded}, false)
			if !Converged(obj) {
				t.Fatal("expected converged")
			}
			warn := Apply(obj, Result{Reason: reason, Message: "down"}, true)
			if !warn {
				t.Error("expected a warning when entering the reason")
			}
			if cond(obj, v1alpha1.ConditionReady).Status != metav1.ConditionTrue {
				t.Error("Ready changed")
			}
			if cond(obj, v1alpha1.ConditionReconciling).Status != metav1.ConditionFalse {
				t.Error("Reconciling changed")
			}
			sr := cond(obj, v1alpha1.ConditionServerReachable)
			if sr.Status != metav1.ConditionFalse || sr.Reason != reason {
				t.Errorf("ServerReachable=%s/%s", sr.Status, sr.Reason)
			}
			if got := compute(t, obj); got != kstatus.CurrentStatus {
				t.Errorf("kstatus=%s, want Current", got)
			}
			if Apply(obj, Result{Reason: reason, Message: "down"}, true) {
				t.Error("warning repeated on the same reason")
			}
			// Recovery.
			Apply(obj, Result{Reason: v1alpha1.ReasonSucceeded, ServerCalled: true}, true)
			if cond(obj, v1alpha1.ConditionServerReachable).Status != metav1.ConditionTrue {
				t.Error("ServerReachable not restored")
			}
		})
	}
}

func TestNewGenerationNotConverged(t *testing.T) {
	obj := newStore(1)
	Apply(obj, Result{Reason: v1alpha1.ReasonSucceeded}, false)
	obj.Generation = 2
	if Converged(obj) {
		t.Fatal("converged on a new generation")
	}
	Apply(obj, Result{Reason: v1alpha1.ReasonServerUnreachable}, Converged(obj))
	if cond(obj, v1alpha1.ConditionReady).Status != metav1.ConditionFalse {
		t.Error("Ready should be False on an unconverged generation")
	}
}

func TestSucceededWithoutServerCall(t *testing.T) {
	obj := newStore(1)
	Apply(obj, Result{Reason: v1alpha1.ReasonSucceeded}, false)
	if cond(obj, v1alpha1.ConditionServerReachable).Status != metav1.ConditionUnknown {
		t.Error("a pass without server call must leave ServerReachable unchanged")
	}
	Apply(obj, Result{Reason: v1alpha1.ReasonSucceeded, ServerCalled: true}, false)
	if cond(obj, v1alpha1.ConditionServerReachable).Status != metav1.ConditionTrue {
		t.Error("ServerReachable must be True after a successful call")
	}
}

func TestServerCalledSetsReachable(t *testing.T) {
	obj := newStore(1)
	Apply(obj, Result{Reason: v1alpha1.ReasonStoreIDConflict, ServerCalled: true}, false)
	if cond(obj, v1alpha1.ConditionServerReachable).Status != metav1.ConditionTrue {
		t.Error("ServerReachable should be True after a successful call")
	}
}

func TestWarningOnlyOnEnter(t *testing.T) {
	obj := newStore(1)
	if !Apply(obj, Result{Reason: v1alpha1.ReasonInvalidModel}, false) {
		t.Error("expected warning")
	}
	if Apply(obj, Result{Reason: v1alpha1.ReasonInvalidModel}, false) {
		t.Error("unexpected repeated warning")
	}
	if Apply(obj, Result{Reason: v1alpha1.ReasonStoreNotReady}, false) {
		t.Error("StoreNotReady does not warn")
	}
}

func TestUnknownReason(t *testing.T) {
	if Lookup("Nope") != Rows[v1alpha1.ReasonUnexpectedResponse] {
		t.Error("unknown reason should map to UnexpectedResponse")
	}
}

func TestStoreIDNotPinned(t *testing.T) {
	obj := newStore(1)
	SetStoreIDNotPinned(obj, "01ABC")
	c := cond(obj, v1alpha1.ConditionStoreIDNotPinned)
	if c == nil || c.Status != metav1.ConditionTrue || !strings.Contains(c.Message, "01ABC") {
		t.Fatalf("bad condition %+v", c)
	}
	ClearStoreIDNotPinned(obj)
	if cond(obj, v1alpha1.ConditionStoreIDNotPinned) != nil {
		t.Error("not cleared")
	}
}

func TestTruncate(t *testing.T) {
	if Truncate("abc") != "abc" {
		t.Error("short string changed")
	}
	s := strings.Repeat("é", 1000) // 2 bytes each
	got := Truncate(s)
	if len(got) > MaxMessageBytes || !utf8.ValidString(got) {
		t.Errorf("len=%d valid=%v", len(got), utf8.ValidString(got))
	}
	s = "a" + strings.Repeat("é", 1000)
	got = Truncate(s)
	if len(got) > MaxMessageBytes || !utf8.ValidString(got) {
		t.Errorf("len=%d valid=%v", len(got), utf8.ValidString(got))
	}
}
