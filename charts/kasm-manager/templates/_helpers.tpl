{{- define "kasm-manager.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "kasm-manager.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "kasm-manager.labels" -}}
app.kubernetes.io/name: {{ include "kasm-manager.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | quote }}
{{- end -}}

{{- define "kasm-manager.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kasm-manager.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "kasm-manager.serviceAccountName" -}}
{{ include "kasm-manager.fullname" . }}
{{- end -}}

{{- define "kasm-manager.tlsSecretName" -}}
{{- if .Values.tls.existingSecret -}}
{{- .Values.tls.existingSecret -}}
{{- else -}}
{{- printf "%s-tls" (include "kasm-manager.fullname" .) -}}
{{- end -}}
{{- end -}}

{{/*
  The port the manager listens on. Serving TLS in-process keeps the portal on a
  single origin, which the workspace-scoped grant cookies depend on.
*/}}
{{- define "kasm-manager.containerPort" -}}
{{- if .Values.tls.enabled -}}8443{{- else -}}8080{{- end -}}
{{- end -}}

{{/*
  Console listener port. Splitting it from the portal port is what keeps the
  console off the public entry point: the two get separate Services, so network
  policy and load balancers can treat them differently.
*/}}
{{- define "kasm-manager.consolePort" -}}
{{- if .Values.tls.enabled -}}9443{{- else -}}9080{{- end -}}
{{- end -}}

{{- define "kasm-manager.adminSecretName" -}}
{{- if .Values.admin.existingSecret -}}
{{- .Values.admin.existingSecret -}}
{{- else -}}
{{- printf "%s-admin" (include "kasm-manager.fullname" .) -}}
{{- end -}}
{{- end -}}
