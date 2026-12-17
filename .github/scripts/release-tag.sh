#!/usr/bin/env bash
# Picks the date tag (vYYYY.MM.DD, then .1, .2, ...) under which a commit is
# published, and reserves it on origin before anything is built.
#
# The tag is the reservation: a later attempt for the same commit finds it and
# resumes, and no other commit can take it. Writes "tag" and "latest" to
# GITHUB_OUTPUT, or nothing when the commit is already released.
set -euo pipefail

commit="${GITHUB_SHA:?}"

# "<tag> <commit>" for every date tag on origin, oldest version first.
date_tags() {
  local refs
  refs="$(git ls-remote --tags origin)"
  awk '
    { name = substr($2, 11)
      if (sub(/\^\{\}$/, "", name)) peeled[name] = $1; else direct[name] = $1 }
    END { for (name in direct) print name, (name in peeled ? peeled[name] : direct[name]) }
  ' <<<"$refs" |
    { grep -E '^v[0-9]{4}\.[0-9]{2}\.[0-9]{2}(\.[0-9]+)? ' || true; } |
    sort -t. -k1,1 -k2,2n -k3,3n -k4,4n
}

# True when the tag has a published release. Any answer other than "yes" or
# "no such release" stops the job, so an API failure is never read as "no".
released() {
  local answer
  if ! answer="$(gh release view "$1" --json isDraft --jq .isDraft 2>&1)"; then
    [ "$answer" = "release not found" ] && return 1
    echo "Could not look up release $1: $answer" >&2
    exit 1
  fi
  [ "$answer" = false ] && return 0
  echo "Release $1 is a draft; publish or delete it, then run the job again." >&2
  exit 1
}

tag=""
for _ in 1 2 3 4 5; do
  tags="$(date_tags)"

  # A rerun keeps the tag the commit already has, whatever today's date is.
  mine="$(awk -v commit="$commit" '$2 == commit { print $1 }' <<<"$tags")"
  if [ -n "$mine" ]; then
    for existing in $mine; do
      if released "$existing"; then
        echo "Commit already released as $existing."
        exit 0
      fi
    done
    tag="${mine%%$'\n'*}"
    echo "Resuming the publication of $tag."
    break
  fi

  day="v$(TZ=America/Sao_Paulo date +%Y.%m.%d)"
  # The day's highest suffix, counting the bare date as 0; gaps are not reused.
  last="$(awk -v day="$day" '
    $1 == day { print 0 }
    index($1, day ".") == 1 { print substr($1, length(day) + 2) }
  ' <<<"$tags" | sort -n | tail -1)"
  candidate="$day${last:+.$((10#$last + 1))}"

  # Rejected if another commit took the name in the meantime: recompute.
  if git push origin "$commit:refs/tags/$candidate"; then
    tag="$candidate"
    break
  fi
done

if [ -z "$tag" ]; then
  echo "Could not reserve a tag." >&2
  exit 1
fi

# Resuming an old publication must not take "Latest" from a newer release.
latest=true
for newer in $(awk -v tag="$tag" 'seen { print $1 } $1 == tag { seen = 1 }' <<<"$tags"); do
  if released "$newer"; then
    latest=false
  fi
done

printf 'tag=%s\nlatest=%s\n' "$tag" "$latest" >>"${GITHUB_OUTPUT:?}"
