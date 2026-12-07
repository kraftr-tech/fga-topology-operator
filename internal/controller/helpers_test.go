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
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
	"github.com/kraftr-tech/fga-topology-operator/internal/openfga"
	"github.com/kraftr-tech/fga-topology-operator/internal/openfga/fake"
	"github.com/kraftr-tech/fga-topology-operator/internal/status"
)

const (
	timeout  = 20 * time.Second
	interval = 100 * time.Millisecond
)

const shopDSL = `model
  schema 1.1

type user

type group
  relations
    define member: [user]

type api
  relations
    define admin: [user, group#member]
    define validator: [user, group#member] or admin
`

var envCounter atomic.Int32

// env is one isolated test environment: a namespace and a fake endpoint.
type env struct {
	ns       string
	endpoint string
}

func newEnv() env {
	n := envCounter.Add(1)
	e := env{ns: fmt.Sprintf("t%d", n), endpoint: fmt.Sprintf("http://fga-%d.test:8080", n)}
	Expect(k8sClient.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: e.ns}})).To(Succeed())
	return e
}

func (e env) server(name string, mut ...func(*v1alpha1.FGAServer)) *v1alpha1.FGAServer {
	s := &v1alpha1.FGAServer{
		ObjectMeta: metav1.ObjectMeta{Namespace: e.ns, Name: name},
		Spec:       v1alpha1.FGAServerSpec{Endpoint: e.endpoint, Auth: v1alpha1.ServerAuth{None: &v1alpha1.NoAuth{}}},
	}
	for _, m := range mut {
		m(s)
	}
	Expect(k8sClient.Create(ctx, s)).To(Succeed())
	return s
}

// store creates an FGAStore for the OpenFGA store named "shop".
func (e env) store(name, server string, mut ...func(*v1alpha1.FGAStore)) *v1alpha1.FGAStore {
	s := &v1alpha1.FGAStore{
		ObjectMeta: metav1.ObjectMeta{Namespace: e.ns, Name: name},
		Spec: v1alpha1.FGAStoreSpec{
			ServerRef: v1alpha1.LocalObjectReference{Name: server}, Name: "shop",
			PublishConnection: v1alpha1.PublishConnection{ConfigMap: &v1alpha1.ConfigMapTarget{Name: name + "-fga"}},
		},
	}
	for _, m := range mut {
		m(s)
	}
	Expect(k8sClient.Create(ctx, s)).To(Succeed())
	return s
}

func (e env) model(name, store, dsl string) *v1alpha1.FGAModel {
	m := &v1alpha1.FGAModel{
		ObjectMeta: metav1.ObjectMeta{Namespace: e.ns, Name: name},
		Spec: v1alpha1.FGAModelSpec{
			StoreRef: v1alpha1.LocalObjectReference{Name: store}, DSL: new(dsl),
			PublishConnection: v1alpha1.PublishConnection{ConfigMap: &v1alpha1.ConfigMapTarget{Name: name + "-fga"}},
		},
	}
	Expect(k8sClient.Create(ctx, m)).To(Succeed())
	return m
}

func (e env) tupleSet(name, model string, tuples ...v1alpha1.TupleKey) *v1alpha1.FGATupleSet {
	ts := &v1alpha1.FGATupleSet{
		ObjectMeta: metav1.ObjectMeta{Namespace: e.ns, Name: name},
		Spec:       v1alpha1.FGATupleSetSpec{ModelRef: v1alpha1.LocalObjectReference{Name: model}, Tuples: tuples},
	}
	Expect(k8sClient.Create(ctx, ts)).To(Succeed())
	return ts
}

// stack creates a Ready server, store and model.
func (e env) stack() (*v1alpha1.FGAServer, *v1alpha1.FGAStore, *v1alpha1.FGAModel) {
	srv := e.server("openfga")
	st := e.store("shop", "openfga")
	m := e.model("shop-v1", "shop", shopDSL)
	expectReason(m, v1alpha1.ReasonSucceeded)
	return srv, get(st), get(m)
}

// tk and ck build a tuple on the object api:shop.
func tk(u, r string) v1alpha1.TupleKey {
	return v1alpha1.TupleKey{User: u, Relation: r, Object: "api:shop"}
}

func ck(u, r string) openfga.TupleKey {
	return openfga.TupleKey{User: u, Relation: r, Object: "api:shop"}
}

// get returns a fresh copy of obj.
func get[T client.Object](obj T) T {
	out := obj.DeepCopyObject().(T)
	ExpectWithOffset(1, k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), out)).To(Succeed())
	return out
}

func conditions(obj client.Object) []metav1.Condition {
	return *obj.(status.Object).StatusConditions()
}

