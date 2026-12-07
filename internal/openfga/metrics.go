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
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Metric names.
const (
	MetricRequests    = "fga_topology_operator_requests_total"
	MetricLastSuccess = "fga_topology_operator_last_success_timestamp_seconds"
)

// Metrics holds the operator's Prometheus collectors.
type Metrics struct {
	requests    *prometheus.CounterVec
	lastSuccess *prometheus.GaugeVec
	now         func() time.Time
}

// NewMetrics creates the collectors. Call Register to expose them.
func NewMetrics() *Metrics {
	return &Metrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: MetricRequests,
			Help: "Requests sent to OpenFGA servers, by FGAServer (namespace/name), method and HTTP status code (or \"transport\").",
		}, []string{"server", "method", "code"}),
		lastSuccess: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: MetricLastSuccess,
			Help: "Unix time of the last reconcile that ended with Ready=True, by kind, namespace and name.",
		}, []string{"kind", "namespace", "name"}),
		now: time.Now,
	}
}

// Register registers the collectors with reg.
func (m *Metrics) Register(reg prometheus.Registerer) error {
	for _, c := range []prometheus.Collector{m.requests, m.lastSuccess} {
		if err := reg.Register(c); err != nil {
			return err
		}
	}
	return nil
}

// RecordSuccess sets the last-success timestamp of an object to now.
func (m *Metrics) RecordSuccess(kind, namespace, name string) {
	m.lastSuccess.WithLabelValues(kind, namespace, name).Set(float64(m.now().Unix()))
}

// Forget removes the series of a deleted object.
func (m *Metrics) Forget(kind, namespace, name string) {
	m.lastSuccess.DeleteLabelValues(kind, namespace, name)
}

func (m *Metrics) observe(server, method string, err error) {
	code := "200"
	if err != nil {
		e := Classify(err)
		if e.HTTPStatus == 0 {
			code = "transport"
		} else {
			code = strconv.Itoa(e.HTTPStatus)
		}
	}
	m.requests.WithLabelValues(server, method, code).Inc()
}
