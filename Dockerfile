FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/evtest ./cmd/evtest

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /out/evtest /usr/local/bin/evtest
COPY examples /examples
ENTRYPOINT ["evtest"]
CMD ["--help"]
