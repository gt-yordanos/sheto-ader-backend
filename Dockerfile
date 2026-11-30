FROM golang:1-alpine AS base
RUN apk add --no-cache ca-certificates tzdata git bash poppler-utils
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
ENV CGO_ENABLED=0

FROM base AS dev-api
CMD ["go", "run", "./cmd/api"]

FROM base AS test
CMD ["go", "test", "./..."]

FROM golang:1-alpine AS build
RUN apk add --no-cache ca-certificates tzdata git
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api
RUN go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker
RUN go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate

FROM golang:1-alpine AS migrate-builder
RUN apk add --no-cache ca-certificates git
RUN go install github.com/riverqueue/river/cmd/river@latest

FROM alpine:3.20 AS api
RUN apk add --no-cache ca-certificates tzdata poppler-utils
COPY --from=build /out/api /usr/local/bin/api
WORKDIR /app
EXPOSE 8080 9090
ENTRYPOINT ["/usr/local/bin/api"]

FROM alpine:3.20 AS worker
RUN apk add --no-cache ca-certificates tzdata poppler-utils
COPY --from=build /out/worker /usr/local/bin/worker
WORKDIR /app
ENTRYPOINT ["/usr/local/bin/worker"]

FROM alpine:3.20 AS migrate
RUN apk add --no-cache ca-certificates
COPY --from=build /out/migrate /usr/local/bin/migrate
COPY --from=migrate-builder /go/bin/river /usr/local/bin/river
COPY db/migrations /app/db/migrations
WORKDIR /app
ENTRYPOINT ["/usr/local/bin/migrate"]
