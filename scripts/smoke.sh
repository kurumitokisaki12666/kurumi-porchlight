#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../dist"
sha256sum -c SHA256SUMS.txt
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
while read -r hash file; do
  [[ $file == *.zip ]] || continue
  name=${file%%-v*}
  unzip -q "$file" -d "$tmp/$file"
  mkdir -p "$tmp/$file/tar"
  tar xzf "${file%.zip}.tar.gz" -C "$tmp/$file/tar"
  diff -r "$tmp/$file/$name" "$tmp/$file/tar/$name"
  if [[ $file == *linux-amd64* ]]; then
    (cd "$tmp/$file/$name"
     expected=BOT_TOKEN
     if [[ $name == kurumi* ]]; then expected=PLATFORM_SECRET; fi
     code=0
     env -i "./$name" >log 2>&1 || code=$?
     test "$code" = 2 && grep -q "$expected" log || exit 1
     test ! -e data)
  fi
done < SHA256SUMS.txt
