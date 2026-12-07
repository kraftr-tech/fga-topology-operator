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

package v1alpha1_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1 "github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

const ns = "default"

var seq int

func name(prefix string) string {
	seq++
	return fmt.Sprintf("%s-%d", prefix, seq)
}

func server(mut func(*v1.FGAServer)) *v1.FGAServer {
	s := &v1.FGAServer{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name("srv")},
		Spec: v1.FGAServerSpec{
			Endpoint: "http://openfga.openfga:8080",
			Auth:     v1.ServerAuth{None: &v1.NoAuth{}},
		},
	}
	if mut != nil {
		mut(s)
	}
	return s
}

func store(mut func(*v1.FGAStore)) *v1.FGAStore {
	s := &v1.FGAStore{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name("store")},
		Spec:       v1.FGAStoreSpec{ServerRef: v1.LocalObjectReference{Name: "srv"}, Name: "shop"},
	}
	if mut != nil {
		mut(s)
	}
	return s
}

func model(mut func(*v1.FGAModel)) *v1.FGAModel {
	m := &v1.FGAModel{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name("model")},
		Spec:       v1.FGAModelSpec{StoreRef: v1.LocalObjectReference{Name: "shop"}, DSL: new("model\n  schema 1.1\ntype user\n")},
	}
	if mut != nil {
		mut(m)
	}
	return m
}

func tupleSet(tuples ...v1.TupleKey) *v1.FGATupleSet {
	return &v1.FGATupleSet{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name("tuples")},
		Spec:       v1.FGATupleSetSpec{ModelRef: v1.LocalObjectReference{Name: "shop-v1"}, Tuples: tuples},
	}
}

func tk(u, r, o string) v1.TupleKey { return v1.TupleKey{User: u, Relation: r, Object: o} }

func TestCreateValidation(t *testing.T) {
	const ulid = "01HV000000000000000000000A"
	many := make([]v1.TupleKey, 51)
	for i := range many {
		many[i] = tk(fmt.Sprintf("user:u%d", i), "admin", "api:shop")
	}
	cases := []struct {
		name   string
		obj    client.Object
		accept bool
	}{
		{"server none", server(nil), true},
		{"server preshared", server(func(s *v1.FGAServer) {
			s.Spec.Auth = v1.ServerAuth{PresharedKey: &v1.PresharedKeyAuth{SecretRef: v1.SecretKeySelector{Name: "s", Key: "k"}}}
		}), true},
		{"server client credentials", server(func(s *v1.FGAServer) {
			s.Spec.Auth = v1.ServerAuth{ClientCredentials: &v1.ClientCredentialsAuth{
				TokenIssuer: "https://issuer", ClientID: "op", ClientSecretRef: v1.SecretKeySelector{Name: "s", Key: "k"}}}
		}), true},
		{"server no auth method", server(func(s *v1.FGAServer) { s.Spec.Auth = v1.ServerAuth{} }), false},
		{"server two auth methods", server(func(s *v1.FGAServer) {
			s.Spec.Auth.PresharedKey = &v1.PresharedKeyAuth{SecretRef: v1.SecretKeySelector{Name: "s", Key: "k"}}
		}), false},
		{"server bad endpoint scheme", server(func(s *v1.FGAServer) { s.Spec.Endpoint = "grpc://x:8081" }), false},
		{"server bad clientEndpoint", server(func(s *v1.FGAServer) { s.Spec.ClientEndpoint = "openfga.example.com" }), false},
		{"server https clientEndpoint", server(func(s *v1.FGAServer) { s.Spec.ClientEndpoint = "https://openfga.example.com" }), true},

		{"store without id", store(nil), true},
		{"store with ULID", store(func(s *v1.FGAStore) { s.Spec.StoreID = new(ulid) }), true},
		{"store bad ULID", store(func(s *v1.FGAStore) { s.Spec.StoreID = new("01hv000000000000000000000a") }), false},
		{"store ULID with I", store(func(s *v1.FGAStore) { s.Spec.StoreID = new("01HV00000000000000000000I0") }), false},
		{"store name too short", store(func(s *v1.FGAStore) { s.Spec.Name = "ab" }), false},
		{"store name with colon", store(func(s *v1.FGAStore) { s.Spec.Name = "shop:prod" }), false},

		{"model dsl", model(nil), true},
		{"model json", model(func(m *v1.FGAModel) { m.Spec.DSL = nil; m.Spec.JSON = new(`{"type_definitions":[]}`) }), true},
		{"model dsl and json", model(func(m *v1.FGAModel) { m.Spec.JSON = new("{}") }), false},
		{"model neither", model(func(m *v1.FGAModel) { m.Spec.DSL = nil }), false},
		{"model dsl too long", model(func(m *v1.FGAModel) { m.Spec.DSL = new(strings.Repeat("a", 262145)) }), false},
		{"model json too long", model(func(m *v1.FGAModel) { m.Spec.DSL = nil; m.Spec.JSON = new(strings.Repeat("a", 262145)) }), false},
		{"model dsl at the limit", model(func(m *v1.FGAModel) { m.Spec.DSL = new(strings.Repeat("a", 262144)) }), true},

		{"tuples valid", tupleSet(tk("user:alice@example.com", "admin", "api:shop"), tk("group:ops#member", "validator", "api:shop"),
			tk("user:*", "viewer", "api:shop")), true},
		{"tuples empty", tupleSet(), true},
		{"tuple user without type", tupleSet(tk("alice", "admin", "api:shop")), false},
		{"tuple user with space", tupleSet(tk("user:al ice", "admin", "api:shop")), false},
		{"tuple user two hashes", tupleSet(tk("group:a#b#c", "admin", "api:shop")), false},
		{"tuple relation with colon", tupleSet(tk("user:a", "ad:min", "api:shop")), false},
		{"tuple object without id", tupleSet(tk("user:a", "admin", "api")), false},
		{"tuple object with hash", tupleSet(tk("user:a", "admin", "api:shop#x")), false},
		{"tuple too long", tupleSet(tk("user:"+strings.Repeat("a", 510), "admin", "api:shop")), false},
		{"duplicate tuple", tupleSet(tk("user:a", "admin", "api:shop"), tk("user:a", "admin", "api:shop")), false},
		{"51 tuples", tupleSet(many...), false},
		{"50 tuples", tupleSet(many[:50]...), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := k8sClient.Create(context.Background(), c.obj)
			if c.accept && err != nil {
				t.Errorf("rejected: %v", err)
			}
			if !c.accept && err == nil {
				t.Error("accepted")
			}
		})
	}
}

