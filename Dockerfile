# The Node and Go stages run on the build machine's own architecture and
# cross-compile for the target, which is much faster than emulating ARM.

FROM --platform=$BUILDPLATFORM node:lts-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1-alpine AS app
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /pidrop ./cmd/pidrop

FROM gcr.io/distroless/static:nonroot
COPY --from=app /pidrop /pidrop
USER nonroot
ENV PIDROP_DATA_DIR=/data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/pidrop", "healthcheck"]
ENTRYPOINT ["/pidrop", "serve"]
