#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(cat VERSION)
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
scripts/docs.sh
mkdir -p dist
archives=()
for target in linux-amd64 linux-arm64 windows-amd64; do
  export CGO_ENABLED=0 GOOS=${target%-*} GOARCH=${target#*-}
  for edition in single platform; do
    name=tg-porchlight
    if [[ $edition == platform ]]; then name=kurumi-porchlight; fi
    dir=dist/$target/$name
    if [[ -e $dir/data || -e $dir/.env ]]; then echo "请先移走运行数据 $dir" >&2; exit 1; fi
    rm -rf "$dir"
    mkdir -p "$dir"
    suffix=''
    if [[ $GOOS == windows ]]; then
      suffix=.exe
    else
      mkdir "$dir/deploy"
      cp editions/$edition/*.service "$dir/deploy/"
      if [[ $edition == single ]]; then cp editions/single/{Dockerfile,docker-compose.yml,.dockerignore} "$dir/"; fi
    fi
    echo "编译 $target/$name"
    go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$dir/$name$suffix" ./cmd/$edition
    cp LICENSE THIRD_PARTY_NOTICES.txt editions/$edition/.env.example "$dir/"
    cp docs/$edition-guide.md "$dir/README.md"
    base=$name-v$version-$target
    rm -f "dist/$base.zip"
    (cd "dist/$target"; zip -q -r -1 "../$base.zip" "$name"; tar -czf "../$base.tar.gz" "$name")
    archives+=("$base.zip" "$base.tar.gz")
  done
done
scripts/check-brand-isolation.sh
(cd dist; sha256sum "${archives[@]}" > SHA256SUMS.txt)
