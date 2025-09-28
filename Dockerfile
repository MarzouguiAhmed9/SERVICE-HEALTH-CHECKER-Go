# syntax=docker/dockerfile:1

############################
# Build stage
FROM golang:1.22-alpine AS build
WORKDIR /src
RUN apk add --no-cache git ca-certificates
COPY go.mod .
COPY go.sum . 2>/dev/null || true
RUN go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_TIME
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-s -w -X 'main.version=${VERSION}' -X 'main.commit=${COMMIT}' -X 'main.buildTime=${BUILD_TIME}'" -o /out/service-health-checker ./cmd/lightmon

############################
# Final stage (distroless)
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/service-health-checker /app/lightmon
USER nonroot
EXPOSE 8080
ENTRYPOINT ["/app/lightmon"]

