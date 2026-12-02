#!/usr/bin/env bash
set -euo pipefail

commit=$1
tags=$(git tag --list 'v0.0.*' --sort=-version:refname)
patch=0

while IFS= read -r tag; do
  if [[ ! "$tag" =~ ^v0\.0\.([1-9][0-9]{0,2})$ ]]; then
    continue
  fi
  patch=${BASH_REMATCH[1]}
  tagged_commit=$(git rev-parse "refs/tags/$tag^{commit}")
  if [[ "$tagged_commit" == "$commit" ]]; then
    printf '%s\n' "$tag"
    exit 0
  fi
  if git merge-base --is-ancestor "$commit" "$tagged_commit"; then
    exit 0
  fi
  break
done <<< "$tags"

if (( patch == 999 )); then
  printf 'Automatic releases stop at v0.0.999. A higher version requires maintainer approval.\n' >&2
  exit 1
fi

printf 'v0.0.%d\n' "$((patch + 1))"
