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
	"context"
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
	"github.com/kraftr-tech/fga-topology-operator/internal/openfga"
)

// ResolveError is a failure to build the client of a server, with its
// condition reason.
type ResolveError struct {
	Reason, Message string
}

func (e *ResolveError) Error() string { return e.Reason + ": " + e.Message }

// ServerResolver turns an FGAServer reference into a Client. Every
// reconciler builds its client this way.
type ServerResolver struct {
	Client    client.Client
	APIReader client.Reader
	Factory   openfga.ClientFactory
}

// Resolve reads the FGAServer namespace/name and returns its client.
func (r *ServerResolver) Resolve(ctx context.Context, namespace, name string) (openfga.Client, *v1alpha1.FGAServer, error) {
	srv := &v1alpha1.FGAServer{}
	if err := r.Client.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, srv); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil, &ResolveError{Reason: v1alpha1.ReasonServerNotFound,
				Message: fmt.Sprintf("FGAServer %q not found", name)}
		}
		return nil, nil, err
	}
	c, err := r.ForServer(ctx, srv)
	return c, srv, err
}

// ForServer returns the client of srv. Secrets are read through the
// uncached APIReader on every call; the factory reuses the client while
// the server's generation and Secrets' resourceVersions are unchanged.
func (r *ServerResolver) ForServer(ctx context.Context, srv *v1alpha1.FGAServer) (openfga.Client, error) {
	var (
		creds openfga.Credentials
		refs  []string
	)
	read := func(sel v1alpha1.SecretKeySelector) ([]byte, error) {
		s := &corev1.Secret{}
		key := types.NamespacedName{Namespace: srv.Namespace, Name: sel.Name}
		if err := r.APIReader.Get(ctx, key, s); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, &ResolveError{Reason: v1alpha1.ReasonSecretUnavailable,
					Message: fmt.Sprintf("Secret %q not found", sel.Name)}
			}
			return nil, &ResolveError{Reason: v1alpha1.ReasonSecretUnavailable,
				Message: fmt.Sprintf("read Secret %q: %v", sel.Name, err)}
		}
		v, ok := s.Data[sel.Key]
		if !ok || len(v) == 0 {
			return nil, &ResolveError{Reason: v1alpha1.ReasonSecretUnavailable,
				Message: fmt.Sprintf("Secret %q has no key %q", sel.Name, sel.Key)}
		}
		refs = append(refs, key.String()+"@"+s.ResourceVersion)
		return v, nil
	}

	if srv.Spec.TLS != nil && srv.Spec.TLS.CASecretRef != nil {
		ca, err := read(*srv.Spec.TLS.CASecretRef)
		if err != nil {
			return nil, err
		}
		creds.CAPEM = ca
	}
	switch {
	case srv.Spec.Auth.PresharedKey != nil:
		v, err := read(srv.Spec.Auth.PresharedKey.SecretRef)
		if err != nil {
			return nil, err
		}
		creds.PresharedKey = string(v)
	case srv.Spec.Auth.ClientCredentials != nil:
		v, err := read(srv.Spec.Auth.ClientCredentials.ClientSecretRef)
		if err != nil {
			return nil, err
		}
		creds.ClientSecret = string(v)
	}

	c, err := r.Factory.For(client.ObjectKeyFromObject(srv), srv.UID, srv.Generation,
		openfga.SecretsHash(refs), srv.Spec, creds)
	switch {
	case errors.Is(err, openfga.ErrInvalidCA):
		return nil, &ResolveError{Reason: v1alpha1.ReasonSecretUnavailable,
			Message: fmt.Sprintf("Secret %q: %v", srv.Spec.TLS.CASecretRef.Name, err)}
	case err != nil:
		return nil, &ResolveError{Reason: v1alpha1.ReasonUnexpectedResponse, Message: err.Error()}
	}
	return c, nil
}
