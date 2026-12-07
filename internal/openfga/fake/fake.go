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

// Package fake is an in-memory OpenFGA server for tests. Its state is kept
// per endpoint, so that tests that use different FGAServer endpoints do not
// share stores.
package fake

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"google.golang.org/protobuf/proto"
	"k8s.io/apimachinery/pkg/types"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
	"github.com/kraftr-tech/fga-topology-operator/internal/openfga"
)

// DefaultWriteLimit is OpenFGA's default max-tuples-per-write.
const DefaultWriteLimit = 100

// Call is one recorded client call.
type Call struct {
	Method  string
	StoreID string
	ModelID string
	Writes  []openfga.TupleKey
	Deletes []openfga.TupleKey
}

type store struct {
	openfga.Store
	models []*openfgav1.AuthorizationModel // oldest first
	tuples map[openfga.TupleKey]struct{}
}

type server struct {
	stores          map[string]*store
	order           []string // store IDs in creation order
	down            bool
	unexpected      bool
	unauthenticated bool
	oldServer       bool
	rejectModels    bool
	writeLimit      int
	failAfter       map[string]int // method -> remaining calls before failing
	counts          map[string]int
	calls           []Call
}

// Factory implements openfga.ClientFactory over in-memory servers.
type Factory struct {
	mu      sync.Mutex
	servers map[string]*server
}

// NewFactory returns an empty fake.
func NewFactory() *Factory {
	return &Factory{servers: map[string]*server{}}
}

func (f *Factory) server(endpoint string) *server {
	s, ok := f.servers[endpoint]
	if !ok {
		s = &server{stores: map[string]*store{}, writeLimit: DefaultWriteLimit,
			failAfter: map[string]int{}, counts: map[string]int{}}
		f.servers[endpoint] = s
	}
	return s
}

// For implements openfga.ClientFactory.
func (f *Factory) For(_ types.NamespacedName, _ types.UID, _ int64, _ string,
	conn v1alpha1.FGAServerSpec, _ openfga.Credentials) (openfga.Client, error) {
	return &client{f: f, endpoint: conn.Endpoint}, nil
}

// SetDown makes every call fail with a transport error.
func (f *Factory) SetDown(endpoint string, down bool) {
	f.set(endpoint, func(s *server) { s.down = down })
}

// SetUnexpected makes every call fail with a response outside the
// classification rules (UnexpectedResponse).
func (f *Factory) SetUnexpected(endpoint string, v bool) {
	f.set(endpoint, func(s *server) { s.unexpected = v })
}

// SetUnauthenticated makes every call fail with a 401.
func (f *Factory) SetUnauthenticated(endpoint string, v bool) {
	f.set(endpoint, func(s *server) { s.unauthenticated = v })
}

// SetOldServer drops the conflict options, as servers before v1.10.0 do.
func (f *Factory) SetOldServer(endpoint string, v bool) {
	f.set(endpoint, func(s *server) { s.oldServer = v })
}

// SetWriteLimit sets the server's max-tuples-per-write.
func (f *Factory) SetWriteLimit(endpoint string, n int) {
	f.set(endpoint, func(s *server) { s.writeLimit = n })
}

// RejectModels makes WriteAuthorizationModel fail with a validation error.
func (f *Factory) RejectModels(endpoint string, v bool) {
	f.set(endpoint, func(s *server) { s.rejectModels = v })
}

// FailAfter makes the nth next call of method apply its effect, then fail
// with a transport error.
func (f *Factory) FailAfter(endpoint, method string, n int) {
	f.set(endpoint, func(s *server) { s.failAfter[method] = n })
}

// DeleteModel removes a model, so that the next read gives NotFound.
func (f *Factory) DeleteModel(endpoint, storeID, modelID string) {
	f.set(endpoint, func(s *server) {
		if st, ok := s.stores[storeID]; ok {
			st.models = slices.DeleteFunc(st.models, func(m *openfgav1.AuthorizationModel) bool { return m.GetId() == modelID })
		}
	})
}

