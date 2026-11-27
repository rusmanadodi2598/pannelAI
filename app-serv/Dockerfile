# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS build
WORKDIR /src
# go.mod meminta toolchain go1.26.10; paksa pakai toolchain image agar tidak
# mengunduh toolchain tambahan (direktif "go 1.26.0" sudah terpenuhi).
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/app-serv ./cmd/app-serv

FROM alpine:latest AS runtime
RUN apk add --no-cache ca-certificates \
 && addgroup -S app && adduser -S app -G app
COPY --from=build /out/app-serv /usr/local/bin/app-serv
USER app
EXPOSE 9090
ENTRYPOINT ["app-serv"]
