FROM golang:1.27 AS builder

ARG VERSION=latest

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -ldflags "-s -w -X $(go list -m)/internal/version.Version=${VERSION}" -o main ./cmd/scraper

# ------------------------------------------

FROM gcr.io/distroless/static-debian12

WORKDIR /app
COPY --from=builder /app/main .
ENTRYPOINT ["./main"]
