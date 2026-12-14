{{/*
By default the Service name is the bare chart name ("catalog"), not a
release-prefixed one, so other services can reach it at a stable DNS name.
Set fullnameOverride to change it.
*/}}

{{- define "catalog.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "catalog.fullname" -}}
{{- default (include "catalog.name" .) .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "catalog.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/* Labels on every resource. */}}
{{- define "catalog.labels" -}}
helm.sh/chart: {{ include "catalog.chart" . }}
{{ include "catalog.selectorLabels" . }}
app.kubernetes.io/version: {{ .Values.image.tag | trunc 63 | quote }}
app.kubernetes.io/part-of: sank
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{/* Labels the Service uses to find the pods. Never change them on a live release. */}}
{{- define "catalog.selectorLabels" -}}
app.kubernetes.io/name: {{ include "catalog.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}


{{/*
The database pod gets its own name label ("catalog-db"), so the catalog
Service and Deployment selectors never match it.
*/}}
{{- define "catalog.dbFullname" -}}
{{- printf "%s-db" (include "catalog.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "catalog.dbLabels" -}}
helm.sh/chart: {{ include "catalog.chart" . }}
{{ include "catalog.dbSelectorLabels" . }}
app.kubernetes.io/component: database
app.kubernetes.io/part-of: sank
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "catalog.dbSelectorLabels" -}}
app.kubernetes.io/name: {{ include "catalog.dbFullname" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{/* The Secret with DATABASE_URL: the chart's own, or one made by hand for an outside database. */}}
{{- define "catalog.dbSecretName" -}}
{{- if .Values.postgresql.enabled -}}
{{ include "catalog.dbFullname" . }}
{{- else -}}
{{ required "set database.existingSecret when postgresql.enabled is false" .Values.database.existingSecret }}
{{- end -}}
{{- end -}}

{{/* Env vars for the API container and the migrate initContainer. */}}
{{- define "catalog.env" -}}
- name: PORT
  value: {{ .Values.port | quote }}
{{- range $name, $value := merge (dict) .Values.config .Values.peers }}
- name: {{ $name }}
  value: {{ $value | quote }}
{{- end }}
- name: DATABASE_URL
  valueFrom:
    secretKeyRef:
      name: {{ include "catalog.dbSecretName" . }}
      key: DATABASE_URL
{{- end -}}
