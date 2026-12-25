FROM golang:1.25.6-alpine AS builder
WORKDIR /src
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY shared ./shared
COPY server ./server
RUN go build -trimpath -ldflags="-s -w" -o /relay ./server/cmd/server

FROM alpine:3.23
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 visor && mkdir /data && chown visor /data
COPY --from=builder /relay /usr/local/bin/relay
COPY deploy/entrypoint.sh /entrypoint.sh
USER visor
WORKDIR /
EXPOSE 8090
ENTRYPOINT ["sh", "/entrypoint.sh"]
