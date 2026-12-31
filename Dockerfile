# syntax=docker/dockerfile:1

# Build stages run on the builder's native platform and cross-compile,
# so multi-arch images don't need emulation.
FROM --platform=$BUILDPLATFORM node:24-alpine AS web
RUN corepack enable
# The app takes @kipit-labs/accounts from web/accounts (file:../accounts): built first.
WORKDIR /src/web/accounts
COPY web/accounts/package.json web/accounts/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/accounts/ ./
RUN pnpm build
WORKDIR /src/web/app
COPY web/app/package.json web/app/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/app/ ./
# vite.config.ts puts it in the sidebar.
COPY VERSION /src/
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS api
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
# go.mod replaces the client module with ./client (the server uses its JSON types) and the accounts module with
# ./accounts (the server's account rules).
COPY client/go.mod client/go.sum client/
COPY accounts/go.mod accounts/go.sum accounts/
RUN go mod download
COPY client/ client/
COPY accounts/ accounts/
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/app/embed.go web/app/dist.go web/app/
COPY --from=web /src/web/app/dist web/app/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags="-s -w -X main.version=$VERSION" -o /out/kipitid ./cmd/kipitid
# distroless has no shell to create the data dir with the right owner.
RUN mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=api /out/kipitid /kipitid
COPY --from=api --chown=65532:65532 /out/data /data
ENV KIPITID_DATA_DIR=/data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/kipitid"]
