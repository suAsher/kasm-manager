package metrics

import (
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

var Default = NewCollectors()

func init() {
	Default.MustRegister(metrics.Registry)
}

type Collectors struct {
	apiDuration       *prometheus.HistogramVec
	apiRequests       *prometheus.CounterVec
	loginFailures     *prometheus.CounterVec
	reconcileDuration *prometheus.HistogramVec
	reconcileTotal    *prometheus.CounterVec
	workspacePhases   *prometheus.GaugeVec
}

func NewCollectors() *Collectors {
	return &Collectors{
		apiDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "kasm_manager_api_request_duration_seconds",
				Help:    "Duration of Kasm Manager API requests.",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"method", "route", "status_class"},
		),
		apiRequests: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "kasm_manager_api_requests_total",
				Help: "Total Kasm Manager API requests.",
			},
			[]string{"method", "route", "status_class"},
		),
		loginFailures: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "kasm_manager_login_failures_total",
				Help: "Total failed administrator login attempts.",
			},
			[]string{"reason"},
		),
		reconcileDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "kasm_manager_reconcile_duration_seconds",
				Help:    "Duration of Kasm workspace reconciliations.",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"result"},
		),
		reconcileTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "kasm_manager_reconcile_total",
				Help: "Total Kasm workspace reconciliations.",
			},
			[]string{"result"},
		),
		workspacePhases: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{
				Name: "kasm_manager_workspace_phase_total",
				Help: "Current number of Kasm workspaces by phase.",
			},
			[]string{"phase"},
		),
	}
}

func (collectors *Collectors) MustRegister(registerer prometheus.Registerer) {
	registerer.MustRegister(
		collectors.apiDuration,
		collectors.apiRequests,
		collectors.loginFailures,
		collectors.reconcileDuration,
		collectors.reconcileTotal,
		collectors.workspacePhases,
	)
}

func (collectors *Collectors) ObserveAPIRequest(
	method string,
	route string,
	statusClass string,
	duration time.Duration,
) {
	collectors.apiRequests.WithLabelValues(method, route, statusClass).Inc()
	collectors.apiDuration.WithLabelValues(method, route, statusClass).Observe(duration.Seconds())
}

func (collectors *Collectors) RecordLoginFailure(reason string) {
	collectors.loginFailures.WithLabelValues(reason).Inc()
}

func (collectors *Collectors) RecordReconcile(result string, duration time.Duration) {
	collectors.reconcileTotal.WithLabelValues(result).Inc()
	collectors.reconcileDuration.WithLabelValues(result).Observe(duration.Seconds())
}

func (collectors *Collectors) SetWorkspacePhase(phase string, count float64) {
	collectors.workspacePhases.WithLabelValues(phase).Set(count)
}

func StatusClass(status int) string {
	return httpStatusClass(status)
}

func httpStatusClass(status int) string {
	if status < 100 {
		return "unknown"
	}
	return strconv.Itoa(status/100) + "xx"
}
