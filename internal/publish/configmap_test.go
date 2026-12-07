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

package publish

import (
	"context"
	"errors"
	"fmt"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

var nsCounter int

func newNamespace(t *testing.T) string {
	t.Helper()
	nsCounter++
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("publish-%d", nsCounter)}}
	if err := k8sClient.Create(context.Background(), ns); err != nil {
		t.Fatal(err)
	}
	return ns.Name
}

func newOwner(t *testing.T, ns, name string) *v1alpha1.FGAStore {
	t.Helper()
	s := &v1alpha1.FGAStore{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec:       v1alpha1.FGAStoreSpec{ServerRef: v1alpha1.LocalObjectReference{Name: "srv"}, Name: "shop"},
	}
	if err := k8sClient.Create(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	return s
}

func getCM(t *testing.T, ns, name string) *corev1.ConfigMap {
	t.Helper()
	cm := &corev1.ConfigMap{}
	if err := k8sClient.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: name}, cm); err != nil {
		t.Fatal(err)
	}
	return cm
}

func TestPublishCreatesAndRestores(t *testing.T) {
	ctx := context.Background()
	ns := newNamespace(t)
	owner := newOwner(t, ns, "shop")
	data := map[string]string{v1alpha1.KeyStoreID: "01ABC"}
	if err := Publish(ctx, k8sClient, k8sClient, owner, "shop-fga", data); err != nil {
		t.Fatal(err)
	}
	cm := getCM(t, ns, "shop-fga")
	if cm.Labels[v1alpha1.LabelManagedBy] != v1alpha1.ManagedByValue {
		t.Error("label missing")
	}
	if len(cm.OwnerReferences) != 1 || cm.OwnerReferences[0].UID != owner.UID || !*cm.OwnerReferences[0].Controller {
		t.Errorf("ownerReferences %+v", cm.OwnerReferences)
	}
	if cm.Data[v1alpha1.KeyStoreID] != "01ABC" {
		t.Errorf("data %v", cm.Data)
	}

	// A manual edit is overwritten on the next publication.
	cm.Data[v1alpha1.KeyStoreID] = "edited"
	if err := k8sClient.Update(ctx, cm, client.FieldOwner("kubectl-edit")); err != nil {
		t.Fatal(err)
	}
	if err := Publish(ctx, k8sClient, k8sClient, owner, "shop-fga", data); err != nil {
		t.Fatal(err)
	}
	if got := getCM(t, ns, "shop-fga").Data[v1alpha1.KeyStoreID]; got != "01ABC" {
		t.Errorf("manual edit not restored: %s", got)
	}

	// New data is applied.
	data[v1alpha1.KeyModelID] = "01DEF"
	if err := Publish(ctx, k8sClient, k8sClient, owner, "shop-fga", data); err != nil {
		t.Fatal(err)
	}
	if got := getCM(t, ns, "shop-fga").Data[v1alpha1.KeyModelID]; got != "01DEF" {
		t.Errorf("update not applied: %s", got)
	}
}

func TestPublishRefusesUnlabeledConfigMap(t *testing.T) {
	ctx := context.Background()
	ns := newNamespace(t)
	owner := newOwner(t, ns, "shop")
	foreign := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "app-config"},
		Data: map[string]string{"x": "y"}}
	if err := k8sClient.Create(ctx, foreign); err != nil {
		t.Fatal(err)
	}
	err := Publish(ctx, k8sClient, k8sClient, owner, "app-config", map[string]string{"a": "b"})
	if !errors.Is(err, ErrForeignConfigMap) {
		t.Fatalf("want ErrForeignConfigMap, got %v", err)
	}
	cm := getCM(t, ns, "app-config")
	if len(cm.OwnerReferences) != 0 || cm.Labels[v1alpha1.LabelManagedBy] != "" || cm.Data["a"] != "" {
		t.Errorf("foreign ConfigMap modified: %+v", cm)
	}
}

func TestPublishRefusesConfigMapOfAnotherOwner(t *testing.T) {
	ctx := context.Background()
	ns := newNamespace(t)
	first := newOwner(t, ns, "first")
	second := newOwner(t, ns, "second")
	if err := Publish(ctx, k8sClient, k8sClient, first, "shared", map[string]string{"a": "1"}); err != nil {
		t.Fatal(err)
	}
	err := Publish(ctx, k8sClient, k8sClient, second, "shared", map[string]string{"a": "2"})
	if !errors.Is(err, ErrForeignConfigMap) {
		t.Fatalf("want ErrForeignConfigMap, got %v", err)
	}
	if getCM(t, ns, "shared").Data["a"] != "1" {
		t.Error("ConfigMap of another owner modified")
	}
}

func TestPublishRefusesConfigMapOfOlderOwnerWithSameName(t *testing.T) {
	ctx := context.Background()
	ns := newNamespace(t)
	owner := newOwner(t, ns, "shop")
	stale := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: ns, Name: "shop-fga",
			Labels: map[string]string{v1alpha1.LabelManagedBy: v1alpha1.ManagedByValue},
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: v1alpha1.GroupVersion.String(), Kind: "FGAStore", Name: "shop",
				UID: "00000000-0000-0000-0000-000000000001", Controller: new(true),
			}},
		},
		Data: map[string]string{v1alpha1.KeyStoreID: "old"},
	}
	if err := k8sClient.Create(ctx, stale); err != nil {
		t.Fatal(err)
	}
	err := Publish(ctx, k8sClient, k8sClient, owner, "shop-fga", map[string]string{v1alpha1.KeyStoreID: "new"})
	if !errors.Is(err, ErrForeignConfigMap) {
		t.Fatalf("want ErrForeignConfigMap, got %v", err)
	}
}

// notFoundReader pretends that no ConfigMap exists, as a stale cache and a
// lost race with another writer would.
type notFoundReader struct{ client.Client }

func (notFoundReader) Get(_ context.Context, key client.ObjectKey, _ client.Object, _ ...client.GetOption) error {
	return apierrors.NewNotFound(schema.GroupResource{Resource: "configmaps"}, key.Name)
}

func TestPublishApplyConflict(t *testing.T) {
	ctx := context.Background()
	ns := newNamespace(t)
	owner := newOwner(t, ns, "shop")
	other := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "raced"},
		Data: map[string]string{v1alpha1.KeyStoreID: "someone-else"}}
	if err := k8sClient.Create(ctx, other, client.FieldOwner("other-writer")); err != nil {
		t.Fatal(err)
	}
	stub := notFoundReader{k8sClient}
	err := Publish(ctx, stub, stub, owner, "raced", map[string]string{v1alpha1.KeyStoreID: "mine"})
	if !errors.Is(err, ErrApplyConflict) {
		t.Fatalf("want ErrApplyConflict, got %v", err)
	}
}

type failingReader struct{ client.Client }

func (failingReader) Get(context.Context, client.ObjectKey, client.Object, ...client.GetOption) error {
	return errors.New("boom")
}

func TestPublishReadError(t *testing.T) {
	ns := newNamespace(t)
	owner := newOwner(t, ns, "shop")
	stub := failingReader{k8sClient}
	if err := Publish(context.Background(), stub, stub, owner, "x", nil); err == nil || errors.Is(err, ErrForeignConfigMap) {
		t.Fatalf("want a read error, got %v", err)
	}
}
