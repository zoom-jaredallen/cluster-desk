package app

import (
	"strings"
	"testing"
)

func TestApplicationPreview(t *testing.T) {
	raw := []byte(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: jellyfin
  labels:
    private: sensitive
spec:
  replicas: 1
  template:
    spec:
      containers:
      - name: web
        env:
        - name: token
          value: sensitive
---
apiVersion: v1
kind: Service
metadata:
  name: jellyfin
spec:
  type: ClusterIP
  ports:
  - port: 8096
    targetPort: sensitive
`)
	preview := applicationPreview(raw)
	if strings.Contains(preview, "sensitive") || !strings.Contains(preview, "replicas: 1") || !strings.Contains(preview, "port: 8096") {
		t.Fatal(preview)
	}
	if applicationPreview(append(raw, []byte("---\nkind: Secret\n")...)) != "" {
		t.Fatal("unsupported resource")
	}
}
