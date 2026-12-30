# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM node:24-alpine@sha256:da569d43a16b0fb87cfd57abdbf55e8bf7175a19683ebca4328bbddb68061a4c AS frontend
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
COPY internal/app/appearance-presets.json /src/internal/app/appearance-presets.json
RUN npm test && npm run build:ui

FROM --platform=$BUILDPLATFORM golang:1.26-alpine@sha256:ecb67f987aa1a57794c91d19ade7ae0209f2f0f5496aaef9e6ae85ddf92d02ab AS build
WORKDIR /src
COPY . .
COPY --from=frontend /src/web/dist ./web/dist
RUN sh web/scripts/ssh-worker.sh
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /clusterdesk ./cmd/clusterdesk

FROM build AS test
RUN apk add --no-cache build-base git python3
RUN go test -race ./...
RUN cd integrations/mcp && go test -race ./...

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /clusterdesk /clusterdesk
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/clusterdesk"]
CMD ["-mode=cluster", "-listen=:8080"]
