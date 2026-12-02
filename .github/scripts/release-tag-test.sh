#!/usr/bin/env bash
set -euo pipefail

selector="$PWD/.github/scripts/release-tag.sh"
mkdir -p .work
repo=$(mktemp -d "$PWD/.work/release-tag.XXXXXX")
trap 'rm -r -- "$repo"' EXIT

git init --quiet "$repo"
cd "$repo"
git -c user.name=CI -c user.email=ci@example.invalid commit --quiet --allow-empty -m initial
initial=$(git rev-parse HEAD)
git -c user.name=CI -c user.email=ci@example.invalid commit --quiet --allow-empty -m current
current=$(git rev-parse HEAD)

expect_tag() {
  local expected=$1
  local commit=$2
  local actual
  actual=$(bash "$selector" "$commit")
  if [[ "$actual" != "$expected" ]]; then
    printf 'Expected tag "%s", got "%s"\n' "$expected" "$actual" >&2
    exit 1
  fi
}

expect_tag v0.0.1 "$current"
git tag v0.0.9 "$initial"
git tag v0.0.10 "$initial"
git tag v0.0.99-rc.1 "$initial"
git tag v1.0.0 "$initial"
expect_tag v0.0.11 "$current"
git tag v0.0.998 "$initial"
expect_tag v0.0.999 "$current"
git -c user.name=CI -c user.email=ci@example.invalid tag -a v0.0.999 "$current" -m release
expect_tag v0.0.999 "$current"
expect_tag '' "$initial"
git -c user.name=CI -c user.email=ci@example.invalid commit --quiet --allow-empty -m next

if output=$(bash "$selector" "$(git rev-parse HEAD)" 2>&1) || [[ "$output" != *'v0.0.999'* ]]; then
  printf 'Expected a version limit error, got "%s"\n' "$output" >&2
  exit 1
fi
