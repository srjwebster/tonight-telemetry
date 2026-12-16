#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"
IMAGE="vc-companion-build"
VERSION="${VERSION:-0.1.0}"

if [[ "${1:-}" == "--rebuild-image" ]]; then
    docker build -t "$IMAGE" -f Dockerfile .
    shift
elif ! docker image inspect "$IMAGE" >/dev/null 2>&1; then
    docker build -t "$IMAGE" -f Dockerfile .
fi

mkdir -p gen dist

docker run --rm -u "$(id -u):$(id -g)" -v "$PWD":/src -w /src "$IMAGE" bash -c "
    set -euo pipefail
    protoc -I proto \
        --go_out=gen --go_opt=paths=source_relative \
        --go-grpc_out=gen --go-grpc_opt=paths=source_relative \
        proto/sc_telemetry.proto
    go mod tidy
    go test -race ./...
    rsrc -ico internal/ui/icon.ico -o cmd/tonight-telemetry/rsrc_windows_amd64.syso
    GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags=\"-s -w -H=windowsgui -X main.version=${VERSION}\" -o dist/tonight-telemetry.exe ./cmd/tonight-telemetry
    GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags=\"-s -w -X main.version=${VERSION}\" -o dist/tonight-telemetry-linux-amd64 ./cmd/tonight-telemetry
    makensis -DAPP_VERSION=${VERSION} installer/tonight-telemetry.nsi
    (cd dist && sha256sum tonight-telemetry.exe tonight-telemetry-setup.exe tonight-telemetry-linux-amd64 > SHA256SUMS.txt)
"
