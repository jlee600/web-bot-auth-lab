FROM golang:1.25-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY gateway ./gateway
COPY internal ./internal
RUN CGO_ENABLED=0 go build -o /out/gateway ./cmd/gateway && CGO_ENABLED=0 go build -o /out/lab ./cmd/lab
FROM debian:bookworm-slim
COPY --from=build /out/ /usr/local/bin/
USER 65534:65534
ENTRYPOINT ["lab"]
