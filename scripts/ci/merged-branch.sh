#!/usr/bin/env bash
# Prints the source branch of the pull request a merge commit merged, read
# from its subject: "Merge pull request #N from <owner>/<branch>". Exits 1
# for any other commit, which is no release. The owner holds no "/", the
# branch may (release/x).
set -euo pipefail

subject="${1%%$'\n'*}"
if [[ "$subject" =~ ^Merge\ pull\ request\ \#[0-9]+\ from\ [^/[:space:]]+/([^[:space:]]+)$ ]]; then
  echo "${BASH_REMATCH[1]}"
else
  exit 1
fi
