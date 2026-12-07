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
	"context"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

const (
	storeID = "01M996TES90B12V4PFD26PR0F1"
	modelID = "01M996TESXC1237X6QRF6GVHFF"
)

// recorder is a minimal OpenFGA HTTP API.
type recorder struct {
	mu       sync.Mutex
	requests []recorded
}

type recorded struct {
	method, path, query, auth string
	body                      map[string]any
}

func (r *recorder) last(path string) recorded {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, req := range slices.Backward(r.requests) {
		if req.path == path {
			return req
		}
	}
	return recorded{}
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	b, _ := io.ReadAll(req.Body)
	rec := recorded{method: req.Method, path: req.URL.Path, query: req.URL.RawQuery, auth: req.Header.Get("Authorization")}
	_ = json.Unmarshal(b, &rec.body)
	r.mu.Lock()
	r.requests = append(r.requests, rec)
	r.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	p := req.URL.Path
	switch {
	case p == "/stores" && req.Method == http.MethodGet:
		if req.URL.Query().Get("continuation_token") == "" && req.URL.Query().Get("name") != "" {
			_, _ = io.WriteString(w, `{"stores":[{"id":"`+storeID+`","name":"shop","created_at":"2026-12-07T21:33:40Z"},
				{"id":"01M996TES90B12V4PFD26PR0F2","name":"shop-other","created_at":"2026-12-07T21:33:40Z"}],"continuation_token":"next"}`)
			return
		}
		_, _ = io.WriteString(w, `{"stores":[{"id":"01M996TES90B12V4PFD26PR0F3","name":"shop","created_at":"2026-12-07T21:33:40Z"}],"continuation_token":""}`)
	case p == "/stores" && req.Method == http.MethodPost:
		_, _ = io.WriteString(w, `{"id":"`+storeID+`","name":"shop","created_at":"2026-12-07T21:33:40Z"}`)
	case p == "/stores/"+storeID && req.Method == http.MethodGet:
		_, _ = io.WriteString(w, `{"id":"`+storeID+`","name":"shop","created_at":"2026-12-07T21:33:40Z"}`)
	case p == "/stores/01M996TES90B12V4PFD26PR0ZZ":
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"code":"store_id_not_found","message":"Store ID not found"}`)
	case p == "/stores/"+storeID+"/write":
		_, _ = io.WriteString(w, `{}`)
	case p == "/stores/"+storeID+"/authorization-models" && req.Method == http.MethodPost:
		_, _ = io.WriteString(w, `{"authorization_model_id":"`+modelID+`"}`)
	case p == "/stores/"+storeID+"/authorization-models" && req.Method == http.MethodGet:
		if req.URL.Query().Get("continuation_token") == "" {
			_, _ = io.WriteString(w, `{"authorization_models":[{"id":"A","schema_version":"1.1","type_definitions":[{"type":"user"}]}],"continuation_token":"p2"}`)
			return
		}
		_, _ = io.WriteString(w, `{"authorization_models":[{"id":"B","schema_version":"1.1","type_definitions":[{"type":"user"}]}],"continuation_token":""}`)
	case p == "/stores/"+storeID+"/authorization-models/"+modelID:
		// An unknown field must not break the read.
		_, _ = io.WriteString(w, `{"authorization_model":{"id":"`+modelID+`","schema_version":"1.1",
			"type_definitions":[{"type":"user","a_future_field":true}],"another_future_field":1}}`)
	case strings.HasPrefix(p, "/stores/"+storeID+"/authorization-models/"):
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"code":"authorization_model_not_found","message":"not found"}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func caPEM(srv *httptest.Server) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
}

func newTLSClient(t *testing.T, auth v1alpha1.ServerAuth, creds Credentials) (Client, *recorder) {
	t.Helper()
	rec := &recorder{}
	srv := httptest.NewTLSServer(rec)
	t.Cleanup(srv.Close)
	creds.CAPEM = caPEM(srv)
	spec := v1alpha1.FGAServerSpec{Endpoint: srv.URL, Auth: auth}
	hc, err := NewHTTPClient(spec, creds)
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewSDKClient(srv.URL, hc)
	if err != nil {
		t.Fatal(err)
	}
	return c, rec
}

func presharedAuth() v1alpha1.ServerAuth {
	return v1alpha1.ServerAuth{PresharedKey: &v1alpha1.PresharedKeyAuth{SecretRef: v1alpha1.SecretKeySelector{Name: "s", Key: "k"}}}
}

func TestSDKPresharedKeyAndRequests(t *testing.T) {
	ctx := context.Background()
	c, rec := newTLSClient(t, presharedAuth(), Credentials{PresharedKey: "s3cret"})

	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if got := rec.last("/stores"); got.auth != "Bearer s3cret" || !strings.Contains(got.query, "page_size=1") {
		t.Errorf("ping request %+v", got)
	}

	stores, err := c.ListStoresByName(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if len(stores) != 2 || stores[0].ID != storeID || stores[0].CreatedAt.IsZero() {
		t.Errorf("stores %+v", stores)
	}
	if got := rec.last("/stores"); !strings.Contains(got.query, "name=shop") || !strings.Contains(got.query, "continuation_token=next") {
		t.Errorf("list query %q", got.query)
	}

	if s, err := c.GetStore(ctx, storeID); err != nil || s.Name != "shop" {
		t.Errorf("GetStore %+v %v", s, err)
	}
	if _, err := c.GetStore(ctx, "01M996TES90B12V4PFD26PR0ZZ"); !IsKind(err, KindNotFound) {
		t.Errorf("GetStore missing: %v", err)
	}
	if s, err := c.CreateStore(ctx, "shop"); err != nil || s.ID != storeID {
		t.Errorf("CreateStore %+v %v", s, err)
	}

	err = c.Write(ctx, storeID, modelID,
		[]TupleKey{{User: "user:anne", Relation: "admin", Object: "api:shop"}},
		[]TupleKey{{User: "user:bob", Relation: "admin", Object: "api:shop"}})
	if err != nil {
		t.Fatal(err)
	}
	w := rec.last("/stores/" + storeID + "/write")
	if w.body["authorization_model_id"] != modelID {
		t.Errorf("model ID not pinned: %v", w.body)
	}
	writes, _ := w.body["writes"].(map[string]any)
	deletes, _ := w.body["deletes"].(map[string]any)
	if writes["on_duplicate"] != "ignore" || deletes["on_missing"] != "ignore" {
		t.Errorf("conflict options missing: %v", w.body)
	}
	if len(writes["tuple_keys"].([]any)) != 1 || len(deletes["tuple_keys"].([]any)) != 1 {
		t.Errorf("tuple keys: %v", w.body)
	}
	if w.auth != "Bearer s3cret" {
		t.Error("Write without the preshared key")
	}
}

func TestSDKModels(t *testing.T) {
	ctx := context.Background()
	c, rec := newTLSClient(t, presharedAuth(), Credentials{PresharedKey: "k"})

	m, err := c.ReadAuthorizationModel(ctx, storeID, modelID)
	if err != nil {
		t.Fatalf("unknown fields must be ignored: %v", err)
	}
	if m.GetId() != modelID || len(m.GetTypeDefinitions()) != 1 {
		t.Errorf("model %v", m)
	}
	if _, err := c.ReadAuthorizationModel(ctx, storeID, "01M996TESXC1237X6QRF6GVHZZ"); !IsKind(err, KindNotFound) {
		t.Errorf("missing model: %v", err)
	}

	var ids []string
	err = c.ReadAuthorizationModels(ctx, storeID, func(m *openfgav1.AuthorizationModel) bool {
		ids = append(ids, m.GetId())
		return true
	})
	if err != nil || strings.Join(ids, ",") != "A,B" {
		t.Errorf("paging: %v %v", ids, err)
	}
	ids = nil
	_ = c.ReadAuthorizationModels(ctx, storeID, func(m *openfgav1.AuthorizationModel) bool {
		ids = append(ids, m.GetId())
		return false
	})
	if len(ids) != 1 {
		t.Errorf("fn returning false must stop: %v", ids)
	}

	id, err := c.WriteAuthorizationModel(ctx, storeID, &openfgav1.AuthorizationModel{
		SchemaVersion: "1.1", TypeDefinitions: []*openfgav1.TypeDefinition{{Type: "user"}},
	})
	if err != nil || id != modelID {
		t.Fatalf("write model %s %v", id, err)
	}
	body := rec.last("/stores/" + storeID + "/authorization-models").body
	if body["schema_version"] != "1.1" || body["type_definitions"] == nil {
		t.Errorf("model body %v", body)
	}
	if got := rec.last("/stores/" + storeID + "/authorization-models").auth; got != "Bearer k" {
		t.Errorf("raw calls must use the shared auth, got %q", got)
	}
}

func TestSDKUntrustedCAFails(t *testing.T) {
	srv := httptest.NewTLSServer(&recorder{})
	defer srv.Close()
	hc, _ := NewHTTPClient(v1alpha1.FGAServerSpec{Endpoint: srv.URL}, Credentials{})
	c, _ := NewSDKClient(srv.URL, hc)
	if err := c.Ping(context.Background()); !IsKind(err, KindTransport) {
		t.Errorf("want a transport error without the CA, got %v", err)
	}
}

// tokenServer serves the token endpoint on TLS with the same test CA.
func tokenServer(t *testing.T, calls *atomic.Int32, form *sync.Map) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.URL.Path != "/oauth/token" || r.Form.Get("grant_type") != "client_credentials" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		user, pass, _ := r.BasicAuth()
		if user == "" {
			user, pass = r.Form.Get("client_id"), r.Form.Get("client_secret")
		}
		if user != "operator" || pass != "oidc-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"invalid_client"}`)
			return
		}
		calls.Add(1)
		form.Store("audience", r.Form.Get("audience"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"tok-123","token_type":"Bearer","expires_in":3600}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func ccAuth(issuer string) v1alpha1.ServerAuth {
	return v1alpha1.ServerAuth{ClientCredentials: &v1alpha1.ClientCredentialsAuth{
		TokenIssuer: issuer, Audience: "openfga", ClientID: "operator",
		ClientSecretRef: v1alpha1.SecretKeySelector{Name: "s", Key: "k"},
	}}
}

func TestSDKClientCredentialsUsesCustomCA(t *testing.T) {
	var calls atomic.Int32
	var form sync.Map
	issuer := tokenServer(t, &calls, &form)
	c, rec := newTLSClient(t, ccAuth(issuer.URL), Credentials{ClientSecret: "oidc-secret"})
	// The token endpoint is trusted only through the custom CA: this fails
	// if the token request does not go through the CA-trusting client.
	if err := c.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := rec.last("/stores").auth; got != "Bearer tok-123" {
		t.Errorf("Authorization %q", got)
	}
}

func TestSDKClientCredentialsTokenReused(t *testing.T) {
	var calls atomic.Int32
	var form sync.Map
	issuer := tokenServer(t, &calls, &form)
	c, rec := newTLSClient(t, ccAuth(issuer.URL), Credentials{ClientSecret: "oidc-secret"})
	ctx := context.Background()
	if err := c.Write(ctx, storeID, modelID, []TupleKey{{User: "user:a", Relation: "r", Object: "o:1"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReadAuthorizationModel(ctx, storeID, modelID); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Errorf("token endpoint called %d times, want 1", calls.Load())
	}
	if aud, _ := form.Load("audience"); aud != "openfga" {
		t.Errorf("audience %v", aud)
	}
	if rec.last("/stores/"+storeID+"/authorization-models/"+modelID).auth != "Bearer tok-123" {
		t.Error("model read without the token")
	}
}

func TestSDKClientCredentialsRefused(t *testing.T) {
	var calls atomic.Int32
	var form sync.Map
	issuer := tokenServer(t, &calls, &form)
	c, _ := newTLSClient(t, ccAuth(issuer.URL), Credentials{ClientSecret: "wrong"})
	if err := c.Ping(context.Background()); !IsKind(err, KindUnauthenticated) {
		t.Errorf("want Unauthenticated, got %v", err)
	}
}

func TestTokenURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://issuer.example.com":             "https://issuer.example.com/oauth/token",
		"https://issuer.example.com/":            "https://issuer.example.com/oauth/token",
		"issuer.example.com":                     "https://issuer.example.com/oauth/token",
		"https://issuer.example.com/realms/x/tk": "https://issuer.example.com/realms/x/tk",
	} {
		if got, err := TokenURL(in); err != nil || got != want {
			t.Errorf("%s: %s %v", in, got, err)
		}
	}
	if _, err := TokenURL("https://"); err == nil {
		t.Error("empty host accepted")
	}
	if _, err := NewHTTPClient(v1alpha1.FGAServerSpec{Auth: ccAuth("https://")}, Credentials{}); err == nil {
		t.Error("invalid issuer accepted")
	}
}
