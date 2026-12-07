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

// Package publish writes the ConfigMaps that hand connection details to
// consumers, with server-side apply, and refuses to touch a ConfigMap the
// publishing object does not own.
package publish

import (
	"context"
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	corev1ac "k8s.io/client-go/applyconfigurations/core/v1"
	metav1ac "k8s.io/client-go/applyconfigurations/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

// FieldManager is the server-side apply field manager of the operator.
const FieldManager = "fga-topology-operator"

var (
	// ErrApplyConflict means another writer created the ConfigMap between
	// the read and the first apply (reason ConfigMapApplyConflict, retried).
	ErrApplyConflict = errors.New("another writer created the ConfigMap before the first apply")
	// ErrForeignConfigMap means a ConfigMap with that name exists without a
	// controller ownerReference to the publishing object (reason ConfigMapConflict).
	ErrForeignConfigMap = errors.New("a ConfigMap with this name exists and is not owned by this object")
)

// Publish creates or updates the ConfigMap `name` in the namespace of owner
// with data. c is the cached client (its ConfigMap cache only holds labeled
// ConfigMaps); apiReader confirms a cache miss with an uncached GET.
func Publish(ctx context.Context, c client.Client, apiReader client.Reader, owner client.Object, name string, data map[string]string) error {
	key := types.NamespacedName{Namespace: owner.GetNamespace(), Name: name}
	existing := &corev1.ConfigMap{}
	err := c.Get(ctx, key, existing)
	if apierrors.IsNotFound(err) {
		err = apiReader.Get(ctx, key, existing)
	}
	switch {
	case apierrors.IsNotFound(err):
		return apply(ctx, c, owner, key, data, false)
	case err != nil:
		return fmt.Errorf("read ConfigMap %s: %w", key, err)
	case ownedBy(existing, owner):
		return apply(ctx, c, owner, key, data, true)
	default:
		return fmt.Errorf("%w: %s", ErrForeignConfigMap, key)
	}
}

func ownedBy(cm *corev1.ConfigMap, owner client.Object) bool {
	for _, ref := range cm.GetOwnerReferences() {
		if ref.Controller != nil && *ref.Controller && ref.UID == owner.GetUID() {
			return true
		}
	}
	return false
}

func apply(ctx context.Context, c client.Client, owner client.Object, key types.NamespacedName, data map[string]string, force bool) error {
	gvk, err := apiutil.GVKForObject(owner, c.Scheme())
	if err != nil {
		return err
	}
	cm := corev1ac.ConfigMap(key.Name, key.Namespace).
		WithLabels(map[string]string{v1alpha1.LabelManagedBy: v1alpha1.ManagedByValue}).
		WithOwnerReferences(metav1ac.OwnerReference().
			WithAPIVersion(gvk.GroupVersion().String()).
			WithKind(gvk.Kind).
			WithName(owner.GetName()).
			WithUID(owner.GetUID()).
			WithController(true).
			WithBlockOwnerDeletion(true)).
		WithData(data)
	opts := []client.ApplyOption{client.FieldOwner(FieldManager)}
	if force {
		opts = append(opts, client.ForceOwnership)
	}
	if err := c.Apply(ctx, cm, opts...); err != nil {
		if !force && apierrors.IsConflict(err) {
			return fmt.Errorf("%w: %s: %v", ErrApplyConflict, key, err)
		}
		return fmt.Errorf("apply ConfigMap %s: %w", key, err)
	}
	return nil
}
