# Standalone image for the Sub2API front gateway. Build with this directory as
# the build context: docker build -t sub2api-gateway ./gateway
FROM golang:1.24-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gateway .

FROM alpine:3.21

RUN adduser -D -H -u 65532 gateway && mkdir -p /var/lib/sub2api-gateway/image-tasks && chown -R gateway:gateway /var/lib/sub2api-gateway
COPY --from=build /out/gateway /gateway
COPY config.example.json /etc/sub2api-gateway/config.json

USER gateway
EXPOSE 18082
ENTRYPOINT ["/gateway", "-config", "/etc/sub2api-gateway/config.json"]
