# syntax=docker/dockerfile:1
#
# One image, three processes, picked by NOTULEN_PROCESS: api (default),
# worker or migrate. Build context is apps/api.

# Built natively on the build host, cross-compiled to the target (prod is arm64).
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder
WORKDIR /src
RUN apk add --no-cache git ca-certificates tzdata
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
ARG REVISION=unknown
ENV CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH}
RUN go build -trimpath \
    -ldflags "-s -w -X github.com/kugie-app/notulen/apps/api/internal/buildinfo.Version=${VERSION} -X github.com/kugie-app/notulen/apps/api/internal/buildinfo.Revision=${REVISION}" \
    -o /out/notulen ./cmd/notulen

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata wget postgresql16-client && \
    addgroup -S app && adduser -S app -G app
COPY --from=builder /out/notulen /usr/local/bin/notulen
USER app
EXPOSE 8080
ENV NOTULEN_PROCESS=api TZ=Asia/Jakarta
HEALTHCHECK --interval=30s --timeout=3s --start-period=20s \
    CMD sh -c '[ "$NOTULEN_PROCESS" != "api" ] || wget -qO- http://localhost:8080/healthz >/dev/null' || exit 1
ENTRYPOINT ["notulen"]
