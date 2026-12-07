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
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	"github.com/kraftr-tech/fga-topology-operator/api/v1alpha1"
	"github.com/kraftr-tech/fga-topology-operator/internal/openfga"
	"github.com/kraftr-tech/fga-topology-operator/internal/publish"
	"github.com/kraftr-tech/fga-topology-operator/internal/status"
)

// DefaultResyncInterval is the default of --resync-interval.
const DefaultResyncInterval = 5 * time.Minute

// conflictRequeue is the delay before a pass whose status write lost a
// conflict runs again.
const conflictRequeue = 200 * time.Millisecond

// Deps holds what every reconciler needs.
type Deps struct {
	// Client is the manager's cached client.
	Client client.Client
	// APIReader is the uncached reader, used for Secrets and to confirm
	// ConfigMap cache misses.
	APIReader client.Reader
	Scheme    *runtime.Scheme
	Recorder  events.EventRecorder
	Factory   openfga.ClientFactory
	// Metrics is optional.
	Metrics        *openfga.Metrics
	ResyncInterval time.Duration
}

func (d *Deps) resync() time.Duration {
	if d.ResyncInterval <= 0 {
		return DefaultResyncInterval
	}
	return d.ResyncInterval
}

func (d *Deps) resolver() *ServerResolver {
	return &ServerResolver{Client: d.Client, APIReader: d.APIReader, Factory: d.Factory}
}

// statusObject is a custom resource whose status the reconcilers write.
type statusObject interface {
	client.Object
	status.Object
}

// ReconcileError is returned to controller-runtime for the reasons that
// retry with exponential backoff.
type ReconcileError struct {
	Reason, Message string
}

func (e *ReconcileError) Error() string { return e.Reason + ": " + e.Message }

// result is the outcome of one pass of a reconciler.
type result = status.Result

func succeeded(msg string) result {
	return result{Reason: v1alpha1.ReasonSucceeded, Message: msg, ServerCalled: true}
}

// startPass marks a new generation as Progressing and returns whether the
// object had converged before this pass.
func (d *Deps) startPass(ctx context.Context, obj statusObject) (converged bool, err error) {
	converged = status.Converged(obj)
	if converged || obj.GetGeneration() == observedReadyGeneration(obj) {
		return converged, nil
	}
	status.Apply(obj, result{Reason: v1alpha1.ReasonProgressing, Message: "Reconciling a new generation"}, false)
	return false, d.Client.Status().Update(ctx, obj)
}

// requeueOnConflict turns a status write conflict at the start of a pass
// into a short requeue.
func requeueOnConflict(err error) (ctrl.Result, error) {
	if apierrors.IsConflict(err) {
		return ctrl.Result{RequeueAfter: conflictRequeue}, nil
	}
	return ctrl.Result{}, err
}

func observedReadyGeneration(obj statusObject) int64 {
	for _, c := range *obj.StatusConditions() {
		if c.Type == v1alpha1.ConditionReady {
			return c.ObservedGeneration
		}
	}
	return 0
}

// finish writes the conditions of res, emits the Warning Event when the
// object enters a warning reason, records the success metric, and returns
// what controller-runtime must do next.
func (d *Deps) finish(ctx context.Context, p *pass, obj statusObject, kind string, converged bool, res result) (ctrl.Result, error) {
	log := logf.FromContext(ctx)
	warn := status.Apply(obj, res, converged)
	if err := d.Client.Status().Update(ctx, obj); err != nil {
		if apierrors.IsConflict(err) {
			// The pass read a stale object; its effects on the server are
			// idempotent and the next pass reads the current object.
			log.V(1).Info("Status update conflict, requeueing")
			return ctrl.Result{RequeueAfter: conflictRequeue}, nil
		}
		return ctrl.Result{}, fmt.Errorf("update status: %w", err)
	}
	p.flush(d.Recorder)
	if warn && d.Recorder != nil {
		d.Recorder.Eventf(obj, nil, corev1.EventTypeWarning, res.Reason, "Reconcile", "%s", status.Truncate(res.Message))
	}
	if res.Reason == v1alpha1.ReasonSucceeded && d.Metrics != nil {
		d.Metrics.RecordSuccess(kind, obj.GetNamespace(), obj.GetName())
	}
	row := status.Lookup(res.Reason)
	if row.Retry {
		log.Info("Reconcile failed, retrying with backoff", "reason", res.Reason, "message", res.Message)
		return ctrl.Result{}, &ReconcileError{Reason: res.Reason, Message: res.Message}
	}
	return ctrl.Result{RequeueAfter: d.resync()}, nil
}

