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

// Package openfga is the narrow OpenFGA client used by the reconcilers: its
// interface, the go-sdk implementation, error classification, the client
// cache and the metrics. Only this package imports github.com/openfga/go-sdk.
package openfga

import (
	"context"
	"time"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
)

// Store is the metadata of an OpenFGA store.
type Store struct {
	ID        string
	Name      string
	CreatedAt time.Time
}

// TupleKey is a tuple without a condition.
type TupleKey struct {
	User, Relation, Object string
}

// Client is the subset of the OpenFGA API used by the operator. Every
// method returns an *Error on failure.
type Client interface {
	// ListStoresByName pages through ListStores with the name filter and
	// keeps exact name matches.
	ListStoresByName(ctx context.Context, name string) ([]Store, error)
	GetStore(ctx context.Context, id string) (Store, error)
	CreateStore(ctx context.Context, name string) (Store, error)
	ReadAuthorizationModel(ctx context.Context, storeID, modelID string) (*openfgav1.AuthorizationModel, error)
	// ReadAuthorizationModels calls fn for each model, page by page,
	// until fn returns false.
	ReadAuthorizationModels(ctx context.Context, storeID string, fn func(*openfgav1.AuthorizationModel) bool) error
	WriteAuthorizationModel(ctx context.Context, storeID string, m *openfgav1.AuthorizationModel) (string, error)
	// Write sends one request with on_duplicate=ignore and on_missing=ignore.
	Write(ctx context.Context, storeID, modelID string, writes, deletes []TupleKey) error
	// Ping calls ListStores with page size 1.
	Ping(ctx context.Context) error
}
