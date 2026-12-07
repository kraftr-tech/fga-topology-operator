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
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"sync"

	"k8s.io/apimachinery/pkg/types"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

// ClientFactory returns the Client of one FGAServer.
type ClientFactory interface {
	// For returns the cached Client of the server, or builds a new one when
	// the server's UID, generation or referenced Secrets changed.
	For(server types.NamespacedName, serverUID types.UID, generation int64,
		secretsHash string, conn v1alpha1.FGAServerSpec, creds Credentials) (Client, error)
}

// SecretsHash returns a SHA-256 over the sorted
// `namespace/name@resourceVersion` of every referenced Secret.
func SecretsHash(refs []string) string {
	s := slices.Clone(refs)
	slices.Sort(s)
	sum := sha256.Sum256([]byte(strings.Join(s, "\n")))
	return hex.EncodeToString(sum[:])
}

type cacheKey struct {
	uid         types.UID
	generation  int64
	secretsHash string
}

// Factory is the ClientFactory used by the manager. It caches one Client
// (and its http.Client and token source) per server object.
type Factory struct {
	// Metrics, when set, instruments every Client.
	Metrics *Metrics
	// newClient builds the Client; replaced in tests.
	newClient func(conn v1alpha1.FGAServerSpec, creds Credentials) (Client, error)

	mu      sync.Mutex
	entries map[types.UID]cacheEntry
}

type cacheEntry struct {
	key    cacheKey
	client Client
}

// NewFactory returns a Factory that builds go-sdk clients.
func NewFactory(m *Metrics) *Factory {
	return &Factory{Metrics: m, newClient: buildSDKClient, entries: map[types.UID]cacheEntry{}}
}

func buildSDKClient(conn v1alpha1.FGAServerSpec, creds Credentials) (Client, error) {
	hc, err := NewHTTPClient(conn, creds)
	if err != nil {
		return nil, err
	}
	return NewSDKClient(conn.Endpoint, hc)
}

// For implements ClientFactory.
func (f *Factory) For(server types.NamespacedName, serverUID types.UID, generation int64,
	secretsHash string, conn v1alpha1.FGAServerSpec, creds Credentials) (Client, error) {
	key := cacheKey{uid: serverUID, generation: generation, secretsHash: secretsHash}
	f.mu.Lock()
	defer f.mu.Unlock()
	if e, ok := f.entries[serverUID]; ok && e.key == key {
		return e.client, nil
	}
	c, err := f.newClient(conn, creds)
	if err != nil {
		return nil, err
	}
	c = Instrument(c, server.String(), f.Metrics)
	// A new key for the same server evicts the older entry.
	f.entries[serverUID] = cacheEntry{key: key, client: c}
	return c, nil
}

// Len returns the number of cached clients.
func (f *Factory) Len() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.entries)
}

// Forget drops the cached client of a deleted server.
func (f *Factory) Forget(serverUID types.UID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.entries, serverUID)
}
