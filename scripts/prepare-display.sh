#!/usr/bin/env bash
set -euo pipefail

project="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
package="$project/pcat2-display-mini"
source_dir="${1:?Specify the source directory}"
revision="$(sed -n 's/^PKG_SOURCE_VERSION:=//p' "$package/Makefile")"
[[ $revision =~ ^[0-9a-f]{40}$ ]]
mkdir -p "$source_dir"

if [[ ! -f $source_dir/go.mod ]]; then
  source_archive="$(mktemp)"
  trap 'rm -f "$source_archive"' EXIT
  curl -fsSL --retry 4 --retry-all-errors \
    "https://codeload.github.com/photonicat/photonicat2_mini_display/tar.gz/$revision" \
    -o "$source_archive"
  tar -xzf "$source_archive" -C "$source_dir" --strip-components=1
fi
for patchfile in "$package"/patches/*.patch; do
  patch --batch --forward -p1 -d "$source_dir" -i "$patchfile"
done
cp "$package"/files/*.go "$source_dir/"
