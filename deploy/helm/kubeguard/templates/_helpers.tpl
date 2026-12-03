{{- define "kubeguard.fullname" -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "kubeguard.selectorLabels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: gateway
{{- end -}}

{{- define "kubeguard.labels" -}}
{{ include "kubeguard.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
{{- end -}}

{{- define "kubeguard.agentsSecret" -}}
{{- default (printf "%s-agents" (include "kubeguard.fullname" .)) .Values.agentsExistingSecret -}}
{{- end -}}

{{/* A file from values when set, else the reviewed copy bundled in files/. */}}
{{- define "kubeguard.file" -}}
{{- $root := index . 0 -}}{{- $override := index . 1 -}}{{- $path := index . 2 -}}
{{- if $override -}}{{ $override }}{{- else -}}{{ $root.Files.Get $path }}{{- end -}}
{{- end -}}

{{- define "kubeguard.consoleSelectorLabels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: console
{{- end -}}

{{- define "kubeguard.runbooksName" -}}
{{- printf "%s-runbooks" (include "kubeguard.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "kubeguard.runbooksSelectorLabels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: runbooks
{{- end -}}

{{- define "kubeguard.runbooksLabels" -}}
{{ include "kubeguard.runbooksSelectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
{{- end -}}

{{- define "kubeguard.consoleLabels" -}}
{{ include "kubeguard.consoleSelectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
{{- end -}}