func readyReason(obj client.Object) string {
	cur := obj.DeepCopyObject().(client.Object)
	if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), cur); err != nil {
		return "get: " + err.Error()
	}
	c := meta.FindStatusCondition(conditions(cur), v1alpha1.ConditionReady)
	if c == nil {
		return ""
	}
	if c.ObservedGeneration != cur.GetGeneration() {
		return "stale:" + c.Reason
	}
	return c.Reason
}

// expectReason waits until Ready carries reason for the current generation,
// then checks the four conditions against the row of the reason table and
// the Warning Event of the row.
func expectReason(obj client.Object, reason string) client.Object {
	GinkgoHelper()
	Eventually(func() string { return readyReason(obj) }, timeout, interval).Should(Equal(reason),
		"%T %s", obj, obj.GetName())
	cur := get(obj)
	row := status.Lookup(reason)
	conds := conditions(cur)
	want := map[status.Class][3]metav1.ConditionStatus{
		status.ClassReady:         {metav1.ConditionTrue, metav1.ConditionFalse, metav1.ConditionFalse},
		status.ClassWaiting:       {metav1.ConditionFalse, metav1.ConditionTrue, metav1.ConditionFalse},
		status.ClassServerFailure: {metav1.ConditionFalse, metav1.ConditionTrue, metav1.ConditionFalse},
		status.ClassStalled:       {metav1.ConditionFalse, metav1.ConditionFalse, metav1.ConditionTrue},
	}[row.Class]
	for i, t := range []string{v1alpha1.ConditionReady, v1alpha1.ConditionReconciling, v1alpha1.ConditionStalled} {
		c := meta.FindStatusCondition(conds, t)
		Expect(c).NotTo(BeNil(), t)
		Expect(c.Status).To(Equal(want[i]), t)
		Expect(c.Reason).To(Equal(reason), t)
	}
	sr := meta.FindStatusCondition(conds, v1alpha1.ConditionServerReachable)
	Expect(sr).NotTo(BeNil())
	switch row.Reachable {
	case status.ReachTrue:
		Expect(sr.Status).To(Equal(metav1.ConditionTrue))
	case status.ReachFalse:
		Expect(sr.Status).To(Equal(metav1.ConditionFalse))
		Expect(sr.Reason).To(Equal(reason))
	}
	if row.Warning {
		Expect(evlog.count(cur, corev1.EventTypeWarning, reason)).To(BeNumerically(">=", 1), "Warning event %s", reason)
	} else {
		Expect(evlog.count(cur, corev1.EventTypeWarning, reason)).To(BeZero(), "no Warning event for %s", reason)
	}
	return cur
}

func configMap(ns, name string) *corev1.ConfigMap {
	cm := &corev1.ConfigMap{}
	ExpectWithOffset(1, k8sClient.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, cm)).To(Succeed())
	return cm
}

func callsOf(endpoint, method string) []fake.Call {
	var out []fake.Call
	for _, c := range fga.Calls(endpoint) {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

var _ = Describe("Progressing", func() {
	It("marks a new generation as Progressing before the pass result", func() {
		e := newEnv()
		srv := &v1alpha1.FGAServer{
			ObjectMeta: metav1.ObjectMeta{Namespace: e.ns, Name: "p"},
			Spec:       v1alpha1.FGAServerSpec{Endpoint: e.endpoint, Auth: v1alpha1.ServerAuth{None: &v1alpha1.NoAuth{}}},
		}
		fga.SetDown(e.endpoint, true) // keep the reconciler from converging
		Expect(k8sClient.Create(ctx, srv)).To(Succeed())
		var cur *v1alpha1.FGAServer
		var converged bool
		// The reconciler writes the status concurrently: retry until our
		// write wins.
		Eventually(func() error {
			cur = get(srv)
			cur.Status = v1alpha1.FGAServerStatus{}
			var err error
			converged, err = deps.startPass(ctx, cur)
			return err
		}, timeout, interval).Should(Succeed())
		Expect(converged).To(BeFalse())
		c := meta.FindStatusCondition(cur.Status.Conditions, v1alpha1.ConditionReady)
		Expect(c.Reason).To(Equal(v1alpha1.ReasonProgressing))
		Expect(meta.IsStatusConditionTrue(cur.Status.Conditions, v1alpha1.ConditionReconciling)).To(BeTrue())
		Expect(evlog.count(cur, corev1.EventTypeWarning, v1alpha1.ReasonProgressing)).To(BeZero())
	})
})

func objKey(ns, name string) client.ObjectKey { return client.ObjectKey{Namespace: ns, Name: name} }
