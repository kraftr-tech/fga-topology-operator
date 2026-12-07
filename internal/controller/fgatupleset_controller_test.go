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
	"fmt"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
	"github.com/kraftr-tech/fga-topology-operator/internal/openfga/fake"
)

var _ = Describe("FGATupleSet", func() {
	alice := tk("user:alice", "admin")
	bob := tk("user:bob", "admin")
	ops := tk("group:ops#member", "validator")

	It("writes the tuples in one Write pinned to the model, then heals drift", func() {
		e := newEnv()
		_, st, m := e.stack()
		ts := e.tupleSet("admins", "shop-v1", alice, ops)
		cur := expectReason(ts, v1alpha1.ReasonSucceeded).(*v1alpha1.FGATupleSet)
		Expect(cur.Status.Applied).To(ConsistOf(alice, ops))
		Expect(cur.Status.AppliedCount).To(BeEquivalentTo(2))
		Expect(cur.Status.ModelID).To(Equal(m.Status.ModelID))
		Expect(fga.Tuples(e.endpoint, st.Status.StoreID)).To(ConsistOf(
			ck("user:alice", "admin"), ck("group:ops#member", "validator")))
		w := callsOf(e.endpoint, "Write")[0]
		Expect(w.ModelID).To(Equal(m.Status.ModelID))
		Expect(w.Writes).To(HaveLen(2))
		Expect(evlog.count(cur, corev1.EventTypeNormal, v1alpha1.EventTuplesApplied)).To(Equal(1))

		By("restoring a tuple deleted by hand")
		fga.DeleteTuple(e.endpoint, st.Status.StoreID, ck("user:alice", "admin"))
		Eventually(func() int { return len(fga.Tuples(e.endpoint, st.Status.StoreID)) }, timeout, interval).Should(Equal(2))
	})

	It("deletes a tuple removed from the spec (CUJ 4)", func() {
		e := newEnv()
		_, st, _ := e.stack()
		ts := e.tupleSet("admins", "shop-v1", alice, bob)
		expectReason(ts, v1alpha1.ReasonSucceeded)
		ts = get(ts)
		ts.Spec.Tuples = []v1alpha1.TupleKey{bob}
		Expect(k8sClient.Update(ctx, ts)).To(Succeed())
		Eventually(func() any { return fga.Tuples(e.endpoint, st.Status.StoreID) }, timeout, interval).
			Should(ConsistOf(ck("user:bob", "admin")))
		cur := expectReason(ts, v1alpha1.ReasonSucceeded).(*v1alpha1.FGATupleSet)
		Expect(cur.Status.Applied).To(ConsistOf(bob))
		var deleted []fake.Call
		for _, c := range callsOf(e.endpoint, "Write") {
			if len(c.Deletes) > 0 {
				deleted = append(deleted, c)
			}
		}
		// A pass that read a stale status may repeat the delete
		// (on_missing=ignore); only the pass whose status was recorded
		// reports it.
		Expect(deleted).NotTo(BeEmpty())
		for _, c := range deleted {
			Expect(c.Deletes).To(ConsistOf(ck("user:alice", "admin")))
			Expect(c.Writes).To(ConsistOf(ck("user:bob", "admin")), "the delete is sent with the remaining tuples")
		}
		Expect(evlog.notes(cur, v1alpha1.EventTuplesApplied, "deleted 1")).To(Equal(1))
	})

	It("keeps a removed tuple that another set of the store declares, even one without status", func() {
		e := newEnv()
		_, st, _ := e.stack()
		// A model of the same store that never becomes Ready, so that its set has no status.
		e.model("broken", "shop", "model\n  schema 1.1\ntype user\n  relations\n    define x: [nope")
		other := e.tupleSet("others", "broken", bob)
		expectReason(other, v1alpha1.ReasonModelNotReady)

		ts := e.tupleSet("admins", "shop-v1", alice, bob)
		expectReason(ts, v1alpha1.ReasonSucceeded)
		ts = get(ts)
		ts.Spec.Tuples = []v1alpha1.TupleKey{alice}
		Expect(k8sClient.Update(ctx, ts)).To(Succeed())
		expectReason(ts, v1alpha1.ReasonSucceeded)
		Consistently(func() int { return len(fga.Tuples(e.endpoint, st.Status.StoreID)) }, 2*time.Second, interval).
			Should(Equal(2), "bob is kept")

		By("deleting it once no set declares it")
		Expect(k8sClient.Delete(ctx, other)).To(Succeed())
		ts = get(ts)
		ts.Spec.Tuples = []v1alpha1.TupleKey{alice, bob}
		Expect(k8sClient.Update(ctx, ts)).To(Succeed())
		expectReason(ts, v1alpha1.ReasonSucceeded)
		ts = get(ts)
		ts.Spec.Tuples = []v1alpha1.TupleKey{alice}
		Expect(k8sClient.Update(ctx, ts)).To(Succeed())
		Eventually(func() int { return len(fga.Tuples(e.endpoint, st.Status.StoreID)) }, timeout, interval).Should(Equal(1))
	})

	It("re-sends every tuple against the new model on a modelRef change (CUJ 2)", func() {
		e := newEnv()
		e.stack()
		ts := e.tupleSet("admins", "shop-v1", alice)
		expectReason(ts, v1alpha1.ReasonSucceeded)
		v2 := e.model("shop-v2", "shop", shopDSL+"    define viewer: [user] or validator\n")
		v2cur := expectReason(v2, v1alpha1.ReasonSucceeded).(*v1alpha1.FGAModel)
		ts = get(ts)
		ts.Spec.ModelRef.Name = "shop-v2"
		Expect(k8sClient.Update(ctx, ts)).To(Succeed())
		Eventually(func() string { return get(ts).Status.ModelID }, timeout, interval).Should(Equal(v2cur.Status.ModelID))
		var pinned bool
		for _, c := range callsOf(e.endpoint, "Write") {
			pinned = pinned || (c.ModelID == v2cur.Status.ModelID && len(c.Writes) == 1)
		}
		Expect(pinned).To(BeTrue())
	})

	It("makes no Write for an empty set", func() {
		e := newEnv()
		e.stack()
		ts := e.tupleSet("empty", "shop-v1")
		expectReason(ts, v1alpha1.ReasonSucceeded)
		Consistently(func() int { return len(callsOf(e.endpoint, "Write")) }, 2*time.Second, interval).Should(BeZero())
	})

	It("issues no delete after a loss of status and rebuilds applied", func() {
		e := newEnv()
		e.stack()
		ts := e.tupleSet("admins", "shop-v1", alice, bob)
		expectReason(ts, v1alpha1.ReasonSucceeded)
		ts = get(ts)
		ts.Status = v1alpha1.FGATupleSetStatus{}
		Expect(k8sClient.Status().Update(ctx, ts)).To(Succeed())
		Eventually(func() int32 { return get(ts).Status.AppliedCount }, timeout, interval).Should(BeEquivalentTo(2))
		for _, c := range callsOf(e.endpoint, "Write") {
			Expect(c.Deletes).To(BeEmpty())
		}
	})

	It("reports ModelNotReady", func() {
		e := newEnv()
		expectReason(e.tupleSet("admins", "missing", alice), v1alpha1.ReasonModelNotReady)
	})

	It("reports InvalidTuple with the server's message, applying nothing", func() {
		e := newEnv()
		_, st, _ := e.stack()
		ts := e.tupleSet("admins", "shop-v1", alice, tk("user:alice", "owner"))
		cur := expectReason(ts, v1alpha1.ReasonInvalidTuple)
		Expect(conditions(cur)[0].Message).NotTo(BeEmpty())
		Expect(fga.Tuples(e.endpoint, st.Status.StoreID)).To(BeEmpty())
	})

	It("reports WriteLimitExceeded when the server limit is below 100", func() {
		e := newEnv()
		fga.SetWriteLimit(e.endpoint, 1)
		e.stack()
		expectReason(e.tupleSet("admins", "shop-v1", alice, bob), v1alpha1.ReasonWriteLimitExceeded)
	})

	It("reports UnsupportedServerVersion on a server that ignores the conflict options", func() {
		e := newEnv()
		fga.SetOldServer(e.endpoint, true)
		e.stack()
		// The first Write succeeds; the resync fails on the existing tuple.
		expectReason(e.tupleSet("admins", "shop-v1", alice), v1alpha1.ReasonUnsupportedServer)
	})

	It("reports ServerUnreachable on a set that has not converged", func() {
		e := newEnv()
		e.stack()
		fga.SetDown(e.endpoint, true)
		expectReason(e.tupleSet("admins", "shop-v1", alice), v1alpha1.ReasonServerUnreachable)
	})

	It("makes no call to the server when the custom resources are deleted (CUJ 5)", func() {
		e := newEnv()
		srv, st, m := e.stack()
		ts := e.tupleSet("admins", "shop-v1", alice)
		expectReason(ts, v1alpha1.ReasonSucceeded)
		for _, o := range []client.Object{ts, m, st, srv} {
			Expect(k8sClient.Delete(ctx, o)).To(Succeed())
		}
		for _, o := range []client.Object{ts, m, st, srv} {
			Eventually(func() error { return k8sClient.Get(ctx, client.ObjectKeyFromObject(o), o) }, timeout, interval).
				ShouldNot(Succeed(), fmt.Sprintf("%T deleted", o))
		}
		fga.ResetCalls(e.endpoint)
		Consistently(func() []fake.Call { return fga.Calls(e.endpoint) }, 3*time.Second, interval).Should(BeEmpty())
		Expect(fga.Stores(e.endpoint)).To(HaveLen(1), "the store stays on the server")
		Expect(fga.Tuples(e.endpoint, st.Status.StoreID)).To(HaveLen(1), "the tuples stay on the server")
	})
})
