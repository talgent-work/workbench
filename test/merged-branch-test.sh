#!/usr/bin/env bash
# Auto Tag releases a push to master whose commit merged a pull request, and
# takes the source branch from that merge commit's subject; the bump then
# follows only the branch prefix (scripts/ci/next-version.sh).
set -euo pipefail

root_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
branch() { bash "$root_dir/scripts/ci/merged-branch.sh" "$1"; }
expect() {
  local got
  got=$(branch "$1") || { echo "$1: expected $2, got no branch" >&2; exit 1; }
  [ "$got" = "$2" ] || { echo "$1: expected $2, got $got" >&2; exit 1; }
}
refuse() {
  if got=$(branch "$1"); then echo "$1: expected no release, got $got" >&2; exit 1; fi
}

expect 'Merge pull request #12 from talgent-work/release/go-jimu-v1' release/go-jimu-v1
expect 'Merge pull request #7 from someone/hotfix/release-only-own-merges' hotfix/release-only-own-merges
expect $'Merge pull request #3 from org/fix-x\n\nfix: a title that says release/ anywhere' fix-x
refuse 'feat: a squash merge (#5)'
refuse 'Merge branch '\''master'\'' into fix/x'
refuse 'docs: a direct push'
echo "merged-branch: ok"
