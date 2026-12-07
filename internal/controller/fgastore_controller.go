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
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
	"github.com/kraftr-tech/fga-topology-operator/internal/openfga"
	"github.com/kraftr-tech/fga-topology-operator/internal/publish"
	"github.com/kraftr-tech/fga-topology-operator/internal/status"
)

const kindStore = "FGAStore"

// FGAStoreReconciler creates or adopts one OpenFGA store and publishes its ID.
type FGAStoreReconciler struct {
	*Deps
}

// Reconcile implements steps 1 to 7 of the FGAStore reconcile.
func (r *FGAStoreReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	st := &v1alpha1.FGAStore{}
	if err := r.Client.Get(ctx, req.NamespacedName, st); err != nil {
		if apierrors.IsNotFound(err) {
			r.forget(kindStore, req.NamespacedName)
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if skipReconcile(st) {
		return ctrl.Result{}, nil
	}
	p := &pass{}
	converged, err := r.startPass(ctx, st)
	if err != nil {
		return requeueOnConflict(err)
	}
	res, err := r.reconcile(ctx, p, st)
	if err != nil {
		return ignoreTerminating(ctx, err)
	}
	return r.finish(ctx, p, st, kindStore, converged, res)
}

func (r *FGAStoreReconciler) reconcile(ctx context.Context, p *pass, st *v1alpha1.FGAStore) (result, error) {
	// 1. Resolve the server.
	c, srv, err := r.resolver().Resolve(ctx, st.Namespace, st.Spec.ServerRef.Name)
	if err != nil {
		return unexpected(err), nil
	}

	// 2. Target ID.
	pinned := ""
	if st.Spec.StoreID != nil {
		pinned = *st.Spec.StoreID
	}
	target := pinned
	if target == "" {
		target = st.Status.StoreID
	}

	if target != "" {
		// 3. Known ID: never recreate a store for it.
		if _, err := c.GetStore(ctx, target); err != nil {
			if openfga.IsKind(err, openfga.KindNotFound) {
				return result{Reason: v1alpha1.ReasonStoreNotFound,
					Message: fmt.Sprintf("Store %s does not exist on the server; the operator never recreates a known store", target)}, nil
			}
			return unexpected(err), nil
		}
		if pinned != "" && pinned != st.Status.StoreID {
			p.event(st, v1alpha1.EventStoreAdopted, "Adopted store %s", pinned)
		}
		st.Status.StoreID = target
	} else {
		// 4. No ID: create the store unless one with that name exists.
		found, err := c.ListStoresByName(ctx, st.Spec.Name)
		if err != nil {
			return unexpected(err), nil
		}
		if len(found) > 0 {
			ids := make([]string, 0, len(found))
			for _, s := range found {
				ids = append(ids, s.ID)
			}
			return result{Reason: v1alpha1.ReasonStoreNameConflict, Message: fmt.Sprintf(
				"Stores named %q already exist on the server (%s); pin the one to use in spec.storeId",
				st.Spec.Name, strings.Join(ids, ", "))}, nil
		}
		created, err := c.CreateStore(ctx, st.Spec.Name)
		if err != nil {
			return unexpected(err), nil
		}
		st.Status.StoreID = created.ID
		// Record the ID at once: after a crash here, the next pass would
		// only see a store with this name and report StoreNameConflict.
		if err := r.Client.Status().Update(ctx, st); err != nil {
			return result{}, fmt.Errorf("record the new store ID %s: %w", created.ID, err)
		}
		p.event(st, v1alpha1.EventStoreCreated, "Created store %s", created.ID)
		p.flush(r.Recorder) // the store exists whatever happens next
	}

	// 5. One owner per store ID within the namespace.
	if older, err := r.olderOwner(ctx, st); err != nil {
		return result{}, err
	} else if older != "" {
		return result{Reason: v1alpha1.ReasonStoreIDConflict, ServerCalled: true, Message: fmt.Sprintf(
			"FGAStore %q already owns store %s on server %q", older, st.Status.StoreID, st.Spec.ServerRef.Name)}, nil
	}

	// 6. Ask for the ID to be pinned.
	if pinned == "" {
		status.SetStoreIDNotPinned(st, st.Status.StoreID)
	} else {
		status.ClearStoreIDNotPinned(st)
	}

	// 7. Publish.
	if cm := st.Spec.PublishConnection.ConfigMap; cm != nil {
		err := publish.Publish(ctx, r.Client, r.APIReader, st, cm.Name, map[string]string{
			v1alpha1.KeyAPIURL:  apiURL(srv),
			v1alpha1.KeyStoreID: st.Status.StoreID,
		})
		if err != nil {
			if res, ok := publishResult(err); ok {
				return res, nil
			}
			return result{}, err
		}
	}
	return succeeded("Store " + st.Status.StoreID + " is ready"), nil
}

// olderOwner returns the name of an older FGAStore of the namespace that
// resolves to the same server and store ID, or "".
func (r *FGAStoreReconciler) olderOwner(ctx context.Context, st *v1alpha1.FGAStore) (string, error) {
	key := StoreKey(st)
	list := &v1alpha1.FGAStoreList{}
	if err := r.Client.List(ctx, list, client.InNamespace(st.Namespace), client.MatchingFields{IndexStoreKey: key}); err != nil {
		return "", err
	}
	for i := range list.Items {
		o := &list.Items[i]
		if o.UID == st.UID || StoreKey(o) != key {
			continue
		}
		if older(o, st) {
			return o.Name, nil
		}
	}
	return "", nil
}

// older orders objects by creation time, then name.
func older(a, b client.Object) bool {
	ta, tb := a.GetCreationTimestamp(), b.GetCreationTimestamp()
	if !ta.Equal(&tb) {
		return ta.Before(&tb)
	}
	return a.GetName() < b.GetName()
}

// SetupWithManager registers the controller and its watches.
func (r *FGAStoreReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.FGAStore{}).
		Owns(&corev1.ConfigMap{}).
		Watches(&v1alpha1.FGAServer{}, handler.EnqueueRequestsFromMapFunc(r.storesOfServer),
			builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		// A newer store clears StoreIdConflict when the older one goes.
		Watches(&v1alpha1.FGAStore{}, handler.EnqueueRequestsFromMapFunc(r.storesWithSameKey)).
		Named("fgastore").
		Complete(r)
}

func (r *FGAStoreReconciler) storesOfServer(ctx context.Context, o client.Object) []reconcile.Request {
	list := &v1alpha1.FGAStoreList{}
	if err := r.Client.List(ctx, list, client.InNamespace(o.GetNamespace()),
		client.MatchingFields{IndexStoreServerRef: o.GetName()}); err != nil {
		return nil
	}
	return requests(list.Items)
}

func (r *FGAStoreReconciler) storesWithSameKey(ctx context.Context, o client.Object) []reconcile.Request {
	st, ok := o.(*v1alpha1.FGAStore)
	if !ok || StoreKey(st) == "" {
		return nil
	}
	list := &v1alpha1.FGAStoreList{}
	if err := r.Client.List(ctx, list, client.InNamespace(st.Namespace),
		client.MatchingFields{IndexStoreKey: StoreKey(st)}); err != nil {
		return nil
	}
	out := make([]reconcile.Request, 0, len(list.Items))
	for _, s := range list.Items {
		if s.UID != st.UID {
			out = append(out, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&s)})
		}
	}
	return out
}

func requests[T any, PT interface {
	*T
	client.Object
}](items []T) []reconcile.Request {
	out := make([]reconcile.Request, 0, len(items))
	for i := range items {
		out = append(out, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(PT(&items[i]))})
	}
	return out
}
