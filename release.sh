#!/bin/sh
set -eu
go test ./...
go vet ./...
mkdir -p dist
for target in linux-amd64 linux-arm64 android-arm64 windows-amd64; do
  ext=
  if [ "$target" = windows-amd64 ]; then ext=.exe; fi
  GOOS=${target%-*} GOARCH=${target#*-} CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "dist/aria2-web-$target$ext" .
done
cd dist
sha256sum aria2-web-* > SHA256SUMS