// DeleteTuple removes a tuple, as an operator would by hand.
func (f *Factory) DeleteTuple(endpoint, storeID string, t openfga.TupleKey) {
	f.set(endpoint, func(s *server) {
		if st, ok := s.stores[storeID]; ok {
			delete(st.tuples, t)
		}
	})
}

// AddTuple writes a tuple directly, as an application would.
func (f *Factory) AddTuple(endpoint, storeID string, t openfga.TupleKey) {
	f.set(endpoint, func(s *server) {
		if st, ok := s.stores[storeID]; ok {
			st.tuples[t] = struct{}{}
		}
	})
}

// CreateStore creates a store directly on the fake server and returns its ID.
func (f *Factory) CreateStore(endpoint, name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.server(endpoint).createStore(name).ID
}

// Calls returns the recorded calls.
func (f *Factory) Calls(endpoint string) []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.server(endpoint).calls)
}

// ResetCalls clears the recorded calls.
func (f *Factory) ResetCalls(endpoint string) { f.set(endpoint, func(s *server) { s.calls = nil }) }

// Stores returns the stores, in creation order.
func (f *Factory) Stores(endpoint string) []openfga.Store {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.server(endpoint)
	out := make([]openfga.Store, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, s.stores[id].Store)
	}
	return out
}

// Models returns the model IDs of a store, oldest first.
func (f *Factory) Models(endpoint, storeID string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, ok := f.server(endpoint).stores[storeID]
	if !ok {
		return nil
	}
	out := make([]string, 0, len(st.models))
	for _, m := range st.models {
		out = append(out, m.GetId())
	}
	return out
}

// Tuples returns the tuples of a store, sorted.
func (f *Factory) Tuples(endpoint, storeID string) []openfga.TupleKey {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, ok := f.server(endpoint).stores[storeID]
	if !ok {
		return nil
	}
	out := make([]openfga.TupleKey, 0, len(st.tuples))
	for t := range st.tuples {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b openfga.TupleKey) int {
		return strings.Compare(a.User+a.Relation+a.Object, b.User+b.Relation+b.Object)
	})
	return out
}

func (f *Factory) set(endpoint string, fn func(*server)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f.server(endpoint))
}

func newID() string {
	return ulid.MustNew(ulid.Timestamp(time.Now()), rand.Reader).String()
}

func (s *server) createStore(name string) openfga.Store {
	st := &store{Store: openfga.Store{ID: newID(), Name: name, CreatedAt: time.Now().UTC()},
		tuples: map[openfga.TupleKey]struct{}{}}
	s.stores[st.ID] = st
	s.order = append(s.order, st.ID)
	return st.Store
}

// begin records a call and returns the error the call must fail with
// before applying its effect, if any, and whether it must fail after.
func (s *server) begin(c Call) (before error, after bool) {
	s.calls = append(s.calls, c)
	if s.down {
		return &openfga.Error{Kind: openfga.KindTransport, Message: "connection refused"}, false
	}
	if s.unexpected {
		return openfga.FromHTTP(http.StatusTeapot, []byte(`{"code":"teapot","message":"unexpected"}`)), false
	}
	if s.unauthenticated {
		return openfga.FromHTTP(http.StatusUnauthorized, []byte(`{"code":"unauthenticated","message":"unauthenticated"}`)), false
	}
	if n, ok := s.failAfter[c.Method]; ok {
		n--
		if n <= 0 {
			delete(s.failAfter, c.Method)
			return nil, true
		}
		s.failAfter[c.Method] = n
	}
	return nil, false
}

var errAfter = &openfga.Error{Kind: openfga.KindTransport, Message: "connection reset after the request was applied"}

func storeNotFound() error {
	return openfga.FromHTTP(http.StatusNotFound, []byte(`{"code":"store_id_not_found","message":"Store ID not found"}`))
}

func modelNotFound(id string) error {
	return openfga.FromHTTP(http.StatusBadRequest,
		fmt.Appendf(nil, `{"code":"authorization_model_not_found","message":"Authorization Model '%s' not found"}`, id))
}

type client struct {
	f        *Factory
	endpoint string
}

func (c *client) lock() *server {
	c.f.mu.Lock()
	return c.f.server(c.endpoint)
}

