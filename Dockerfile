ARG NODE_VERSION=24.15.0
ARG GO_VERSION=1.27.5

FROM node:${NODE_VERSION}-alpine AS web
ARG NPM_REGISTRY=https://registry.npmjs.org
ENV COREPACK_NPM_REGISTRY=${NPM_REGISTRY} \
    npm_config_registry=${NPM_REGISTRY}
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
COPY web/project.inlang ./project.inlang
COPY web/ ./
RUN pnpm install --frozen-lockfile --registry="${NPM_REGISTRY}" && pnpm build

FROM golang:${GO_VERSION}-alpine AS build
ARG COMMIT
ARG COMMIT_DATE
ARG DIRTY
ARG RELEASE
ARG GOPROXY=https://proxy.golang.org,direct
ARG GOSUMDB=sum.golang.org
ENV GOPROXY=${GOPROXY} \
    GOSUMDB=${GOSUMDB}
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    for attempt in 1 2 3 4 5; do \
      if go mod download; then exit 0; fi; \
      echo "go mod download failed (attempt ${attempt}/5); retrying in 3s..." >&2; \
      sleep 3; \
    done; \
    echo "go mod download failed after 5 attempts" >&2; \
    exit 1
COPY . .
COPY --from=web /src/web/build ./web/build
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go run ./internal/buildinfo/cmd/checkstamp \
      -commit "${COMMIT}" -date "${COMMIT_DATE}" -dirty "${DIRTY}" -release "${RELEASE}" \
    && CGO_ENABLED=0 go build -trimpath -buildvcs=false \
      -ldflags="-s -w -X pandalibrary/internal/buildinfo.stampCommit=${COMMIT} -X pandalibrary/internal/buildinfo.stampCommitDate=${COMMIT_DATE} -X pandalibrary/internal/buildinfo.stampDirty=${DIRTY} -X pandalibrary/internal/buildinfo.stampRelease=${RELEASE}" \
      -o /out/pandalibrary ./cmd/pandalibrary \
    && mkdir -p /out/data \
    && chown 65532:65532 /out/data

FROM alpine:3.22 AS certificates
RUN apk add --no-cache ca-certificates

FROM scratch
COPY --from=build /out/pandalibrary /pandalibrary
COPY --from=build --chown=65532:65532 /out/data /data
COPY --from=certificates /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
USER 65532:65532
VOLUME ["/data"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 CMD ["/pandalibrary", "healthcheck"]
ENTRYPOINT ["/pandalibrary"]
