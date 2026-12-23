# ---- Build stage -----------------------------------------------------------
# Runs on the builder's own platform and cross-compiles (GOARCH below): compiling under
# QEMU emulation took minutes.
FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build

WORKDIR /src

# Cache dependencies first for faster incremental builds.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Version injected at build time: APP_VERSION is the platform images workflow's build
# arg; VERSION (make docker) is the fallback.
ARG VERSION=dev
ARG APP_VERSION
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags "-s -w -X main.version=${APP_VERSION:-$VERSION}" \
    -o /out/diglett .

# ---- Runtime stage ---------------------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot

LABEL org.opencontainers.image.title="Diglett" \
      org.opencontainers.image.description="Free, open-source web DNS lookup tool and API" \
      org.opencontainers.image.source="https://github.com/zollo/diglett" \
      org.opencontainers.image.licenses="MIT"

COPY --from=build /out/diglett /usr/local/bin/diglett

# The web UI and all assets are embedded in the binary, so no extra files are
# needed at runtime. Runs as the distroless nonroot user (uid 65532).
USER nonroot:nonroot
EXPOSE 8080

# Configuration is via environment variables (DIGLETT_*) or a mounted config
# file referenced by DIGLETT_CONFIG.
ENV DIGLETT_HOST=0.0.0.0 \
    DIGLETT_PORT=8080

ENTRYPOINT ["/usr/local/bin/diglett"]
