# syntax=docker/dockerfile:1

# Build stages run on the build host's platform; only the Go binary is
# cross-compiled for the target, so multi-arch builds need no emulation.
FROM --platform=$BUILDPLATFORM node:26-alpine AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
COPY frontend/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=frontend /src/frontend/dist ./frontend/dist
ARG TARGETOS TARGETARCH
ARG VERSION=
ARG COMMIT=unknown
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X go-unit-mangement/internal/version.Version=${VERSION} -X go-unit-mangement/internal/version.Commit=${COMMIT}" -o /server .
# Keys directory owned by nonroot (distroless has no shell to create it later);
# a fresh volume mounted at /data takes over its owner.
RUN mkdir -p /out/data/keys

FROM gcr.io/distroless/static-debian13:nonroot
LABEL org.opencontainers.image.source="https://github.com/Nils-witt/TMD-Units"
COPY --from=backend /server /server
COPY --from=backend --chown=nonroot:nonroot /out/data /data
EXPOSE 8080
USER nonroot:nonroot
# The image has no shell or curl, so the binary probes /api/health itself.
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --retries=3 \
    CMD ["/server", "healthcheck"]
ENTRYPOINT ["/server"]
