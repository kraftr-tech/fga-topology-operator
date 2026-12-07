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
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

var _ = Describe("FGAStore", func() {
	It("creates the store, publishes it and asks for the ID to be pinned", func() {
		e := newEnv()
		e.server("openfga")
		st := e.store("shop", "openfga")
		cur := expectReason(st, v1alpha1.ReasonSucceeded).(*v1alpha1.FGAStore)

		Expect(fga.Stores(e.endpoint)).To(HaveLen(1))
		id := fga.Stores(e.endpoint)[0].ID
		Expect(cur.Status.StoreID).To(Equal(id))
		Expect(evlog.count(cur, corev1.EventTypeNormal, v1alpha1.EventStoreCreated)).To(Equal(1))

		pin := meta.FindStatusCondition(cur.Status.Conditions, v1alpha1.ConditionStoreIDNotPinned)
		Expect(pin).NotTo(BeNil())
		Expect(pin.Status).To(Equal(metav1.ConditionTrue))
		Expect(pin.Message).To(ContainSubstring(id))

		cm := configMap(e.ns, "shop-fga")
		Expect(cm.Data).To(Equal(map[string]string{v1alpha1.KeyAPIURL: e.endpoint, v1alpha1.KeyStoreID: id}))

		By("pinning the ID")
		cur.Spec.StoreID = new(id)
		Expect(k8sClient.Update(ctx, cur)).To(Succeed())
		Eventually(func() *metav1.Condition {
			return meta.FindStatusCondition(get(st).Status.Conditions, v1alpha1.ConditionStoreIDNotPinned)
		}, timeout, interval).Should(BeNil())
		expectReason(st, v1alpha1.ReasonSucceeded)
		Expect(fga.Stores(e.endpoint)).To(HaveLen(1), "no second store")
	})

	It("publishes clientEndpoint as FGA_API_URL", func() {
		e := newEnv()
		e.server("openfga", func(s *v1alpha1.FGAServer) { s.Spec.ClientEndpoint = "https://openfga.example.com" })
		st := e.store("shop", "openfga")
		expectReason(st, v1alpha1.ReasonSucceeded)
		Expect(configMap(e.ns, "shop-fga").Data[v1alpha1.KeyAPIURL]).To(Equal("https://openfga.example.com"))
	})

	It("adopts a pinned store and finds it again after a loss of status", func() {
		e := newEnv()
		id := fga.CreateStore(e.endpoint, "shop")
		e.server("openfga")
		st := e.store("shop", "openfga", func(s *v1alpha1.FGAStore) { s.Spec.StoreID = new(id) })
		cur := expectReason(st, v1alpha1.ReasonSucceeded).(*v1alpha1.FGAStore)
		Expect(cur.Status.StoreID).To(Equal(id))
		Expect(evlog.count(cur, corev1.EventTypeNormal, v1alpha1.EventStoreAdopted)).To(Equal(1))

		cur.Status = v1alpha1.FGAStoreStatus{}
		Expect(k8sClient.Status().Update(ctx, cur)).To(Succeed())
		Eventually(func() string { return get(st).Status.StoreID }, timeout, interval).Should(Equal(id))
		Expect(fga.Stores(e.endpoint)).To(HaveLen(1))
	})

	It("reports ServerNotFound", func() {
		e := newEnv()
		expectReason(e.store("shop", "missing"), v1alpha1.ReasonServerNotFound)
	})

	It("reports StoreNameConflict when a store with that name exists", func() {
		e := newEnv()
		id := fga.CreateStore(e.endpoint, "shop")
		e.server("openfga")
		cur := expectReason(e.store("shop", "openfga"), v1alpha1.ReasonStoreNameConflict)
		Expect(meta.FindStatusCondition(conditions(cur), v1alpha1.ConditionReady).Message).To(ContainSubstring(id))
		Expect(fga.Stores(e.endpoint)).To(HaveLen(1), "no store created")
	})

	It("reports StoreNotFound for a pinned ID that does not exist, and never recreates it", func() {
		e := newEnv()
		e.server("openfga")
		st := e.store("shop", "openfga", func(s *v1alpha1.FGAStore) { s.Spec.StoreID = new("01HV000000000000000000000A") })
		expectReason(st, v1alpha1.ReasonStoreNotFound)
		Expect(callsOf(e.endpoint, "CreateStore")).To(BeEmpty())
	})

	It("turns a crash between CreateStore and the status write into StoreNameConflict", func() {
		e := newEnv()
		fga.FailAfter(e.endpoint, "CreateStore", 1)
		e.server("openfga")
		cur := expectReason(e.store("shop", "openfga"), v1alpha1.ReasonStoreNameConflict)
		Expect(fga.Stores(e.endpoint)).To(HaveLen(1))
		Expect(meta.FindStatusCondition(conditions(cur), v1alpha1.ConditionReady).Message).
			To(ContainSubstring(fga.Stores(e.endpoint)[0].ID))
	})

	It("refuses a second owner of the same store ID (StoreIdConflict), until the first goes", func() {
		e := newEnv()
		id := fga.CreateStore(e.endpoint, "shop")
		e.server("openfga")
		first := e.store("first", "openfga", func(s *v1alpha1.FGAStore) { s.Spec.StoreID = new(id) })
		expectReason(first, v1alpha1.ReasonSucceeded)
		second := e.store("second", "openfga", func(s *v1alpha1.FGAStore) { s.Spec.StoreID = new(id) })
		cur := expectReason(second, v1alpha1.ReasonStoreIDConflict)
		Expect(meta.FindStatusCondition(conditions(cur), v1alpha1.ConditionReady).Message).To(ContainSubstring("first"))
		Expect(k8sClient.Get(ctx, objKey(e.ns, "second-fga"), &corev1.ConfigMap{})).NotTo(Succeed(), "nothing published")

		Expect(k8sClient.Delete(ctx, first)).To(Succeed())
		expectReason(second, v1alpha1.ReasonSucceeded)
	})

	It("reports ConfigMapConflict for a ConfigMap it does not own", func() {
		e := newEnv()
		Expect(k8sClient.Create(ctx, &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Namespace: e.ns, Name: "shop-fga"}, Data: map[string]string{"x": "y"},
		})).To(Succeed())
		e.server("openfga")
		expectReason(e.store("shop", "openfga"), v1alpha1.ReasonConfigMapConflict)
		Expect(configMap(e.ns, "shop-fga").Data).To(Equal(map[string]string{"x": "y"}))
	})

	It("reports ConfigMapApplyConflict when another writer wins the race", func() {
		e := newEnv()
		Expect(k8sClient.Create(ctx, &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Namespace: e.ns, Name: "shop-fga"},
			Data:       map[string]string{v1alpha1.KeyStoreID: "someone-else"},
		})).To(Succeed())
		hidden.hide(e.ns, "shop-fga")
		e.server("openfga")
		expectReason(e.store("shop", "openfga"), v1alpha1.ReasonConfigMapApplyConflict)
	})
})
