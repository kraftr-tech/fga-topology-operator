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

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
	"github.com/kraftr-tech/fga-topology-operator/internal/model"
)

var _ = Describe("FGAModel", func() {
	It("publishes the model and its ConfigMap", func() {
		e := newEnv()
		_, st, m := e.stack()
		Expect(m.Status.StoreID).To(Equal(st.Status.StoreID))
		Expect(fga.Models(e.endpoint, st.Status.StoreID)).To(Equal([]string{m.Status.ModelID}))
		compiled, _ := model.Compile(new(shopDSL), nil)
		Expect(m.Status.ModelHash).To(Equal(model.Hash(compiled)))
		Expect(evlog.count(m, corev1.EventTypeNormal, v1alpha1.EventModelPublished)).To(Equal(1))
		Expect(configMap(e.ns, "shop-v1-fga").Data).To(Equal(map[string]string{
			v1alpha1.KeyAPIURL: e.endpoint, v1alpha1.KeyStoreID: st.Status.StoreID, v1alpha1.KeyModelID: m.Status.ModelID,
		}))
	})

	It("keeps one exact model ID per version during an upgrade", func() {
		e := newEnv()
		_, st, v1 := e.stack()
		v2 := e.model("shop-v2", "shop", shopDSL+"    define viewer: [user] or validator\n")
		cur := expectReason(v2, v1alpha1.ReasonSucceeded).(*v1alpha1.FGAModel)
		Expect(cur.Status.ModelID).NotTo(Equal(v1.Status.ModelID))
		Expect(configMap(e.ns, "shop-v1-fga").Data[v1alpha1.KeyModelID]).To(Equal(v1.Status.ModelID))
		Expect(configMap(e.ns, "shop-v2-fga").Data[v1alpha1.KeyModelID]).To(Equal(cur.Status.ModelID))
		Expect(fga.Models(e.endpoint, st.Status.StoreID)).To(HaveLen(2))
	})

	It("reuses an identical model after a loss of status", func() {
		e := newEnv()
		_, st, m := e.stack()
		id := m.Status.ModelID
		m.Status = v1alpha1.FGAModelStatus{}
		Expect(k8sClient.Status().Update(ctx, m)).To(Succeed())
		Eventually(func() int { return evlog.count(m, corev1.EventTypeNormal, v1alpha1.EventModelReused) },
			timeout, interval).Should(Equal(1))
		cur := expectReason(m, v1alpha1.ReasonSucceeded).(*v1alpha1.FGAModel)
		Expect(cur.Status.ModelID).To(Equal(id))
		Expect(fga.Models(e.endpoint, st.Status.StoreID)).To(HaveLen(1))
	})

	It("never changes a published model ID, even when the hash changes", func() {
		e := newEnv()
		_, st, m := e.stack()
		id := m.Status.ModelID
		m.Status.ModelHash = "sha256:from-an-older-library"
		Expect(k8sClient.Status().Update(ctx, m)).To(Succeed())
		fga.ResetCalls(e.endpoint)
		Eventually(func() int { return len(callsOf(e.endpoint, "ReadAuthorizationModel")) }, timeout, interval).
			Should(BeNumerically(">=", 1))
		Expect(get(m).Status.ModelID).To(Equal(id))
		Expect(callsOf(e.endpoint, "WriteAuthorizationModel")).To(BeEmpty())
		Expect(fga.Models(e.endpoint, st.Status.StoreID)).To(HaveLen(1))
	})

	It("reports StoreNotReady", func() {
		e := newEnv()
		expectReason(e.model("shop-v1", "missing", shopDSL), v1alpha1.ReasonStoreNotReady)
	})

	It("reports InvalidModel with the parser's message", func() {
		e := newEnv()
		e.server("openfga")
		expectReason(e.store("shop", "openfga"), v1alpha1.ReasonSucceeded)
		expectReason(e.model("bad", "shop", "model\n  schema 1.1\ntype user\n  relations\n    define x: [nope"),
			v1alpha1.ReasonInvalidModel)
	})

	It("reports ModelRejected with the server's message", func() {
		e := newEnv()
		fga.RejectModels(e.endpoint, true)
		e.server("openfga")
		expectReason(e.store("shop", "openfga"), v1alpha1.ReasonSucceeded)
		expectReason(e.model("shop-v1", "shop", shopDSL), v1alpha1.ReasonModelRejected)
	})

	It("reports ModelNotFound when the published model disappears", func() {
		e := newEnv()
		_, st, m := e.stack()
		fga.DeleteModel(e.endpoint, st.Status.StoreID, m.Status.ModelID)
		expectReason(m, v1alpha1.ReasonModelNotFound)
	})

	It("publishes the model on the new store when the store is pinned to another ID", func() {
		e := newEnv()
		_, st, m := e.stack()
		ts := e.tupleSet("admins", "shop-v1", tk("user:alice", "admin"), tk("user:bob", "admin"))
		expectReason(ts, v1alpha1.ReasonSucceeded)

		other := fga.CreateStore(e.endpoint, "shop-restored")
		ts = get(ts)
		ts.Spec.Tuples = ts.Spec.Tuples[:1] // bob is removed from Git at the same time
		Expect(k8sClient.Update(ctx, ts)).To(Succeed())
		st = get(st)
		st.Spec.StoreID = new(other)
		Expect(k8sClient.Update(ctx, st)).To(Succeed())

		Eventually(func() string { return get(m).Status.StoreID }, timeout, interval).Should(Equal(other))
		cur := expectReason(m, v1alpha1.ReasonSucceeded).(*v1alpha1.FGAModel)
		Expect(evlog.count(cur, corev1.EventTypeNormal, v1alpha1.EventStoreChanged)).To(Equal(1))
		Expect(fga.Models(e.endpoint, other)).To(Equal([]string{cur.Status.ModelID}))
		Expect(configMap(e.ns, "shop-v1-fga").Data[v1alpha1.KeyStoreID]).To(Equal(other))

		Eventually(func() string { return get(ts).Status.StoreID }, timeout, interval).Should(Equal(other))
		for _, c := range callsOf(e.endpoint, "Write") {
			if c.StoreID == other {
				Expect(c.Deletes).To(BeEmpty(), "no delete is sent to the new store")
			}
		}
		Expect(fga.Tuples(e.endpoint, other)).To(ConsistOf(ck("user:alice", "admin")))
	})
})