// pass holds the Normal events of one reconcile pass. They are emitted
// only once the status write of the pass succeeded, so that a pass that
// read a stale object, and whose status write therefore fails, emits none.
type pass struct {
	events []func(events.EventRecorder)
}

// event queues a Normal event.
func (p *pass) event(obj runtime.Object, reason, format string, args ...any) {
	p.events = append(p.events, func(r events.EventRecorder) {
		r.Eventf(obj, nil, corev1.EventTypeNormal, reason, "Reconcile", format, args...)
	})
}

// flush emits the queued events now.
func (p *pass) flush(r events.EventRecorder) {
	if r != nil {
		for _, e := range p.events {
			e(r)
		}
	}
	p.events = nil
}

// forget drops the metric series of a deleted object.
func (d *Deps) forget(kind string, key client.ObjectKey) {
	if d.Metrics != nil {
		d.Metrics.Forget(kind, key.Namespace, key.Name)
	}
}

// serverResult maps a failure shared by every kind: resolution errors and
// the transport, authentication and unknown client errors. ok is false
// when err needs a kind-specific reason.
func serverResult(err error) (res result, ok bool) {
	if re, ok := errors.AsType[*ResolveError](err); ok {
		return result{Reason: re.Reason, Message: re.Message}, true
	}
	e := openfga.Classify(err)
	switch e.Kind {
	case openfga.KindTransport:
		return result{Reason: v1alpha1.ReasonServerUnreachable, Message: e.Error()}, true
	case openfga.KindUnauthenticated:
		return result{Reason: v1alpha1.ReasonUnauthenticated, Message: e.Error()}, true
	case openfga.KindUnknown:
		return result{Reason: v1alpha1.ReasonUnexpectedResponse, Message: e.Error()}, true
	}
	return result{}, false
}

// unexpected maps any error not handled by a reconciler.
func unexpected(err error) result {
	if res, ok := serverResult(err); ok {
		return res
	}
	return result{Reason: v1alpha1.ReasonUnexpectedResponse, Message: err.Error()}
}

// skipReconcile reports whether obj is being deleted. No kind has a
// finalizer, so such an object is about to disappear: the operator neither
// calls the server nor publishes for it.
func skipReconcile(obj metav1.Object) bool {
	return obj.GetDeletionTimestamp() != nil
}

// ignoreTerminating ends the pass without error when err comes from a write
// refused because the namespace is being deleted: the namespace controller
// removes the published ConfigMaps before (or while) it removes their owners,
// and recreating them can only fail.
func ignoreTerminating(ctx context.Context, err error) (ctrl.Result, error) {
	if apierrors.HasStatusCause(err, corev1.NamespaceTerminatingCause) {
		logf.FromContext(ctx).V(1).Info("Namespace is being deleted, skipping reconcile")
		return ctrl.Result{}, nil
	}
	return ctrl.Result{}, err
}

// publishResult maps a ConfigMap publication error; ok is false for an
// error of the Kubernetes API, which the caller returns as is.
func publishResult(err error) (res result, ok bool) {
	switch {
	case errors.Is(err, publish.ErrForeignConfigMap):
		return result{Reason: v1alpha1.ReasonConfigMapConflict, Message: err.Error(), ServerCalled: true}, true
	case errors.Is(err, publish.ErrApplyConflict):
		return result{Reason: v1alpha1.ReasonConfigMapApplyConflict, Message: err.Error(), ServerCalled: true}, true
	}
	return result{}, false
}

// apiURL is the URL published to consumers.
func apiURL(srv *v1alpha1.FGAServer) string {
	if srv.Spec.ClientEndpoint != "" {
		return srv.Spec.ClientEndpoint
	}
	return srv.Spec.Endpoint
}