func (c *client) unlock() { c.f.mu.Unlock() }

func (c *client) Ping(context.Context) error {
	s := c.lock()
	defer c.unlock()
	before, after := s.begin(Call{Method: "Ping"})
	if before != nil {
		return before
	}
	if after {
		return errAfter
	}
	return nil
}

func (c *client) ListStoresByName(_ context.Context, name string) ([]openfga.Store, error) {
	s := c.lock()
	defer c.unlock()
	before, after := s.begin(Call{Method: "ListStores"})
	if before != nil {
		return nil, before
	}
	var out []openfga.Store
	for _, id := range s.order {
		if st := s.stores[id]; st.Name == name {
			out = append(out, st.Store)
		}
	}
	if after {
		return nil, errAfter
	}
	return out, nil
}

func (c *client) GetStore(_ context.Context, id string) (openfga.Store, error) {
	s := c.lock()
	defer c.unlock()
	before, after := s.begin(Call{Method: "GetStore", StoreID: id})
	if before != nil {
		return openfga.Store{}, before
	}
	st, ok := s.stores[id]
	if !ok {
		return openfga.Store{}, storeNotFound()
	}
	if after {
		return openfga.Store{}, errAfter
	}
	return st.Store, nil
}

func (c *client) CreateStore(_ context.Context, name string) (openfga.Store, error) {
	s := c.lock()
	defer c.unlock()
	before, after := s.begin(Call{Method: "CreateStore"})
	if before != nil {
		return openfga.Store{}, before
	}
	st := s.createStore(name)
	if after {
		return openfga.Store{}, errAfter
	}
	return st, nil
}

func (c *client) ReadAuthorizationModel(_ context.Context, storeID, modelID string) (*openfgav1.AuthorizationModel, error) {
	s := c.lock()
	defer c.unlock()
	before, after := s.begin(Call{Method: "ReadAuthorizationModel", StoreID: storeID, ModelID: modelID})
	if before != nil {
		return nil, before
	}
	st, ok := s.stores[storeID]
	if !ok {
		return nil, storeNotFound()
	}
	for _, m := range st.models {
		if m.GetId() == modelID {
			if after {
				return nil, errAfter
			}
			return proto.CloneOf(m), nil
		}
	}
	return nil, modelNotFound(modelID)
}

func (c *client) ReadAuthorizationModels(_ context.Context, storeID string, fn func(*openfgav1.AuthorizationModel) bool) error {
	s := c.lock()
	before, after := s.begin(Call{Method: "ReadAuthorizationModels", StoreID: storeID})
	if before != nil {
		c.unlock()
		return before
	}
	st, ok := s.stores[storeID]
	if !ok {
		c.unlock()
		return storeNotFound()
	}
	models := make([]*openfgav1.AuthorizationModel, 0, len(st.models))
	for _, m := range slices.Backward(st.models) { // newest first, as the server
		models = append(models, proto.CloneOf(m))
	}
	c.unlock()
	if after {
		return errAfter
	}
	for _, m := range models {
		if !fn(m) {
			break
		}
	}
	return nil
}

func (c *client) WriteAuthorizationModel(_ context.Context, storeID string, m *openfgav1.AuthorizationModel) (string, error) {
	s := c.lock()
	defer c.unlock()
	before, after := s.begin(Call{Method: "WriteAuthorizationModel", StoreID: storeID})
	if before != nil {
		return "", before
	}
	st, ok := s.stores[storeID]
	if !ok {
		return "", storeNotFound()
	}
	if s.rejectModels {
		return "", openfga.FromHTTP(http.StatusBadRequest,
			[]byte(`{"code":"invalid_authorization_model","message":"the fake server rejects every model"}`))
	}
	stored := &openfgav1.AuthorizationModel{
		Id:              newID(),
		SchemaVersion:   m.GetSchemaVersion(),
		TypeDefinitions: m.GetTypeDefinitions(),
		Conditions:      m.GetConditions(),
	}
	if stored.SchemaVersion == "" {
		stored.SchemaVersion = "1.1"
	}
	st.models = append(st.models, proto.CloneOf(stored))
	if after {
		return "", errAfter
	}
	return stored.GetId(), nil
}

