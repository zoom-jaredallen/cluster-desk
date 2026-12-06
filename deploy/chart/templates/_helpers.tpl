{{- define "cluster-desk.name" -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "cluster-desk.selector" -}}
app.kubernetes.io/name: cluster-desk
app.kubernetes.io/instance: {{ .Release.Name | quote }}
{{- end -}}

{{- define "cluster-desk.labels" -}}
{{ include "cluster-desk.selector" . }}
app.kubernetes.io/managed-by: {{ .Release.Service | quote }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimAll "-._" | quote }}
{{- end -}}

{{- define "cluster-desk.image" -}}
{{- if .Values.image.digest -}}
{{- printf "%s@%s" .Values.image.repository .Values.image.digest -}}
{{- else -}}
{{- printf "%s:%s" .Values.image.repository (default .Chart.AppVersion .Values.image.tag) -}}
{{- end -}}
{{- end -}}

{{- define "cluster-desk.claim" -}}
{{- if and .Values.managed.enabled .Values.managed.activityClaim -}}
{{ .Values.managed.activityClaim }}
{{- else if .Values.persistence.existingClaim -}}
{{ .Values.persistence.existingClaim }}
{{- else if .Values.persistence.enabled -}}
{{ printf "%s-data" (include "cluster-desk.name" . | trunc 58 | trimSuffix "-") }}
{{- end -}}
{{- end -}}
