FROM node:24.22.1-alpine AS web-build
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM golang:1.27.3-alpine AS app-build
RUN apk add --no-cache ca-certificates
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/credential-rotation-readiness ./cmd/credential-rotation-readiness

FROM scratch
COPY --from=app-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=app-build /out/credential-rotation-readiness /credential-rotation-readiness
COPY --from=web-build /src/frontend/dist/ /app/web/
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/credential-rotation-readiness"]
