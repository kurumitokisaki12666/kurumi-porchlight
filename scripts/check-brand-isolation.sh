#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")/.."
shopt -s nullglob
files=(cmd/single internal/{core,tg,store,antispam} editions/single docs/single-guide.md dist/*/tg-porchlight)
if LC_ALL=C grep -rainoE '狂三|刻刻帝|kurumi|分身|多租户|PLATFORM_SECRET' "${files[@]}"; then
  exit 1
else
  [[ $? == 1 ]] || exit 1
fi
for dir in dist/*/kurumi-porchlight; do
  suffix=''
  if [[ "$dir" == *windows* ]]; then suffix=.exe; else test -s "$dir/deploy/porchlight-platform.service"; fi
  test -s "$dir/kurumi-porchlight$suffix"
done
echo '品牌与发布结构检查通过'
