# syntax=docker/dockerfile:1.7
FROM golang:1.22-alpine AS build
WORKDIR /src
RUN apk add --no-cache git
COPY go.mod go.sum* ./
RUN go mod download || true
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w" -o /out/server ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H pharmaops
WORKDIR /app
COPY --from=build /out/server /app/server
RUN mkdir -p /app/storage/uploads /app/storage/chunks /app/storage/exports /app/storage/keys \
    && chown -R pharmaops:pharmaops /app
USER pharmaops
EXPOSE 8080
ENTRYPOINT ["/app/server"]
CMD ["--config", "/app/config.yaml"]
