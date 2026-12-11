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

{{/*
Quickstart turns one host value into the settings it implies. It runs at the
top of every template and changes the shared values once.
*/}}
{{- define "cluster-desk.quickstart" -}}
{{- $q := .Values.quickstart -}}
{{- if and $q.host (not (hasKey .Values "__quickstart")) -}}
{{- $_ := set .Values "__quickstart" true -}}
{{- if not (regexMatch "^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?([.][a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?)*$" $q.host) -}}
{{- fail "quickstart.host must be a lowercase DNS name such as pi5.local" -}}
{{- end -}}
{{- if and .Values.managed.enabled (ne .Values.managed.authentication "accounts") -}}
{{- fail "quickstart uses built-in accounts. Remove managed.authentication or set it to accounts" -}}
{{- end -}}
{{- if or .Values.tls.secretName .Values.proxyViewerUser -}}
{{- fail "quickstart ends TLS at the ingress. Leave tls.secretName and proxyViewerUser empty" -}}
{{- end -}}
{{- $url := printf "https://%s" $q.host -}}
{{- $found := false -}}
{{- range .Values.env -}}
{{- if eq .name "CLUSTERDESK_PUBLIC_URL" -}}
{{- if ne (trimSuffix "/" .value) $url -}}{{- fail (printf "CLUSTERDESK_PUBLIC_URL must be %s with quickstart.host" $url) -}}{{- end -}}
{{- $found = true -}}
{{- end -}}
{{- end -}}
{{- if not $found -}}
{{- $_ := set .Values "env" (append .Values.env (dict "name" "CLUSTERDESK_PUBLIC_URL" "value" $url)) -}}
{{- end -}}
{{- $_ := set .Values.managed "enabled" true -}}
{{- $_ := set .Values.managed "authentication" "accounts" -}}
{{- $_ := set .Values "allowWrites" true -}}
{{- if not .Values.persistence.existingClaim -}}
{{- $_ := set .Values.persistence "enabled" true -}}
{{- end -}}
{{- if and .Values.networkPolicy.enabled (not .Values.networkPolicy.allowedPeers) -}}
{{- $_ := set .Values.networkPolicy "allowedPeers" (list $q.ingressPeer) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/* The quickstart setup Secret name. */}}
{{- define "cluster-desk.setupSecret" -}}
{{- printf "%s-setup" (include "cluster-desk.name" . | trunc 57 | trimSuffix "-") -}}
{{- end -}}

{{/*
The one-time setup code, created once per render so NOTES and the Secret
agree. Characters avoid 0/O and 1/I.
*/}}
{{- define "cluster-desk.setupCode" -}}
{{- if not (hasKey .Values "__setupCode") -}}
{{- $r := randAlphaNum 16 | upper | replace "0" "Q" | replace "O" "W" | replace "1" "X" | replace "I" "Y" -}}
{{- $_ := set .Values "__setupCode" (printf "cd-setup-%s-%s-%s-%s" (substr 0 4 $r) (substr 4 8 $r) (substr 8 12 $r) (substr 12 16 $r)) -}}
{{- end -}}
{{- .Values.__setupCode -}}
{{- end -}}
