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

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

// Field index names.
const (
	// IndexStoreServerRef indexes FGAStore by spec.serverRef.name.
	IndexStoreServerRef = "spec.serverRef.name"
	// IndexStoreKey indexes FGAStore by <spec.serverRef.name>/<resolved store ID>.
	IndexStoreKey = "storeKey"
	// IndexModelStoreRef indexes FGAModel by spec.storeRef.name.
	IndexModelStoreRef = "spec.storeRef.name"
	// IndexTupleSetModelRef indexes FGATupleSet by spec.modelRef.name.
	IndexTupleSetModelRef = "spec.modelRef.name"
)

// StoreKey returns the storeKey of a store: <serverRef>/<spec.storeId, else
// status.storeId>, or "" when neither ID is set.
func StoreKey(s *v1alpha1.FGAStore) string {
	id := s.Status.StoreID
	if s.Spec.StoreID != nil && *s.Spec.StoreID != "" {
		id = *s.Spec.StoreID
	}
	if id == "" {
		return ""
	}
	return s.Spec.ServerRef.Name + "/" + id
}

// SetupIndexes registers the field indexes used by the reconcilers.
func SetupIndexes(ctx context.Context, mgr ctrl.Manager) error {
	idx := mgr.GetFieldIndexer()
	if err := idx.IndexField(ctx, &v1alpha1.FGAStore{}, IndexStoreServerRef, func(o client.Object) []string {
		return []string{o.(*v1alpha1.FGAStore).Spec.ServerRef.Name}
	}); err != nil {
		return err
	}
	if err := idx.IndexField(ctx, &v1alpha1.FGAStore{}, IndexStoreKey, func(o client.Object) []string {
		if k := StoreKey(o.(*v1alpha1.FGAStore)); k != "" {
			return []string{k}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := idx.IndexField(ctx, &v1alpha1.FGAModel{}, IndexModelStoreRef, func(o client.Object) []string {
		return []string{o.(*v1alpha1.FGAModel).Spec.StoreRef.Name}
	}); err != nil {
		return err
	}
	return idx.IndexField(ctx, &v1alpha1.FGATupleSet{}, IndexTupleSetModelRef, func(o client.Object) []string {
		return []string{o.(*v1alpha1.FGATupleSet).Spec.ModelRef.Name}
	})
}