func TestStoreImmutability(t *testing.T) {
	ctx := context.Background()
	const id1, id2 = "01HV000000000000000000000A", "01HV000000000000000000000B"

	s := store(nil)
	if err := k8sClient.Create(ctx, s); err != nil {
		t.Fatal(err)
	}
	upd := func(mut func(*v1.FGAStore)) error {
		cur := &v1.FGAStore{}
		if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(s), cur); err != nil {
			t.Fatal(err)
		}
		mut(cur)
		return k8sClient.Update(ctx, cur)
	}
	if upd(func(x *v1.FGAStore) { x.Spec.ServerRef.Name = "other" }) == nil {
		t.Error("serverRef changed")
	}
	if upd(func(x *v1.FGAStore) { x.Spec.Name = "other-shop" }) == nil {
		t.Error("name changed")
	}
	if err := upd(func(x *v1.FGAStore) { x.Spec.StoreID = new(id1) }); err != nil {
		t.Errorf("first pin refused: %v", err)
	}
	if upd(func(x *v1.FGAStore) { x.Spec.StoreID = new(id2) }) == nil {
		t.Error("storeId changed after pinning")
	}
	if upd(func(x *v1.FGAStore) { x.Spec.StoreID = nil }) == nil {
		t.Error("storeId removed after pinning")
	}
	if err := upd(func(x *v1.FGAStore) { x.Spec.PublishConnection.ConfigMap = &v1.ConfigMapTarget{Name: "shop-fga"} }); err != nil {
		t.Errorf("publishConnection is mutable: %v", err)
	}
}

func TestModelImmutability(t *testing.T) {
	ctx := context.Background()
	m := model(func(m *v1.FGAModel) { m.Spec.DSL = new(strings.Repeat("a", 262144)) })
	if err := k8sClient.Create(ctx, m); err != nil {
		t.Fatal(err)
	}
	cur := &v1.FGAModel{}
	_ = k8sClient.Get(ctx, client.ObjectKeyFromObject(m), cur)
	cur.Spec.DSL = new(strings.Repeat("b", 262144))
	if k8sClient.Update(ctx, cur) == nil {
		t.Error("model spec changed")
	}
	_ = k8sClient.Get(ctx, client.ObjectKeyFromObject(m), cur)
	cur.Labels = map[string]string{"a": "b"}
	if err := k8sClient.Update(ctx, cur); err != nil {
		t.Errorf("metadata change refused: %v", err)
	}
}

func TestTupleSetIsMutable(t *testing.T) {
	ctx := context.Background()
	ts := tupleSet(tk("user:a", "admin", "api:shop"))
	if err := k8sClient.Create(ctx, ts); err != nil {
		t.Fatal(err)
	}
	ts.Spec.ModelRef.Name = "shop-v2"
	ts.Spec.Tuples = append(ts.Spec.Tuples, tk("user:b", "admin", "api:shop"))
	if err := k8sClient.Update(ctx, ts); err != nil {
		t.Errorf("modelRef and tuples are mutable: %v", err)
	}
}
