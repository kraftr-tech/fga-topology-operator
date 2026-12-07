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

package openfga

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"k8s.io/apimachinery/pkg/types"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

type stubClient struct{ Client }

func TestFactoryCache(t *testing.T) {
	built := 0
	f := NewFactory(nil)
	f.newClient = func(v1alpha1.FGAServerSpec, Credentials) (Client, error) {
		built++
		return &stubClient{}, nil
	}
	nn := types.NamespacedName{Namespace: "ns", Name: "srv"}
	spec := v1alpha1.FGAServerSpec{Endpoint: "http://x"}

	a, _ := f.For(nn, "uid-1", 1, "h1", spec, Credentials{})
	b, _ := f.For(nn, "uid-1", 1, "h1", spec, Credentials{})
	if a != b || built != 1 {
		t.Fatalf("same key should return the cached client (built=%d)", built)
	}
	c, _ := f.For(nn, "uid-1", 1, "h2", spec, Credentials{})
	if c == a || built != 2 {
		t.Fatal("a new secretsHash must build a new client")
	}
	d, _ := f.For(nn, "uid-1", 2, "h2", spec, Credentials{})
	if d == c || built != 3 {
		t.Fatal("a new generation must build a new client")
	}
	if f.Len() != 1 {
		t.Fatalf("older entries must be evicted, have %d", f.Len())
	}
	_, _ = f.For(nn, "uid-2", 1, "h1", spec, Credentials{})
	if f.Len() != 2 {
		t.Fatal("another server has its own entry")
	}
	f.Forget("uid-2")
	if f.Len() != 1 {
		t.Fatal("Forget must drop the entry")
	}
}

func TestFactoryBuildsSDKClient(t *testing.T) {
	f := NewFactory(NewMetrics())
	nn := types.NamespacedName{Namespace: "ns", Name: "srv"}
	c, err := f.For(nn, "u", 1, "h", v1alpha1.FGAServerSpec{Endpoint: "http://localhost:1"}, Credentials{})
	if err != nil || c == nil {
		t.Fatal(err)
	}
	if _, ok := c.(*instrumented); !ok {
		t.Error("client is not instrumented")
	}
	_, err = f.For(nn, "u2", 1, "h", v1alpha1.FGAServerSpec{Endpoint: "http://localhost:1"}, Credentials{CAPEM: []byte("junk")})
	if err != ErrInvalidCA {
		t.Errorf("want ErrInvalidCA, got %v", err)
	}
}

func TestSecretsHash(t *testing.T) {
	if SecretsHash([]string{"a@1", "b@2"}) != SecretsHash([]string{"b@2", "a@1"}) {
		t.Error("hash depends on order")
	}
	if SecretsHash([]string{"a@1"}) == SecretsHash([]string{"a@2"}) {
		t.Error("hash ignores the resourceVersion")
	}
}

func TestMetrics(t *testing.T) {
	m := NewMetrics()
	reg := prometheus.NewRegistry()
	if err := m.Register(reg); err != nil {
		t.Fatal(err)
	}
	m.observe("ns/srv", "Write", nil)
	m.observe("ns/srv", "Write", &Error{Kind: KindValidation, HTTPStatus: 400})
	m.observe("ns/srv", "Write", &Error{Kind: KindTransport})
	for code, want := range map[string]float64{"200": 1, "400": 1, "transport": 1} {
		if got := testutil.ToFloat64(m.requests.WithLabelValues("ns/srv", "Write", code)); got != want {
			t.Errorf("code %s: %v", code, got)
		}
	}
	m.RecordSuccess("FGAStore", "ns", "s")
	if testutil.CollectAndCount(m.lastSuccess) != 1 {
		t.Error("last success not recorded")
	}
	m.Forget("FGAStore", "ns", "s")
	if testutil.CollectAndCount(m.lastSuccess) != 0 {
		t.Error("Forget did not remove the series")
	}
	if err := m.Register(reg); err == nil {
		t.Error("double registration should fail")
	}
}
