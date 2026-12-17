FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=0.1.0-dev
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /factory ./cmd/factory

FROM alpine:3.22
RUN apk add --no-cache ca-certificates git && mkdir -p /var/lib/factory/products && chown -R 65532:65532 /var/lib/factory
COPY --from=build /factory /usr/local/bin/factory
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/factory"]
