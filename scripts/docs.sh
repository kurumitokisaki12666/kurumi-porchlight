#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")/.."
for kind in single platform; do
  src=docs/templates/$kind.md
  dest=docs/$kind-guide.md
  test "$(grep -Fxc '<!-- INCLUDE:../shared/bot-usage.md -->' "$src")" = 1
  generate() {
    sed '/^<!-- INCLUDE:..\/shared\/bot-usage.md -->$/{
      r docs/shared/bot-usage.md
      d
    }' "$src"
  }
  if [[ ${1:-} == --check ]]; then generate | diff -u "$dest" -; else generate > "$dest"; fi
done
