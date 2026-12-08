{{- define "global-privacy-os.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "global-privacy-os.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name (include "global-privacy-os.name" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "global-privacy-os.labels" -}}
app.kubernetes.io/name: {{ include "global-privacy-os.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: global-privacy-os
{{- end -}}

{{- define "global-privacy-os.selectorLabels" -}}
app.kubernetes.io/name: {{ include "global-privacy-os.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
