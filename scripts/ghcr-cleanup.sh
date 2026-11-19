#!/usr/bin/env bash
# Deletes GHCR image versions that ci.yml's ops job pushed for PR commits that
# never reached main (H3 cleanup policy). Run by .github/workflows/ghcr-cleanup.yml
# from a full clone with origin/main fetched; needs `gh` authenticated with a
# token that may delete the packages' versions.
#
# A version is deleted only when ALL of these hold:
#   - it has tags, and every tag is a full 40-character commit sha;
#   - it is older than KEEP_DAYS (default 14);
#   - none of its shas is on main's first-parent history (every commit that
#     landed on main stays deployable for rollback; heads pushed while a PR was
#     iterated are second parents of a merge and may go) or the head of an
#     open PR.
# Untagged versions are always kept: they include the platform manifests and
# attestations behind tagged multi-platform images, and deleting those would
# break the tagged image.
#
#   scripts/ghcr-cleanup.sh <owner> [--delete]     (default: dry run)
set -euo pipefail

[ $# -ge 1 ] || { echo "usage: $0 <owner> [--delete]" >&2; exit 2; }
OWNER=$1
DELETE=${2:-}
KEEP_DAYS=${KEEP_DAYS:-14}
PACKAGES=${PACKAGES:-"kourassa-api kourassa-web"}

git rev-parse --verify --quiet origin/main >/dev/null || { echo "origin/main is not fetched" >&2; exit 1; }

case "$(gh api "/users/$OWNER" --jq .type)" in
  Organization) base="/orgs/$OWNER" ;;
  *) base="/users/$OWNER" ;;
esac

cutoff=$(date -u -d "-$KEEP_DAYS days" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null ||
  date -u -v-"$KEEP_DAYS"d +%Y-%m-%dT%H:%M:%SZ) # GNU, then BSD/macOS
# PR_TOKEN (the job's own token) can list PRs; a packages-only GH_TOKEN can't.
open_heads=$(GH_TOKEN=${PR_TOKEN:-${GH_TOKEN:-}} gh pr list --state open --limit 200 --json headRefOid --jq '.[].headRefOid')
main_shas=$(git rev-list --first-parent origin/main)

# 0 when the sha must be kept.
keep_sha() {
  local sha=$1
  grep -qx "$sha" <<<"$main_shas" || grep -qx "$sha" <<<"$open_heads"
}

deleted=0 kept=0
for pkg in $PACKAGES; do
  # Listed first, so a failed call stops the script (set -e).
  versions=$(gh api --paginate "$base/packages/container/$pkg/versions" \
    --jq '.[] | [.id, .created_at, (.metadata.container.tags | join(","))] | @tsv')
  while IFS=$'\t' read -r id created tags; do
    [ -n "$id" ] || continue
    reason=
    if [ -z "$tags" ]; then
      reason=untagged
    elif [[ "$created" > "$cutoff" ]]; then
      reason="younger than $KEEP_DAYS days"
    else
      for tag in ${tags//,/ }; do
        if ! [[ "$tag" =~ ^[0-9a-f]{40}$ ]]; then reason="tag $tag"; break; fi
        if keep_sha "$tag"; then reason="on main or an open PR"; break; fi
      done
    fi
    if [ -n "$reason" ]; then
      kept=$((kept + 1))
      continue
    fi
    if [ "$DELETE" = --delete ]; then
      echo "delete $pkg:$tags (version $id, $created)"
      gh api -X DELETE "$base/packages/container/$pkg/versions/$id" >/dev/null
    else
      echo "would delete $pkg:$tags (version $id, $created)"
    fi
    deleted=$((deleted + 1))
  done <<<"$versions"
done

if [ "$DELETE" = --delete ]; then
  echo "deleted $deleted, kept $kept"
else
  echo "dry run: would delete $deleted, keep $kept"
fi
