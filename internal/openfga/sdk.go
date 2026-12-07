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
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	fgasdk "github.com/openfga/go-sdk"
	fgaclient "github.com/openfga/go-sdk/client"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

const (
	// requestTimeout bounds every HTTP call, token requests included.
	requestTimeout = 30 * time.Second
	// listPageSize is the page size of ListStores and ReadAuthorizationModels.
	listPageSize = 50
)

// ErrInvalidCA is returned when the CA bundle of tls.caSecretRef holds no
// usable PEM certificate.
var ErrInvalidCA = errors.New("the CA bundle contains no PEM certificate")

// Credentials holds the Secret values read for one server.
type Credentials struct {
	CAPEM        []byte // nil: system roots
	PresharedKey string // auth.presharedKey
	ClientSecret string // auth.clientCredentials
}

// TokenURL returns the token URL derived from a token issuer: the issuer
// itself when it has a path, otherwise the issuer + /oauth/token. An issuer
// without a scheme is treated as https.
func TokenURL(issuer string) (string, error) {
	if !strings.Contains(issuer, "://") {
		issuer = "https://" + issuer
	}
	u, err := url.Parse(issuer)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid tokenIssuer %q", issuer)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/oauth/token"
	}
	return u.String(), nil
}

// NewHTTPClient builds the http.Client shared by go-sdk and the raw model
// calls: it trusts the CA of the server spec (system roots otherwise) and
// adds authentication itself, so that both paths authenticate the same way.
func NewHTTPClient(spec v1alpha1.FGAServerSpec, creds Credentials) (*http.Client, error) {
	base := http.DefaultTransport.(*http.Transport).Clone()
	if len(creds.CAPEM) > 0 {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(creds.CAPEM) {
			return nil, ErrInvalidCA
		}
		base.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	plain := &http.Client{Transport: base, Timeout: requestTimeout}

	auth := spec.Auth
	switch {
	case auth.PresharedKey != nil:
		return &http.Client{Transport: &bearerTransport{key: creds.PresharedKey, next: base}, Timeout: requestTimeout}, nil
	case auth.ClientCredentials != nil:
		cc := auth.ClientCredentials
		tokenURL, err := TokenURL(cc.TokenIssuer)
		if err != nil {
			return nil, err
		}
		cfg := clientcredentials.Config{
			ClientID:     cc.ClientID,
			ClientSecret: creds.ClientSecret,
			TokenURL:     tokenURL,
			Scopes:       cc.Scopes,
		}
		if cc.Audience != "" {
			cfg.EndpointParams = url.Values{"audience": {cc.Audience}}
		}
		// The token request goes through the CA-trusting client.
		ctx := context.WithValue(context.Background(), oauth2.HTTPClient, plain)
		src := oauth2.ReuseTokenSource(nil, cfg.TokenSource(ctx))
		return &http.Client{Transport: &oauth2.Transport{Source: src, Base: base}, Timeout: requestTimeout}, nil
	default:
		return plain, nil
	}
}

type bearerTransport struct {
	key  string
	next http.RoundTripper
}

func (t *bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.Header.Set("Authorization", "Bearer "+t.key)
	return t.next.RoundTrip(r2)
}

// sdkClient implements Client with go-sdk for stores and tuples, and with
// openfgav1 messages over protojson for models, so that no model field is
// lost by go-sdk's generated structs.
type sdkClient struct {
	sdk      *fgaclient.OpenFgaClient
	http     *http.Client
	endpoint string
}

// NewSDKClient returns a Client for endpoint that sends every request
// through hc.
func NewSDKClient(endpoint string, hc *http.Client) (Client, error) {
	sdk, err := fgaclient.NewSdkClient(&fgaclient.ClientConfiguration{
		ApiUrl:     endpoint,
		HTTPClient: hc,
		// controller-runtime retries with exponential backoff.
		RetryParams: &fgasdk.RetryParams{MaxRetry: 1, MinWaitInMs: 100},
	})
	if err != nil {
		return nil, fmt.Errorf("configure the OpenFGA client: %w", err)
	}
	return &sdkClient{sdk: sdk, http: hc, endpoint: strings.TrimRight(endpoint, "/")}, nil
}

func (c *sdkClient) Ping(ctx context.Context) error {
	size := int32(1)
	_, err := c.sdk.ListStores(ctx).Options(fgaclient.ClientListStoresOptions{PageSize: &size}).Execute()
	return asError(err)
}

func (c *sdkClient) ListStoresByName(ctx context.Context, name string) ([]Store, error) {
	var out []Store
	size := int32(listPageSize)
	token := ""
	for {
		opts := fgaclient.ClientListStoresOptions{PageSize: &size, Name: &name}
		if token != "" {
			opts.ContinuationToken = &token
		}
		resp, err := c.sdk.ListStores(ctx).Options(opts).Execute()
		if err != nil {
			return nil, asError(err)
		}
		for _, s := range resp.GetStores() {
			if s.GetName() == name {
				out = append(out, Store{ID: s.GetId(), Name: s.GetName(), CreatedAt: s.GetCreatedAt()})
			}
		}
		token = resp.GetContinuationToken()
		if token == "" {
			return out, nil
		}
	}
}

func (c *sdkClient) GetStore(ctx context.Context, id string) (Store, error) {
	resp, err := c.sdk.GetStore(ctx).Options(fgaclient.ClientGetStoreOptions{StoreId: &id}).Execute()
	if err != nil {
		return Store{}, asError(err)
	}
	return Store{ID: resp.GetId(), Name: resp.GetName(), CreatedAt: resp.GetCreatedAt()}, nil
}

func (c *sdkClient) CreateStore(ctx context.Context, name string) (Store, error) {
	resp, err := c.sdk.CreateStore(ctx).Body(fgaclient.ClientCreateStoreRequest{Name: name}).Execute()
	if err != nil {
		return Store{}, asError(err)
	}
	return Store{ID: resp.GetId(), Name: resp.GetName(), CreatedAt: resp.GetCreatedAt()}, nil
}

func (c *sdkClient) Write(ctx context.Context, storeID, modelID string, writes, deletes []TupleKey) error {
	body := fgaclient.ClientWriteRequest{}
	for _, t := range writes {
		body.Writes = append(body.Writes, fgaclient.ClientTupleKey{User: t.User, Relation: t.Relation, Object: t.Object})
	}
	for _, t := range deletes {
		body.Deletes = append(body.Deletes, fgaclient.ClientTupleKeyWithoutCondition{User: t.User, Relation: t.Relation, Object: t.Object})
	}
	opts := fgaclient.ClientWriteOptions{
		StoreId:              &storeID,
		AuthorizationModelId: &modelID,
		Conflict: fgaclient.ClientWriteConflictOptions{
			OnDuplicateWrites: fgaclient.CLIENT_WRITE_REQUEST_ON_DUPLICATE_WRITES_IGNORE,
			OnMissingDeletes:  fgaclient.CLIENT_WRITE_REQUEST_ON_MISSING_DELETES_IGNORE,
		},
		// Transaction left unset: one request holding every write and
		// delete, applied atomically by the server.
	}
	_, err := c.sdk.Write(ctx).Options(opts).Body(body).Execute()
	return asError(err)
}

func (c *sdkClient) ReadAuthorizationModel(ctx context.Context, storeID, modelID string) (*openfgav1.AuthorizationModel, error) {
	resp := &openfgav1.ReadAuthorizationModelResponse{}
	path := "/stores/" + url.PathEscape(storeID) + "/authorization-models/" + url.PathEscape(modelID)
	if err := c.do(ctx, http.MethodGet, path, nil, resp); err != nil {
		return nil, err
	}
	if resp.GetAuthorizationModel() == nil {
		return nil, &Error{Kind: KindNotFound, HTTPStatus: http.StatusOK, Message: "the response holds no model"}
	}
	return resp.GetAuthorizationModel(), nil
}

func (c *sdkClient) ReadAuthorizationModels(ctx context.Context, storeID string, fn func(*openfgav1.AuthorizationModel) bool) error {
	token := ""
	for {
		q := url.Values{"page_size": {fmt.Sprint(listPageSize)}}
		if token != "" {
			q.Set("continuation_token", token)
		}
		resp := &openfgav1.ReadAuthorizationModelsResponse{}
		path := "/stores/" + url.PathEscape(storeID) + "/authorization-models?" + q.Encode()
		if err := c.do(ctx, http.MethodGet, path, nil, resp); err != nil {
			return err
		}
		for _, m := range resp.GetAuthorizationModels() {
			if !fn(m) {
				return nil
			}
		}
		token = resp.GetContinuationToken()
		if token == "" {
			return nil
		}
	}
}

func (c *sdkClient) WriteAuthorizationModel(ctx context.Context, storeID string, m *openfgav1.AuthorizationModel) (string, error) {
	req := &openfgav1.WriteAuthorizationModelRequest{
		TypeDefinitions: m.GetTypeDefinitions(),
		SchemaVersion:   m.GetSchemaVersion(),
		Conditions:      m.GetConditions(),
	}
	resp := &openfgav1.WriteAuthorizationModelResponse{}
	if err := c.do(ctx, http.MethodPost, "/stores/"+url.PathEscape(storeID)+"/authorization-models", req, resp); err != nil {
		return "", err
	}
	return resp.GetAuthorizationModelId(), nil
}

var unmarshalOpts = protojson.UnmarshalOptions{DiscardUnknown: true}

// do sends one raw request with protojson bodies.
func (c *sdkClient) do(ctx context.Context, method, path string, in, out proto.Message) error {
	var body io.Reader
	if in != nil {
		b, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(in)
		if err != nil {
			return &Error{Kind: KindUnknown, Message: err.Error(), Err: err}
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, body)
	if err != nil {
		return &Error{Kind: KindUnknown, Message: err.Error(), Err: err}
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return Classify(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return Classify(err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return FromHTTP(resp.StatusCode, b)
	}
	if err := unmarshalOpts.Unmarshal(b, out); err != nil {
		return &Error{Kind: KindUnknown, HTTPStatus: resp.StatusCode, Message: "cannot decode the response: " + err.Error(), Err: err}
	}
	return nil
}

// asError classifies a go-sdk error; nil stays nil.
func asError(err error) error {
	if err == nil {
		return nil
	}
	return Classify(err)
}
