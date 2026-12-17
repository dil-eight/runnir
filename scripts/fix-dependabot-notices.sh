#!/bin/sh
# Brings the license notices up to date on Dependabot's Go module pull requests.
# A bump of a Go module changes the notices (scripts/update-notices.sh), and
# App Build fails on the pull request until the regenerated files are
# committed. This does what one would do by hand for each such pull request:
# check the branch out, run the generator, and push one commit with the files
# it wrote.
#
#   scripts/fix-dependabot-notices.sh            every open Dependabot Go pull request
#   scripts/fix-dependabot-notices.sh 91 77      only these pull requests
#   scripts/fix-dependabot-notices.sh -n         write and push nothing, only say what is out of date
#
# Needs gh (signed in), git, Go and Xcode, like update-notices.sh. Each branch
# is checked out in a temporary worktree, so the working tree here is not
# touched. The push is a plain one: if Dependabot has moved the branch since,
# it is refused and nothing is overwritten.
set -eu
cd "$(dirname "$0")/.."

dry=0
if [ "${1:-}" = "-n" ]; then
    dry=1
    shift
fi

if [ "$#" -gt 0 ]; then
    numbers="$*"
else
    numbers=$(gh pr list --state open --author 'app/dependabot' --limit 50 \
        --json number,headRefName --jq '.[] | select(.headRefName | startswith("dependabot/go_modules/")) | .number')
fi

if [ -z "$numbers" ]; then
    echo "No open Dependabot Go module pull requests."
    exit 0
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/runnir-notices.XXXXXX")
cleanup() {
    git worktree prune
    rm -rf "$work"
}
trap cleanup EXIT INT TERM

failed=0
for number in $numbers; do
    branch=$(gh pr view "$number" --json headRefName --jq .headRefName)
    case "$branch" in
        dependabot/go_modules/*) ;;
        *)
            echo "#$number: $branch is not a Dependabot Go module branch, skipped."
            continue
            ;;
    esac

    git fetch --quiet origin "$branch"
    tree="$work/pr-$number"
    git worktree add --quiet --detach "$tree" "origin/$branch"

    if (cd "$tree" && scripts/update-notices.sh -check >/dev/null 2>&1); then
        echo "#$number: the notices are up to date."
    elif [ "$dry" -eq 1 ]; then
        echo "#$number: the notices are out of date."
    else
        echo "#$number: regenerating the notices..."
        if (
            cd "$tree"
            scripts/update-notices.sh
            scripts/update-notices.sh -check
            git add core/internal/licenses/NOTICES.txt licenses/notices.json licenses/ions-NOTICES.txt
            git commit --quiet -m "Notices: regenerate for the dependency bump in #$number"
            git push --quiet origin "HEAD:$branch"
        ); then
            echo "#$number: pushed. Checks run again on the pull request."
        else
            echo "#$number: failed, nothing was changed on the branch." >&2
            failed=1
        fi
    fi

    git worktree remove --force "$tree"
done

exit "$failed"
