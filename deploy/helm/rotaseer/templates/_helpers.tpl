{{- define "rotaseer.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "rotaseer.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := include "rotaseer.name" . -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "rotaseer.labels" -}}
app.kubernetes.io/name: {{ include "rotaseer.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{/* Labels for one component. Call with (dict "root" $ "component" "server"). */}}
{{- define "rotaseer.componentLabels" -}}
{{ include "rotaseer.labels" .root }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{- define "rotaseer.selectorLabels" -}}
app.kubernetes.io/name: {{ include "rotaseer.name" .root }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{- define "rotaseer.serverName" -}}
{{- printf "%s-server" (include "rotaseer.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "rotaseer.controllerName" -}}
{{- printf "%s-controller" (include "rotaseer.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "rotaseer.serverServiceAccountName" -}}
{{- default (include "rotaseer.serverName" .) .Values.server.serviceAccount.name -}}
{{- end -}}

{{- define "rotaseer.controllerServiceAccountName" -}}
{{- default (include "rotaseer.controllerName" .) .Values.controller.serviceAccount.name -}}
{{- end -}}
