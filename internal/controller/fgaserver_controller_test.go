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

var _ = Describe("FGAServer", func() {
	It("is Ready when the server answers (Succeeded)", func() {
		e := newEnv()
		srv := e.server("openfga")
		expectReason(srv, v1alpha1.ReasonSucceeded)
		Expect(callsOf(e.endpoint, "Ping")).NotTo(BeEmpty())
	})

	It("reports ServerUnreachable", func() {
		e := newEnv()
		fga.SetDown(e.endpoint, true)
		expectReason(e.server("openfga"), v1alpha1.ReasonServerUnreachable)
	})

	It("reports Unauthenticated", func() {
		e := newEnv()
		fga.SetUnauthenticated(e.endpoint, true)
		expectReason(e.server("openfga"), v1alpha1.ReasonUnauthenticated)
	})

	It("reports UnexpectedResponse", func() {
		e := newEnv()
		fga.SetUnexpected(e.endpoint, true)
		expectReason(e.server("openfga"), v1alpha1.ReasonUnexpectedResponse)
	})

	It("reports SecretUnavailable for a missing Secret, then recovers", func() {
		e := newEnv()
		srv := e.server("openfga", func(s *v1alpha1.FGAServer) {
			s.Spec.Auth = v1alpha1.ServerAuth{PresharedKey: &v1alpha1.PresharedKeyAuth{
				SecretRef: v1alpha1.SecretKeySelector{Name: "fga", Key: "token"}}}
		})
		expectReason(srv, v1alpha1.ReasonSecretUnavailable)
		Expect(k8sClient.Create(ctx, &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Namespace: e.ns, Name: "fga"},
			Data:       map[string][]byte{"token": []byte("k")},
		})).To(Succeed())
		expectReason(srv, v1alpha1.ReasonSucceeded)
	})

	It("reports SecretUnavailable for a missing key and a CA that does not parse", func() {
		e := newEnv()
		Expect(k8sClient.Create(ctx, &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Namespace: e.ns, Name: "ca"},
			Data:       map[string][]byte{"ca.crt": []byte("not a PEM")},
		})).To(Succeed())
		srv := e.server("missing-key", func(s *v1alpha1.FGAServer) {
			s.Spec.Auth = v1alpha1.ServerAuth{ClientCredentials: &v1alpha1.ClientCredentialsAuth{
				TokenIssuer: "https://issuer", ClientID: "op",
				ClientSecretRef: v1alpha1.SecretKeySelector{Name: "ca", Key: "secret"}}}
		})
		expectReason(srv, v1alpha1.ReasonSecretUnavailable)
		Expect(meta.FindStatusCondition(get(srv).Status.Conditions, v1alpha1.ConditionServerReachable).Message).
			To(ContainSubstring(`no key "secret"`))
	})

	It("keeps Ready=True when the server goes down after convergence", func() {
		e := newEnv()
		srv := e.server("openfga")
		expectReason(srv, v1alpha1.ReasonSucceeded)
		fga.SetDown(e.endpoint, true)
		Eventually(func() metav1.ConditionStatus {
			c := meta.FindStatusCondition(get(srv).Status.Conditions, v1alpha1.ConditionServerReachable)
			return c.Status
		}, timeout, interval).Should(Equal(metav1.ConditionFalse))
		cur := get(srv)
		Expect(meta.IsStatusConditionTrue(cur.Status.Conditions, v1alpha1.ConditionReady)).To(BeTrue())
		Expect(meta.IsStatusConditionFalse(cur.Status.Conditions, v1alpha1.ConditionReconciling)).To(BeTrue())
		Expect(evlog.count(cur, corev1.EventTypeWarning, v1alpha1.ReasonServerUnreachable)).To(BeNumerically(">=", 1))
		fga.SetDown(e.endpoint, false)
		Eventually(func() bool {
			return meta.IsStatusConditionTrue(get(srv).Status.Conditions, v1alpha1.ConditionServerReachable)
		}, timeout, interval).Should(BeTrue())
	})
})