func (c *client) Write(_ context.Context, storeID, modelID string, writes, deletes []openfga.TupleKey) error {
	s := c.lock()
	defer c.unlock()
	before, after := s.begin(Call{Method: "Write", StoreID: storeID, ModelID: modelID,
		Writes: slices.Clone(writes), Deletes: slices.Clone(deletes)})
	if before != nil {
		return before
	}
	st, ok := s.stores[storeID]
	if !ok {
		return storeNotFound()
	}
	if len(writes)+len(deletes) == 0 {
		return openfga.FromHTTP(http.StatusBadRequest, []byte(`{"code":"validation_error","message":"invalid WriteRequest: empty"}`))
	}
	if len(writes)+len(deletes) > s.writeLimit {
		return openfga.FromHTTP(http.StatusBadRequest, fmt.Appendf(nil,
			`{"code":"exceeded_entity_limit","message":"The number of write operations exceeds the allowed limit of %d"}`, s.writeLimit))
	}
	var model *openfgav1.AuthorizationModel
	for _, m := range st.models {
		if m.GetId() == modelID {
			model = m
		}
	}
	if model == nil {
		return modelNotFound(modelID)
	}
	seen := map[openfga.TupleKey]struct{}{}
	for _, t := range append(slices.Clone(writes), deletes...) {
		if _, dup := seen[t]; dup {
			return openfga.FromHTTP(http.StatusBadRequest, fmt.Appendf(nil,
				`{"code":"cannot_allow_duplicate_tuples_in_one_request","message":"duplicate tuple in write: %s"}`, t))
		}
		seen[t] = struct{}{}
	}
	for _, t := range writes {
		if err := validate(model, t); err != nil {
			return err
		}
		if _, exists := st.tuples[t]; exists && s.oldServer {
			return openfga.FromHTTP(http.StatusBadRequest, fmt.Appendf(nil,
				`{"code":"write_failed_due_to_invalid_input","message":"cannot write a tuple which already exists: user: '%s', relation: '%s', object: '%s': tuple to be written already existed or the tuple to be deleted did not exist"}`,
				t.User, t.Relation, t.Object))
		}
	}
	for _, t := range deletes {
		if _, exists := st.tuples[t]; !exists && s.oldServer {
			return openfga.FromHTTP(http.StatusBadRequest, fmt.Appendf(nil,
				`{"code":"write_failed_due_to_invalid_input","message":"cannot delete a tuple which does not exist: user: '%s', relation: '%s', object: '%s': tuple to be written already existed or the tuple to be deleted did not exist"}`,
				t.User, t.Relation, t.Object))
		}
	}
	for _, t := range writes {
		st.tuples[t] = struct{}{}
	}
	for _, t := range deletes {
		delete(st.tuples, t)
	}
	if after {
		return errAfter
	}
	return nil
}

// validate checks the tuple against the declared types and relations only.
func validate(m *openfgav1.AuthorizationModel, t openfga.TupleKey) error {
	typeDefs := map[string]*openfgav1.TypeDefinition{}
	for _, td := range m.GetTypeDefinitions() {
		typeDefs[td.GetType()] = td
	}
	invalid := func(reason string) error {
		return openfga.FromHTTP(http.StatusBadRequest, fmt.Appendf(nil,
			`{"code":"validation_error","message":"Invalid tuple '%s#%s@%s'. Reason: %s"}`, t.Object, t.Relation, t.User, reason))
	}
	objType, _, _ := strings.Cut(t.Object, ":")
	td, ok := typeDefs[objType]
	if !ok {
		return invalid(fmt.Sprintf("type '%s' not found", objType))
	}
	if _, ok := td.GetRelations()[t.Relation]; !ok {
		return invalid(fmt.Sprintf("relation '%s#%s' not found", objType, t.Relation))
	}
	userType, _, _ := strings.Cut(t.User, ":")
	if _, ok := typeDefs[userType]; !ok {
		return invalid(fmt.Sprintf("type '%s' not found", userType))
	}
	return nil
}
