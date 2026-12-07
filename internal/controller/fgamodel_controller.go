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

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
	"github.com/kraftr-tech/fga-topology-operator/internal/model"
	"github.com/kraftr-tech/fga-topology-operator/internal/openfga"
	"github.com/kraftr-tech/fga-topology-operator/internal/publish"
	"github.com/kraftr-tech/fga-topology-operator/internal/status"
)

const kindModel = "FGAModel"

// FGAModelReconciler publishes one immutable model version and its ID.
type FGAModelReconciler struct {
	*Deps
}

// Reconcile implements steps 1 to 6 of the FGAModel reconcile.
func (r *FGAModelReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	m := &v1alpha1.FGAModel{}
	if err := r.Client.Get(ctx, req.NamespacedName, m); err != nil {
		if apierrors.IsNotFound(err) {
			r.forget(kindModel, req.NamespacedName)
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if skipReconcile(m) {
		return ctrl.Result{}, nil
	}
	p := &pass{}
	converged, err := r.startPass(ctx, m)
	if err != nil {
		return requeueOnConflict(err)
	}
	res, err := r.reconcile(ctx, p, m)
	if err != nil {
		return ignoreTerminating(ctx, err)
	}
	return r.finish(ctx, p, m, kindModel, converged, res)
}

// readyStore returns the FGAStore of m when it is Ready for its current generation.
func readyStore(ctx context.Context, c client.Client, namespace, name string) (*v1alpha1.FGAStore, string, error) {
	st := &v1alpha1.FGAStore{}
	if err := c.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, st); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, fmt.Sprintf("FGAStore %q not found", name), nil
		}
		return nil, "", err
	}
	if !status.Converged(st) || st.Status.StoreID == "" {
		return nil, fmt.Sprintf("FGAStore %q is not Ready", name), nil
	}
	return st, "", nil
}

func (r *FGAModelReconciler) reconcile(ctx context.Context, p *pass, m *v1alpha1.FGAModel) (result, error) {
	// 1. Wait for the store.
	st, why, err := readyStore(ctx, r.Client, m.Namespace, m.Spec.StoreRef.Name)
	if err != nil {
		return result{}, err
	}
	if st == nil {
		return result{Reason: v1alpha1.ReasonStoreNotReady, Message: why}, nil
	}

	// 2-3. Compile and hash.
	compiled, err := model.Compile(m.Spec.DSL, m.Spec.JSON)
	if err != nil {
		return result{Reason: v1alpha1.ReasonInvalidModel, Message: err.Error()}, nil
	}
	hash := model.Hash(compiled)

	c, srv, err := r.resolver().Resolve(ctx, m.Namespace, st.Spec.ServerRef.Name)
	if err != nil {
		return unexpected(err), nil
	}
	storeID := st.Status.StoreID

	// 4. Known model ID on the same store: check that it still exists. The
	// published ID never changes, even if the hash does.
	if m.Status.StoreID != "" && m.Status.StoreID != storeID {
		p.event(m, v1alpha1.EventStoreChanged, "Store changed from %s to %s; publishing the model on the new store",
			m.Status.StoreID, storeID)
		m.Status.ModelID, m.Status.ModelHash = "", ""
	}
	if m.Status.ModelID != "" {
		if _, err := c.ReadAuthorizationModel(ctx, storeID, m.Status.ModelID); err != nil {
			if openfga.IsKind(err, openfga.KindNotFound) {
				return result{Reason: v1alpha1.ReasonModelNotFound, Message: fmt.Sprintf(
					"Model %s no longer exists in store %s; the published ID must not change silently", m.Status.ModelID, storeID)}, nil
			}
			return unexpected(err), nil
		}
	} else {
		// 5. Reuse an identical model, or write it.
		id, reused, res, ok := r.findOrWrite(ctx, c, storeID, compiled, hash)
		if !ok {
			return res, nil
		}
		m.Status.StoreID, m.Status.ModelID, m.Status.ModelHash = storeID, id, hash
		if reused {
			p.event(m, v1alpha1.EventModelReused, "Reused model %s of store %s", id, storeID)
		} else {
			p.event(m, v1alpha1.EventModelPublished, "Published model %s to store %s", id, storeID)
		}
	}
	m.Status.StoreID = storeID

	// 6. Publish.
	if cm := m.Spec.PublishConnection.ConfigMap; cm != nil {
		err := publish.Publish(ctx, r.Client, r.APIReader, m, cm.Name, map[string]string{
			v1alpha1.KeyAPIURL:  apiURL(srv),
			v1alpha1.KeyStoreID: storeID,
			v1alpha1.KeyModelID: m.Status.ModelID,
		})
		if err != nil {
			if res, ok := publishResult(err); ok {
				return res, nil
			}
			return result{}, err
		}
	}
	return succeeded("Model " + m.Status.ModelID + " is published"), nil
}

func (r *FGAModelReconciler) findOrWrite(ctx context.Context, c openfga.Client, storeID string,
	compiled *openfgav1.AuthorizationModel, hash string) (id string, reused bool, res result, ok bool) {
	err := c.ReadAuthorizationModels(ctx, storeID, func(existing *openfgav1.AuthorizationModel) bool {
		if model.Hash(existing) == hash {
			id = existing.GetId()
			return false
		}
		return true
	})
	if err != nil {
		return "", false, unexpected(err), false
	}
	if id != "" {
		return id, true, result{}, true
	}
	id, err = c.WriteAuthorizationModel(ctx, storeID, compiled)
	if err != nil {
		if openfga.IsKind(err, openfga.KindValidation) {
			e := openfga.Classify(err)
			return "", false, result{Reason: v1alpha1.ReasonModelRejected, Message: e.Message}, false
		}
		return "", false, unexpected(err), false
	}
	return id, false, result{}, true
}

// SetupWithManager registers the controller and its watches.
func (r *FGAModelReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.FGAModel{}).
		Owns(&corev1.ConfigMap{}).
		Watches(&v1alpha1.FGAStore{}, handler.EnqueueRequestsFromMapFunc(r.modelsOfStore)).
		Named("fgamodel").
		Complete(r)
}

func (r *FGAModelReconciler) modelsOfStore(ctx context.Context, o client.Object) []reconcile.Request {
	list := &v1alpha1.FGAModelList{}
	if err := r.Client.List(ctx, list, client.InNamespace(o.GetNamespace()),
		client.MatchingFields{IndexModelStoreRef: o.GetName()}); err != nil {
		return nil
	}
	return requests(list.Items)
}
