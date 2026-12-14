apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ .Release.Name }}
spec:
  replicas: 1
  strategy: {type: Recreate}
  selector:
    matchLabels: {desk-app: {{ .Release.Name }}}
  template:
    metadata:
      labels:
        desk-app: {{ .Release.Name }}
        desk-revision: {{ .Values.revision | quote }}
    spec:
      automountServiceAccountToken: false
      containers:
        - name: {{ .Chart.Name }}
          image: IMAGE
          resources:
            requests:
              cpu: {{ if eq .Values.size "small" }}100m{{ else }}500m{{ end }}
              memory: {{ if eq .Values.size "small" }}128Mi{{ else }}1Gi{{ end }}
          readinessProbe:
            tcpSocket: {port: PORT}
            periodSeconds: 5
          {{- if eq .Chart.Version "1.1.0" }}
          startupProbe:
            tcpSocket: {port: PORT}
            periodSeconds: 5
            failureThreshold: 60
          {{- end }}
          {{- if eq .Chart.Name "pihole" }}
          env:
            - name: FTLCONF_webserver_api_password
              valueFrom:
                secretKeyRef:
                  name: {{ required "Supply a password Secret" .Values.secret | quote }}
                  key: password
            - name: FTLCONF_dns_listeningMode
              value: "all"
          {{- end }}
          {{- if ne .Chart.Name "nginx" }}
          volumeMounts:
            - {name: config, mountPath: MOUNT}
      volumes:
        - name: config
          persistentVolumeClaim:
            claimName: {{ required "Supply an existing claim" .Values.claim | quote }}
          {{- end }}
---
apiVersion: v1
kind: Service
metadata:
  name: {{ .Release.Name }}
spec:
  type: {{ .Values.service | quote }}
  selector: {desk-app: {{ .Release.Name }}}
  ports:
    - {name: http, port: PORT}
    {{- if eq .Chart.Name "pihole" }}
    - {name: dns-tcp, port: 53, protocol: TCP}
    - {name: dns-udp, port: 53, protocol: UDP}
    {{- end }}
