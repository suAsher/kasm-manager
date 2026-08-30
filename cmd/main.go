/*
Copyright 2026.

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

package main

import (
	"context"
	"crypto/tls"
	"flag"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"time"

	// Import all Kubernetes client auth plugins (e.g. Azure, GCP, OIDC, etc.)
	// to ensure that exec-entrypoint and run can make use of them.
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/kubernetes"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/metrics/filters"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
	"wellspiking.ai/platform/kasm-manager/internal/builders"
	"wellspiking.ai/platform/kasm-manager/internal/controller"
	"wellspiking.ai/platform/kasm-manager/internal/platform"
	platformserver "wellspiking.ai/platform/kasm-manager/internal/server"
	// +kubebuilder:scaffold:imports
)

var (
	scheme   = runtime.NewScheme()
	setupLog = ctrl.Log.WithName("setup")
)

func init() {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))

	utilruntime.Must(kasmv1alpha1.AddToScheme(scheme))
	// +kubebuilder:scaffold:scheme
}

// nolint:gocyclo
// idleStopAfter reads how long a desktop may go unused before it is stopped.
// Absent or unparseable means the sweep stays off: stopping somebody's desktop
// is not something to do on a misread configuration value.
func idleStopAfter() time.Duration {
	raw := strings.TrimSpace(os.Getenv("IDLE_STOP_AFTER"))
	if raw == "" {
		return 0
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil || parsed <= 0 {
		setupLog.Info("Ignoring invalid IDLE_STOP_AFTER", "value", raw)
		return 0
	}
	return parsed
}

func main() {
	var metricsAddr string
	var metricsCertPath, metricsCertName, metricsCertKey string
	var webhookCertPath, webhookCertName, webhookCertKey string
	var enableLeaderElection bool
	var probeAddr string
	var secureMetrics bool
	var enableHTTP2 bool
	var tlsOpts []func(*tls.Config)
	flag.StringVar(&metricsAddr, "metrics-bind-address", "0", "The address the metrics endpoint binds to. "+
		"Use :8443 for HTTPS or :8080 for HTTP, or leave as 0 to disable the metrics service.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to.")
	flag.BoolVar(&enableLeaderElection, "leader-elect", false,
		"Enable leader election for controller manager. "+
			"Enabling this will ensure there is only one active controller manager.")
	flag.BoolVar(&secureMetrics, "metrics-secure", true,
		"If set, the metrics endpoint is served securely via HTTPS. Use --metrics-secure=false to use HTTP instead.")
	flag.StringVar(&webhookCertPath, "webhook-cert-path", "", "The directory that contains the webhook certificate.")
	flag.StringVar(&webhookCertName, "webhook-cert-name", "tls.crt", "The name of the webhook certificate file.")
	flag.StringVar(&webhookCertKey, "webhook-cert-key", "tls.key", "The name of the webhook key file.")
	flag.StringVar(&metricsCertPath, "metrics-cert-path", "",
		"The directory that contains the metrics server certificate.")
	flag.StringVar(&metricsCertName, "metrics-cert-name", "tls.crt", "The name of the metrics server certificate file.")
	flag.StringVar(&metricsCertKey, "metrics-cert-key", "tls.key", "The name of the metrics server key file.")
	flag.BoolVar(&enableHTTP2, "enable-http2", false,
		"If set, HTTP/2 will be enabled for the metrics and webhook servers")
	opts := zap.Options{
		Development: true,
	}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()

	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))

	// if the enable-http2 flag is false (the default), http/2 should be disabled
	// due to its vulnerabilities. More specifically, disabling http/2 will
	// prevent from being vulnerable to the HTTP/2 Stream Cancellation and
	// Rapid Reset CVEs. For more information see:
	// - https://github.com/advisories/GHSA-qppj-fm5r-hxr3
	// - https://github.com/advisories/GHSA-4374-p667-p6c8
	disableHTTP2 := func(c *tls.Config) {
		setupLog.Info("Disabling HTTP/2")
		c.NextProtos = []string{"http/1.1"}
	}

	if !enableHTTP2 {
		tlsOpts = append(tlsOpts, disableHTTP2)
	}

	// Initial webhook TLS options
	webhookTLSOpts := tlsOpts
	webhookServerOptions := webhook.Options{
		TLSOpts: webhookTLSOpts,
	}

	if len(webhookCertPath) > 0 {
		setupLog.Info("Initializing webhook certificate watcher using provided certificates",
			"webhook-cert-path", webhookCertPath, "webhook-cert-name", webhookCertName, "webhook-cert-key", webhookCertKey)

		webhookServerOptions.CertDir = webhookCertPath
		webhookServerOptions.CertName = webhookCertName
		webhookServerOptions.KeyName = webhookCertKey
	}

	webhookServer := webhook.NewServer(webhookServerOptions)

	// Metrics endpoint is enabled in 'config/default/kustomization.yaml'. The Metrics options configure the server.
	// More info:
	// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.23.3/pkg/metrics/server
	// - https://book.kubebuilder.io/reference/metrics.html
	metricsServerOptions := metricsserver.Options{
		BindAddress:   metricsAddr,
		SecureServing: secureMetrics,
		TLSOpts:       tlsOpts,
	}

	if secureMetrics {
		// FilterProvider is used to protect the metrics endpoint with authn/authz.
		// These configurations ensure that only authorized users and service accounts
		// can access the metrics endpoint. The RBAC are configured in 'config/rbac/kustomization.yaml'. More info:
		// https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.23.3/pkg/metrics/filters#WithAuthenticationAndAuthorization
		metricsServerOptions.FilterProvider = filters.WithAuthenticationAndAuthorization
	}

	// If the certificate is not specified, controller-runtime will automatically
	// generate self-signed certificates for the metrics server. While convenient for development and testing,
	// this setup is not recommended for production.
	//
	// TODO(user): If you enable certManager, uncomment the following lines:
	// - [METRICS-WITH-CERTS] at config/default/kustomization.yaml to generate and use certificates
	// managed by cert-manager for the metrics server.
	// - [PROMETHEUS-WITH-CERTS] at config/prometheus/kustomization.yaml for TLS certification.
	if len(metricsCertPath) > 0 {
		setupLog.Info("Initializing metrics certificate watcher using provided certificates",
			"metrics-cert-path", metricsCertPath, "metrics-cert-name", metricsCertName, "metrics-cert-key", metricsCertKey)

		metricsServerOptions.CertDir = metricsCertPath
		metricsServerOptions.CertName = metricsCertName
		metricsServerOptions.KeyName = metricsCertKey
	}

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsServerOptions,
		WebhookServer:          webhookServer,
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         enableLeaderElection,
		LeaderElectionID:       "9d12a763.wellspiking.ai",
		// LeaderElectionReleaseOnCancel defines if the leader should step down voluntarily
		// when the Manager ends. This requires the binary to immediately end when the
		// Manager is stopped, otherwise, this setting is unsafe. Setting this significantly
		// speeds up voluntary leader transitions as the new leader don't have to wait
		// LeaseDuration time first.
		//
		// In the default scaffold provided, the program ends immediately after
		// the manager stops, so would be fine to enable this option. However,
		// if you are doing or is intended to do any operation such as perform cleanups
		// after the manager stops then its usage might be unsafe.
		// LeaderElectionReleaseOnCancel: true,
	})
	if err != nil {
		setupLog.Error(err, "Failed to start manager")
		os.Exit(1)
	}

	permissionInitImage := builders.PermissionImageOrDefault(os.Getenv("PERMISSION_INIT_IMAGE"))
	if err := (&controller.KasmWorkspaceReconciler{
		Client:              mgr.GetClient(),
		Scheme:              mgr.GetScheme(),
		PermissionInitImage: permissionInitImage,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "kasmworkspace")
		os.Exit(1)
	}
	// +kubebuilder:scaffold:builder

	clientset, err := kubernetes.NewForConfig(mgr.GetConfig())
	if err != nil {
		setupLog.Error(err, "Failed to create Kubernetes clientset")
		os.Exit(1)
	}
	workspaceManager := &platform.WorkspaceManager{
		Client: mgr.GetClient(),
		PodLogs: platform.PodLogReaderFunc(func(
			ctx context.Context,
			namespace string,
			pod string,
			container string,
			tailLines int64,
		) (string, error) {
			raw, err := clientset.CoreV1().Pods(namespace).GetLogs(
				pod,
				&corev1.PodLogOptions{
					Container: container,
					TailLines: &tailLines,
				},
			).DoRaw(ctx)
			return string(raw), err
		}),
	}
	var sessionRegistry *platform.SessionRegistry
	// Desktop occupancy lives in Leases in the manager's own namespace, which
	// is the one namespace every replica is guaranteed to be able to write to.
	//
	// This deliberately does NOT use mgr.GetClient(). That client is backed by a
	// cache, and the first read of a new kind starts a cluster-wide informer for
	// it. The manager only holds a namespaced Role for Leases, so that informer's
	// watch is refused, the cache never syncs, and every read blocks forever —
	// which hangs the desktop stream that triggered it. A direct client makes an
	// ordinary API call per operation, which is the right trade at a few
	// operations per desktop per minute.
	if namespace := strings.TrimSpace(os.Getenv("POD_NAMESPACE")); namespace != "" {
		directClient, err := client.New(mgr.GetConfig(), client.Options{Scheme: mgr.GetScheme()})
		if err != nil {
			setupLog.Error(err, "Failed to create uncached client for desktop sessions")
			os.Exit(1)
		}
		sessionRegistry = platform.NewSessionRegistry(
			directClient,
			namespace,
			platformserver.DesktopSessionTTL,
			time.Now,
		)
	} else {
		setupLog.Info(
			"POD_NAMESPACE is unset, desktop exclusivity is disabled",
		)
	}

	serverConfig, httpAddress, err := platformserver.ConfigFromEnvironment(
		os.Getenv,
		workspaceManager,
	)
	if err != nil {
		setupLog.Error(err, "Failed to load management API configuration")
		os.Exit(1)
	}
	staticAssets, err := fs.Sub(webAssets, "dist")
	if err != nil {
		setupLog.Error(err, "Failed to load embedded web assets")
		os.Exit(1)
	}
	serverConfig.StaticAssets = staticAssets
	// Shared by both listeners so a rolling update waits for desktop streams
	// wherever they were accepted.
	drainTracker := platformserver.NewDrainTracker()
	serverConfig.Drain = drainTracker
	if sessionRegistry != nil {
		serverConfig.DesktopSessions = sessionRegistry
	}

	// Stopping unused desktops is what keeps memory tracking what is actually
	// being used rather than what has been provisioned. Off unless configured,
	// and useless without the session registry: with no way to see who is
	// connected, the sweep cannot tell an unused desktop from a busy one.
	if idleAfter := idleStopAfter(); idleAfter > 0 && sessionRegistry != nil {
		stopper := &controller.IdleStopper{
			Workspaces: workspaceManager,
			Sessions:   sessionRegistry,
			After:      idleAfter,
		}
		if err := mgr.Add(stopper); err != nil {
			setupLog.Error(err, "Failed to register the idle desktop sweep")
			os.Exit(1)
		}
	}

	// With a console listener configured, the public address serves desktop
	// sessions only: the console UI and the management API are not routable
	// there at all, so an end user who trims the URL cannot reach an
	// administrator login.
	publicRouter := platformserver.NewRouter
	if serverConfig.ConsoleBindAddress != "" {
		publicRouter = platformserver.NewPortalRouter
	}
	router, err := publicRouter(serverConfig)
	if err != nil {
		setupLog.Error(err, "Failed to create management API router")
		os.Exit(1)
	}
	httpServer := &http.Server{
		Addr:              httpAddress,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	if serverConfig.TLSCertFile != "" {
		platformserver.DisableHTTP2(httpServer)
	}
	platformserver.TuneKeepAlive(httpServer, platformserver.DesktopKeepAlivePeriod)
	drainTimeout := platformserver.DefaultDrainTimeout
	if raw := strings.TrimSpace(os.Getenv("DRAIN_TIMEOUT")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			drainTimeout = parsed
		} else {
			setupLog.Info("Ignoring invalid DRAIN_TIMEOUT", "value", raw)
		}
	}
	if err := mgr.Add(platformserver.APIRunnable{Run: func(ctx context.Context) error {
		setupLog.Info(
			"Starting portal listener",
			"address", httpAddress,
			"tls", serverConfig.TLSCertFile != "",
			"consoleSeparate", serverConfig.ConsoleBindAddress != "",
		)
		return platformserver.RunHTTPSWithDrain(
			ctx,
			httpServer,
			serverConfig.TLSCertFile,
			serverConfig.TLSKeyFile,
			drainTracker,
			drainTimeout,
		)
	}}); err != nil {
		setupLog.Error(err, "Failed to register management API")
		os.Exit(1)
	}

	if serverConfig.ConsoleBindAddress != "" {
		consoleRouter, err := platformserver.NewRouter(serverConfig)
		if err != nil {
			setupLog.Error(err, "Failed to create console router")
			os.Exit(1)
		}
		consoleServer := &http.Server{
			Addr:              serverConfig.ConsoleBindAddress,
			Handler:           consoleRouter,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      30 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		if serverConfig.TLSCertFile != "" {
			platformserver.DisableHTTP2(consoleServer)
		}
		platformserver.TuneKeepAlive(consoleServer, platformserver.DesktopKeepAlivePeriod)
		if err := mgr.Add(platformserver.APIRunnable{Run: func(ctx context.Context) error {
			setupLog.Info("Starting console listener", "address", serverConfig.ConsoleBindAddress)
			return platformserver.RunHTTPS(
				ctx,
				consoleServer,
				serverConfig.TLSCertFile,
				serverConfig.TLSKeyFile,
			)
		}}); err != nil {
			setupLog.Error(err, "Failed to register console listener")
			os.Exit(1)
		}
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "Failed to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "Failed to set up ready check")
		os.Exit(1)
	}

	setupLog.Info("Starting manager")
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		setupLog.Error(err, "Failed to run manager")
		os.Exit(1)
	}
}
