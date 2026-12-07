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

package controller

import (
	"context"
	"fmt"
	"slices"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
	"github.com/kraftr-tech/fga-topology-operator/internal/openfga"
	"github.com/kraftr-tech/fga-topology-operator/internal/status"
	"github.com/kraftr-tech/fga-topology-operator/internal/tuples"
)

const kindTupleSet = "FGATupleSet"

// FGATupleSetReconciler keeps the bootstrap tuples of one set on the server.
type FGATupleSetReconciler struct {
	*Deps
}

// Reconcile implements steps 1 to 5 of the FGATupleSet reconcile.
func (r *FGATupleSetReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	ts := &v1alpha1.FGATupleSet{}
	if err := r.Client.Get(ctx, req.NamespacedName, ts); err != nil {
		if apierrors.IsNotFound(err) {
			r.forget(kindTupleSet, req.NamespacedName)
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if skipReconcile(ts) {
		return ctrl.Result{}, nil
	}
	p := &pass{}
	converged, err := r.startPass(ctx, ts)
	if err != nil {
		return requeueOnConflict(err)
	}
	res, err := r.reconcile(ctx, p, ts)
	if err != nil {
		return ctrl.Result{}, err
	}
	return r.finish(ctx, p, ts, kindTupleSet, converged, res)
}

func toKeys(in []v1alpha1.TupleKey) []tuples.Key {
	out := make([]tuples.Key, 0, len(in))
	for _, t := range in {
		out = append(out, tuples.Key{User: t.User, Relation: t.Relation, Object: t.Object})
	}
	return out
}

func toClient(in []tuples.Key) []openfga.TupleKey {
	out := make([]openfga.TupleKey, 0, len(in))
	for _, t := range in {
		out = append(out, openfga.TupleKey{User: t.User, Relation: t.Relation, Object: t.Object})
	}
	return out
}

func toAPI(in []tuples.Key) []v1alpha1.TupleKey {
	out := make([]v1alpha1.TupleKey, 0, len(in))
	for _, t := range in {
		out = append(out, v1alpha1.TupleKey{User: t.User, Relation: t.Relation, Object: t.Object})
	}
	return out
}

func (r *FGATupleSetReconciler) reconcile(ctx context.Context, p *pass, ts *v1alpha1.FGATupleSet) (result, error) {
	// 1. Wait for the model; the store comes from it.
	m := &v1alpha1.FGAModel{}
	err := r.Client.Get(ctx, types.NamespacedName{Namespace: ts.Namespace, Name: ts.Spec.ModelRef.Name}, m)
	if apierrors.IsNotFound(err) {
		return result{Reason: v1alpha1.ReasonModelNotReady, Message: fmt.Sprintf("FGAModel %q not found", ts.Spec.ModelRef.Name)}, nil
	}
	if err != nil {
		return result{}, err
	}
	if !status.Converged(m) || m.Status.ModelID == "" || m.Status.StoreID == "" {
		return result{Reason: v1alpha1.ReasonModelNotReady, Message: fmt.Sprintf("FGAModel %q is not Ready", m.Name)}, nil
	}
	st := &v1alpha1.FGAStore{}
	err = r.Client.Get(ctx, types.NamespacedName{Namespace: ts.Namespace, Name: m.Spec.StoreRef.Name}, st)
	if apierrors.IsNotFound(err) {
		return result{Reason: v1alpha1.ReasonModelNotReady, Message: fmt.Sprintf("FGAStore %q of model %q not found", m.Spec.StoreRef.Name, m.Name)}, nil
	}
	if err != nil {
		return result{}, err
	}
	c, _, err := r.resolver().Resolve(ctx, ts.Namespace, st.Spec.ServerRef.Name)
	if err != nil {
		return unexpected(err), nil
	}

	// 2. Tuples declared by the other sets of the store, with or without status.
	elsewhere, err := r.declaredElsewhere(ctx, ts, m.Spec.StoreRef.Name)
	if err != nil {
		return result{}, err
	}

	// 3. One Write pinned to the model.
	storeID, modelID := m.Status.StoreID, m.Status.ModelID
	applied := toKeys(ts.Status.Applied)
	if ts.Status.StoreID != storeID {
		applied = nil // never delete on another store
	}
	declared := toKeys(ts.Spec.Tuples)
	writes, deletes := tuples.BuildWrite(declared, applied, func(k tuples.Key) bool {
		_, ok := elsewhere[k]
		return ok
	})
	if len(writes)+len(deletes) > 0 {
		// 4. Errors: nothing is applied, the Write is atomic.
		if err := c.Write(ctx, storeID, modelID, toClient(writes), toClient(deletes)); err != nil {
			return r.writeError(err), nil
		}
	}

	// 5. Record what was applied.
	changed := ts.Status.StoreID != storeID || ts.Status.ModelID != modelID || !slices.Equal(applied, writes)
	ts.Status.Applied = toAPI(writes)
	ts.Status.AppliedCount = int32(len(writes))
	ts.Status.StoreID, ts.Status.ModelID = storeID, modelID
	if changed || len(deletes) > 0 {
		p.event(ts, v1alpha1.EventTuplesApplied, "Applied %d tuples against model %s, deleted %d", len(writes), modelID, len(deletes))
	}
	return result{Reason: v1alpha1.ReasonSucceeded, ServerCalled: len(writes)+len(deletes) > 0,
		Message: fmt.Sprintf("%d tuples applied against model %s", len(writes), modelID)}, nil
}

func (r *FGATupleSetReconciler) writeError(err error) result {
	e := openfga.Classify(err)
	switch e.Kind {
	case openfga.KindValidation:
		return result{Reason: v1alpha1.ReasonInvalidTuple, Message: e.Message}
	case openfga.KindLimitExceeded:
		return result{Reason: v1alpha1.ReasonWriteLimitExceeded, Message: e.Message +
			"; the server's max-tuples-per-write must be 100 or more"}
	case openfga.KindConflictOptionsIgnored:
		return result{Reason: v1alpha1.ReasonUnsupportedServer, Message: "The server ignored on_duplicate/on_missing; " +
			"OpenFGA v1.10.0 or later is required: " + e.Message}
	case openfga.KindNotFound:
		return result{Reason: v1alpha1.ReasonModelNotReady, Message: e.Message}
	}
	return unexpected(err)
}

// declaredElsewhere returns the tuples declared by the other FGATupleSets
// whose model belongs to the same FGAStore.
func (r *FGATupleSetReconciler) declaredElsewhere(ctx context.Context, ts *v1alpha1.FGATupleSet, storeName string) (map[tuples.Key]struct{}, error) {
	models := &v1alpha1.FGAModelList{}
	if err := r.Client.List(ctx, models, client.InNamespace(ts.Namespace),
		client.MatchingFields{IndexModelStoreRef: storeName}); err != nil {
		return nil, err
	}
	out := map[tuples.Key]struct{}{}
	for _, m := range models.Items {
		sets := &v1alpha1.FGATupleSetList{}
		if err := r.Client.List(ctx, sets, client.InNamespace(ts.Namespace),
			client.MatchingFields{IndexTupleSetModelRef: m.Name}); err != nil {
			return nil, err
		}
		for _, other := range sets.Items {
			if other.UID == ts.UID {
				continue
			}
			for _, k := range toKeys(other.Spec.Tuples) {
				out[k] = struct{}{}
			}
		}
	}
	return out, nil
}

// SetupWithManager registers the controller and its watches.
func (r *FGATupleSetReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.FGATupleSet{}).
		Watches(&v1alpha1.FGAModel{}, handler.EnqueueRequestsFromMapFunc(r.setsOfModel)).
		Named("fgatupleset").
		Complete(r)
}

func (r *FGATupleSetReconciler) setsOfModel(ctx context.Context, o client.Object) []reconcile.Request {
	list := &v1alpha1.FGATupleSetList{}
	if err := r.Client.List(ctx, list, client.InNamespace(o.GetNamespace()),
		client.MatchingFields{IndexTupleSetModelRef: o.GetName()}); err != nil {
		return nil
	}
	return requests(list.Items)
}
