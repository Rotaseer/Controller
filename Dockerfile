# The dashboard comes from the Rotaseer/UI repo, passed as the "ui" build context:
#   docker build --build-context ui=../UI .
# Both build stages run on the build machine; Go cross-compiles for the target.
FROM --platform=$BUILDPLATFORM node:24.22.1-alpine AS web-build
WORKDIR /src/ui
COPY --from=ui package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY --from=ui . ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.3-alpine AS app-build
RUN apk add --no-cache ca-certificates
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api/ ./api/
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY pkg/ ./pkg/
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/rotaseer ./cmd/rotaseer

FROM scratch
LABEL org.opencontainers.image.source="https://github.com/Rotaseer/Controller" \
      org.opencontainers.image.title="rotaseer" \
      org.opencontainers.image.description="Sync secrets from cloud stores into Kubernetes and see every secret in one place"
COPY --from=app-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=app-build /out/rotaseer /rotaseer
COPY --from=web-build /src/ui/dist/ /app/web/
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/rotaseer"]
