{{- define "ella-mocn.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "ella-mocn.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{- define "ella-mocn.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "ella-mocn.selectorLabels" -}}
app.kubernetes.io/name: {{ include "ella-mocn.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "ella-mocn.labels" -}}
helm.sh/chart: {{ include "ella-mocn.chart" . }}
{{ include "ella-mocn.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/component: mocn
app.kubernetes.io/part-of: ella-networks
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "ella-mocn.headlessServiceName" -}}
{{- printf "%s-headless" (include "ella-mocn.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "ella-mocn.ranServiceName" -}}
{{- printf "%s-ran" (include "ella-mocn.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "ella-mocn.networkAttachmentName" -}}
{{- default (printf "%s-ran" (include "ella-mocn.fullname" .)) .Values.ran.networkAttachment.name }}
{{- end }}

{{- define "ella-mocn.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "ella-mocn.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{- define "ella-mocn.openshift" -}}
{{- if .Capabilities.APIVersions.Has "security.openshift.io/v1/SecurityContextConstraints" }}true{{ end }}
{{- end }}

{{- define "ella-mocn.openshiftSCC" -}}
{{- $mode := toString .Values.openshift.securityContextConstraints.create }}
{{- if or (eq $mode "true") (and (eq $mode "auto") (include "ella-mocn.openshift" .)) }}true{{ end }}
{{- end }}

{{- define "ella-mocn.assignedIDs" -}}
{{- if and (include "ella-mocn.openshift" .) (not (include "ella-mocn.openshiftSCC" .)) }}true{{ end }}
{{- end }}

{{- define "ella-mocn.image" -}}
{{- $tag := printf "%s%s" (default .Chart.AppVersion .Values.image.tag) .Values.image.tagSuffix }}
{{- if .Values.image.digest }}
{{- printf "%s@%s" .Values.image.repository .Values.image.digest }}
{{- else }}
{{- printf "%s:%s" .Values.image.repository $tag }}
{{- end }}
{{- end }}

{{- define "ella-mocn.encryptionSecret" -}}
{{- if not ((.Values.config.encryption | default dict).key) }}
{{- default (printf "%s-encryption" (include "ella-mocn.fullname" .)) .Values.encryption.secretName }}
{{- end }}
{{- end }}

{{- define "ella-mocn.validate" -}}
{{- $configured := (.Values.config.encryption | default dict) }}
{{- if and .Values.encryption.secretName $configured.key }}
{{- fail "encryption.secretName and config.encryption.key both set the encryption key: keep one" }}
{{- end }}
{{- if and .Values.encryption.previousSecretName (eq .Values.encryption.previousSecretName (include "ella-mocn.encryptionSecret" .)) }}
{{- fail "encryption.previousSecretName must name another Secret than the encryption key's" }}
{{- end }}
{{- if and .Values.encryption.previousSecretName $configured.previous_key }}
{{- fail "encryption.previousSecretName and config.encryption.previous_key both set the previous encryption key: keep one" }}
{{- end }}
{{- end }}

{{- define "ella-mocn.ranIP" -}}
{{- regexReplaceAll "/.*$" .Values.ran.address "" }}
{{- end }}

{{- define "ella-mocn.config" -}}
{{- $ran := dict "signalling" (dict "address" (default "0.0.0.0" (include "ella-mocn.ranIP" .)) "s1_port" 36412 "ng_port" 38412) }}
{{- if .Values.userPlane.enabled }}
{{- $_ := set $ran "user_plane" (dict "enabled" true "address" (include "ella-mocn.ranIP" .)) }}
{{- end }}
{{- $base := dict
  "db" (dict "path" "/data/mocn.db")
  "api" (dict "address" "0.0.0.0" "port" 5030)
  "ran" $ran
}}
{{- $encryption := dict }}
{{- if include "ella-mocn.encryptionSecret" . }}
{{- $_ := set $encryption "key" (dict "type" "file" "file" (dict "path" "/secrets/encryption/key")) }}
{{- end }}
{{- if .Values.encryption.previousSecretName }}
{{- $_ := set $encryption "previous_key" (dict "type" "file" "file" (dict "path" "/secrets/encryption-previous/key")) }}
{{- end }}
{{- if $encryption }}
{{- $_ := set $base "encryption" $encryption }}
{{- end }}
{{- if .Values.api.tls.secretName }}
{{- $_ := set $base.api "tls" (dict "cert" "/tls/api/tls.crt" "key" "/tls/api/tls.key") }}
{{- end }}
{{- toYaml (mustMergeOverwrite $base (deepCopy .Values.config)) }}
{{- end }}

{{- define "ella-mocn.apiScheme" -}}
{{- if .Values.api.tls.secretName }}HTTPS{{ else }}HTTP{{ end }}
{{- end }}
