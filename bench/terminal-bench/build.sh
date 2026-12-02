#!/bin/sh
# Build the linux binaries a Terminal-Bench task container runs, from this
# checkout, the way the release builds them (.goreleaser.yml): CGO off,
# -trimpath, the same ldflags. Both architectures are built because the task
# images are amd64 today and the adapter picks by `uname -m` inside the
# container, so an arm64 image needs no second build.
#
#   bench/terminal-bench/build.sh            # into .cache/terminal-bench/bin
#   SHHH_BENCH_BIN=/some/dir bench/terminal-bench/build.sh
#
# The output directory is gitignored (.cache/). The version stamp is the one
# `make build` uses, so `shhh --version` inside the container names the
# commit the run measured.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
out=${SHHH_BENCH_BIN:-$root/.cache/terminal-bench/bin}
cd "$root"
version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
ldflags="-s -w -X github.com/rfizzle/shhh/internal/cli.version=$version -X github.com/rfizzle/shhh/internal/cli.sandboxImage=${SHHH_SANDBOX_IMAGE:-}"

mkdir -p "$out"
for arch in amd64 arm64; do
	CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$ldflags" -o "$out/shhh-linux-$arch" ./cmd/shhh
	echo "built $out/shhh-linux-$arch ($version)"
done
