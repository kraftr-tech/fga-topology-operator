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

// Package testenv starts an envtest API server with the operator's CRDs for
// the tests of several packages.
package testenv

import (
	"os"
	"path/filepath"
	"runtime"

	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
)

// Root returns the repository root.
func Root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// Start starts envtest with the CRDs of config/crd/bases. When
// KUBEBUILDER_ASSETS is unset, it looks for the binaries that
// `task setup-envtest` downloads into bin/k8s.
func Start() (*envtest.Environment, *rest.Config, error) {
	if err := v1alpha1.AddToScheme(scheme.Scheme); err != nil {
		return nil, nil, err
	}
	env := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join(Root(), "config", "crd", "bases")},
		ErrorIfCRDPathMissing: true,
	}
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		if dir := firstAssetsDir(); dir != "" {
			env.BinaryAssetsDirectory = dir
		}
	}
	cfg, err := env.Start()
	return env, cfg, err
}

func firstAssetsDir() string {
	base := filepath.Join(Root(), "bin", "k8s")
	entries, err := os.ReadDir(base)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() {
			return filepath.Join(base, e.Name())
		}
	}
	return ""
}
