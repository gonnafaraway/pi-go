#!/usr/bin/env bash
# Build the same distribution locally and in GitHub Actions on Linux.
set -euo pipefail

tag=${1:?usage: scripts/release.sh vX.Y.Z [new-output-directory]}
out=${2:-dist}
if [[ ! $tag =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
    echo "Expected a stable version such as v0.1.0" >&2
    exit 2
fi
mkdir -- "$out"
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT

export CGO_ENABLED=0
flags="-s -w -X github.com/gonnafaraway/pi-go/internal/version.tag=$tag"

for os in linux windows darwin; do
    for arch in amd64 arm64; do
        export GOOS="$os" GOARCH="$arch"
        name="pi-go_${tag}_${os}_${arch}"
        echo "Building $name"
        dir="$stage/$name"
        mkdir -- "$dir"
        ext=""
        if [[ $os == windows ]]; then ext=.exe; fi
        go build -mod=readonly -trimpath -buildvcs=false -ldflags "$flags" -o "$dir/pi$ext" ./cmd/pi
        cp LICENSE README.md CONTRIBUTING.md "$dir/"
        mkdir -p "$dir/examples/extensions" "$dir/docs/assets" "$dir/benchmarks" "$dir/internal/usecase/evals/testdata"
        cp examples/extensions/notes.ts "$dir/examples/extensions/"
        cp internal/usecase/evals/testdata/report.txt "$dir/internal/usecase/evals/testdata/"
        cp docs/{guide,parity-ru,port,verification}.md "$dir/docs/"
        cp docs/assets/hero.svg "$dir/docs/assets/"
        cp benchmarks/README.md benchmarks/live-results.md benchmarks/live-0.6.1.jsonl benchmarks/live-batch-0.6.1.jsonl benchmarks/*.mjs "$dir/benchmarks/"
        if [[ $os == windows ]]; then
            python3 -m zipfile -c "$out/$name.zip" "$dir"
        else
            tar -C "$stage" -czf "$out/$name.tar.gz" "$name"
        fi
        if [[ $os == linux && $arch == amd64 ]]; then
            test "$("$dir/pi" --version)" = "pi-go ${tag#v}"
            "$dir/pi" --offline --list-models > "$stage/models"
            test -s "$stage/models"
            "$dir/pi" --desktop --help | grep -q "pi --desktop"
            "$dir/pi" env --help | grep -q "pi env serve"
            "$dir/pi" evals --help 2>&1 | grep "pi evals" > /dev/null
            "$dir/pi" --offline --agent-dir "$stage/agent" --no-mcp --no-approve --provider ollama \
                --no-session -e "$dir/examples/extensions/notes.ts" -p "/note test" | grep -q "Note saved"
        fi
    done
done
(
    cd -- "$out"
    sha256sum ./*.tar.gz ./*.zip > SHA256SUMS
    sha256sum -c SHA256SUMS
)
