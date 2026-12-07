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

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
)

// instrumented counts every call of the wrapped Client.
type instrumented struct {
	next    Client
	server  string
	metrics *Metrics
}

// Instrument wraps c so that every call increments the requests counter
// with the server label. ReadAuthorizationModels and ListStoresByName count
// as one call each, whatever the number of pages.
func Instrument(c Client, server string, m *Metrics) Client {
	if m == nil {
		return c
	}
	return &instrumented{next: c, server: server, metrics: m}
}

func (i *instrumented) ListStoresByName(ctx context.Context, name string) ([]Store, error) {
	s, err := i.next.ListStoresByName(ctx, name)
	i.metrics.observe(i.server, "ListStores", err)
	return s, err
}

func (i *instrumented) GetStore(ctx context.Context, id string) (Store, error) {
	s, err := i.next.GetStore(ctx, id)
	i.metrics.observe(i.server, "GetStore", err)
	return s, err
}

func (i *instrumented) CreateStore(ctx context.Context, name string) (Store, error) {
	s, err := i.next.CreateStore(ctx, name)
	i.metrics.observe(i.server, "CreateStore", err)
	return s, err
}

func (i *instrumented) ReadAuthorizationModel(ctx context.Context, storeID, modelID string) (*openfgav1.AuthorizationModel, error) {
	m, err := i.next.ReadAuthorizationModel(ctx, storeID, modelID)
	i.metrics.observe(i.server, "ReadAuthorizationModel", err)
	return m, err
}

func (i *instrumented) ReadAuthorizationModels(ctx context.Context, storeID string, fn func(*openfgav1.AuthorizationModel) bool) error {
	err := i.next.ReadAuthorizationModels(ctx, storeID, fn)
	i.metrics.observe(i.server, "ReadAuthorizationModels", err)
	return err
}

func (i *instrumented) WriteAuthorizationModel(ctx context.Context, storeID string, m *openfgav1.AuthorizationModel) (string, error) {
	id, err := i.next.WriteAuthorizationModel(ctx, storeID, m)
	i.metrics.observe(i.server, "WriteAuthorizationModel", err)
	return id, err
}

func (i *instrumented) Write(ctx context.Context, storeID, modelID string, writes, deletes []TupleKey) error {
	err := i.next.Write(ctx, storeID, modelID, writes, deletes)
	i.metrics.observe(i.server, "Write", err)
	return err
}

func (i *instrumented) Ping(ctx context.Context) error {
	err := i.next.Ping(ctx)
	i.metrics.observe(i.server, "ListStores", err)
	return err
}
