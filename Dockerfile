FROM golang:1.24-bookworm

RUN apt-get update && apt-get install -y --no-install-recommends \
        protobuf-compiler \
        nsis \
    && rm -rf /var/lib/apt/lists/*

RUN go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.5 \
    && go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1 \
    && go install github.com/akavel/rsrc@v0.10.2

ENV GOCACHE=/tmp/go-build \
    GOMODCACHE=/tmp/go-mod \
    HOME=/tmp

WORKDIR /src
