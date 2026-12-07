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
	"errors"
	"fmt"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

func TestSkipReconcile(t *testing.T) {
	m := &v1alpha1.FGAModel{}
	if skipReconcile(m) {
		t.Fatal("an object that is not being deleted was skipped")
	}
	now := metav1.Now()
	m.DeletionTimestamp = &now
	if !skipReconcile(m) {
		t.Fatal("an object being deleted was not skipped")
	}
}

func TestIgnoreTerminating(t *testing.T) {
	terminating := apierrors.NewForbidden(schema.GroupResource{Resource: "configmaps"}, "shop-fga",
		errors.New("unable to create new content in namespace shop because it is being terminated"))
	terminating.ErrStatus.Details.Causes = []metav1.StatusCause{{Type: corev1.NamespaceTerminatingCause}}

	res, err := ignoreTerminating(context.Background(), fmt.Errorf("apply ConfigMap shop/shop-fga: %w", terminating))
	if err != nil || !res.IsZero() {
		t.Fatalf("terminating namespace: got %v, %v; want no requeue and no error", res, err)
	}

	other := apierrors.NewForbidden(schema.GroupResource{Resource: "configmaps"}, "shop-fga", errors.New("denied"))
	if _, err := ignoreTerminating(context.Background(), other); !errors.Is(err, other) {
		t.Fatalf("other error: got %v, want it returned", err)
	}
}
