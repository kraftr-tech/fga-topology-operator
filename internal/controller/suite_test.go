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
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
	"github.com/kraftr-tech/fga-topology-operator/internal/openfga"
	"github.com/kraftr-tech/fga-topology-operator/internal/openfga/fake"
	"github.com/kraftr-tech/fga-topology-operator/internal/testenv"
)

const testResync = time.Second

var (
	ctx       context.Context
	cancel    context.CancelFunc
	testEnv   *envtest.Environment
	k8sClient client.Client
	fga       *fake.Factory
	evlog     *eventLog
	hidden    *hiddenConfigMaps
	deps      *Deps
)

func TestControllers(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Controller Suite")
}

var _ = BeforeSuite(func() {
	logf.SetLogger(zap.New(zap.WriteTo(GinkgoWriter), zap.UseDevMode(true)))
	ctx, cancel = context.WithCancel(context.TODO())

	var err error
	env, restCfg, err := testenv.Start()
	Expect(err).NotTo(HaveOccurred())
	testEnv = env

	k8sClient, err = client.New(restCfg, client.Options{Scheme: scheme.Scheme})
	Expect(err).NotTo(HaveOccurred())

	mgr, err := ctrl.NewManager(restCfg, ctrl.Options{
		Scheme:  scheme.Scheme,
		Metrics: metricsserver.Options{BindAddress: "0"},
		Cache: cache.Options{ByObject: map[client.Object]cache.ByObject{
			&corev1.ConfigMap{}: {Label: labels.SelectorFromSet(labels.Set{v1alpha1.LabelManagedBy: v1alpha1.ManagedByValue})},
		}},
		Client: client.Options{Cache: &client.CacheOptions{DisableFor: []client.Object{&corev1.Secret{}}}},
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(SetupIndexes(ctx, mgr)).To(Succeed())

	fga = fake.NewFactory()
	evlog = &eventLog{}
	hidden = &hiddenConfigMaps{Reader: mgr.GetAPIReader(), names: map[string]bool{}}
	deps = &Deps{
		Client:         mgr.GetClient(),
		APIReader:      hidden,
		Scheme:         mgr.GetScheme(),
		Recorder:       evlog,
		Factory:        fga,
		Metrics:        openfga.NewMetrics(),
		ResyncInterval: testResync,
	}
	Expect((&FGAServerReconciler{Deps: deps}).SetupWithManager(mgr)).To(Succeed())
	Expect((&FGAStoreReconciler{Deps: deps}).SetupWithManager(mgr)).To(Succeed())
	Expect((&FGAModelReconciler{Deps: deps}).SetupWithManager(mgr)).To(Succeed())
	Expect((&FGATupleSetReconciler{Deps: deps}).SetupWithManager(mgr)).To(Succeed())

	go func() {
		defer GinkgoRecover()
		Expect(mgr.Start(ctx)).To(Succeed())
	}()
})

var _ = AfterSuite(func() {
	cancel()
	if testEnv != nil {
		Expect(testEnv.Stop()).To(Succeed())
	}
})

// eventLog records the events emitted by the reconcilers.
type eventLog struct {
	mu  sync.Mutex
	all []recordedEvent
}

type recordedEvent struct {
	namespace, name, kind string
	eventType, reason     string
	note                  string
}

func (l *eventLog) Eventf(regarding runtime.Object, _ runtime.Object, eventtype, reason, _ string, note string, args ...any) {
	o, ok := regarding.(client.Object)
	if !ok {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.all = append(l.all, recordedEvent{namespace: o.GetNamespace(), name: o.GetName(),
		kind: fmt.Sprintf("%T", o), eventType: eventtype, reason: reason, note: fmt.Sprintf(note, args...)})
}

// count returns the number of events of an object with that type and reason.
func (l *eventLog) count(o client.Object, eventType, reason string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, e := range l.all {
		if e.namespace == o.GetNamespace() && e.name == o.GetName() && e.kind == fmt.Sprintf("%T", o) &&
			e.eventType == eventType && e.reason == reason {
			n++
		}
	}
	return n
}

// notes counts the events of an object with that reason whose note contains substr.
func (l *eventLog) notes(o client.Object, reason, substr string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, e := range l.all {
		if e.namespace == o.GetNamespace() && e.name == o.GetName() && e.reason == reason && strings.Contains(e.note, substr) {
			n++
		}
	}
	return n
}

// hiddenConfigMaps is the APIReader; it answers NotFound for the ConfigMaps
// whose name is hidden, as a lost race with another writer would.
type hiddenConfigMaps struct {
	client.Reader
	mu    sync.Mutex
	names map[string]bool
}

func (h *hiddenConfigMaps) hide(ns, name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.names[ns+"/"+name] = true
}

func (h *hiddenConfigMaps) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if _, ok := obj.(*corev1.ConfigMap); ok {
		h.mu.Lock()
		hide := h.names[key.String()]
		h.mu.Unlock()
		if hide {
			return apierrors.NewNotFound(schema.GroupResource{Resource: "configmaps"}, key.Name)
		}
	}
	return h.Reader.Get(ctx, key, obj, opts...)
}
