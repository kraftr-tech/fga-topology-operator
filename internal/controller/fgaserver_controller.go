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

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

const kindServer = "FGAServer"

// FGAServerReconciler checks that an FGAServer is reachable and that its
// credentials are accepted.
type FGAServerReconciler struct {
	*Deps
}

// Reconcile builds the client and calls ListStores with page size 1.
func (r *FGAServerReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	srv := &v1alpha1.FGAServer{}
	if err := r.Client.Get(ctx, req.NamespacedName, srv); err != nil {
		if apierrors.IsNotFound(err) {
			r.forget(kindServer, req.NamespacedName)
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if skipReconcile(srv) {
		return ctrl.Result{}, nil
	}
	p := &pass{}
	converged, err := r.startPass(ctx, srv)
	if err != nil {
		return requeueOnConflict(err)
	}
	return r.finish(ctx, p, srv, kindServer, converged, r.reconcile(ctx, srv))
}

func (r *FGAServerReconciler) reconcile(ctx context.Context, srv *v1alpha1.FGAServer) result {
	c, err := r.resolver().ForServer(ctx, srv)
	if err != nil {
		return unexpected(err)
	}
	if err := c.Ping(ctx); err != nil {
		return unexpected(err)
	}
	return succeeded("The server is reachable and accepts the credentials")
}

// SetupWithManager registers the controller. Secrets are not watched: a
// rotated Secret is used from the next resync.
func (r *FGAServerReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.FGAServer{}).
		Named("fgaserver").
		Complete(r)
}
