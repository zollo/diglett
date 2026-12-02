{{/* Names, labels and the image come from the zollo-app library chart (zollo/platform). */}}
{{- define "diglett.name" -}}{{ include "zollo-app.name" . }}{{- end }}
{{- define "diglett.fullname" -}}{{ include "zollo-app.fullname" . }}{{- end }}
{{- define "diglett.chart" -}}{{ include "zollo-app.chart" . }}{{- end }}
{{- define "diglett.labels" -}}{{ include "zollo-app.labels" . }}{{- end }}
{{/* Diglett has one component: the web server (UI + API). */}}
{{- define "diglett.componentLabels" -}}{{ include "zollo-app.componentLabels" (list . "web") }}{{- end }}
{{- define "diglett.selectorLabels" -}}{{ include "zollo-app.selectorLabels" (list . "web") }}{{- end }}
{{- define "diglett.imageTag" -}}{{ include "zollo-app.tag" . }}{{- end }}
{{- define "diglett.image" -}}{{ include "zollo-app.image" (list . .Values.image.repository) }}{{- end }}
{{/* The workload and its Service are named <fullname>-web. */}}
{{- define "diglett.webName" -}}{{ include "diglett.fullname" . }}-web{{- end }}

{{- define "diglett.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "diglett.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}
