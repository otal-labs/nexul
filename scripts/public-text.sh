#!/usr/bin/env bash
# Fails when a change would publish what this public repository must never hold: credit to an AI tool in commit or
# pull request text, a real home folder or a price in an added line, or a tracked node_modules file.
#   scripts/public-text.sh   checks $CI_BASE..HEAD (default origin/master), and $PR_TITLE and $PR_BODY when set
# PUBLIC_TEXT_EXTRA adds a regex of words this file must not spell itself, such as a live host name.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
base=${CI_BASE:-origin/master}
# The made-up owners tests give a home folder, and CI's own; any other /home/<name> may be a real person's.
home='(?<![\w./-])/home/(?!(alice|bob|carol|dev|me|box|sam|user|runner)\b)[a-z]'
price='[€£]\s?[0-9]|\$\s?[0-9]+([.,][0-9]{2}\b|\s*(per |a month|/\s?(mo|month|yr|year|seat|user)\b))|\b[0-9]+(\.[0-9]{2})?\s?(USD|EUR|GBP)\b'
# An AI tool's name is also a provider name in code, so the names are checked in commit and pull request text only.
credit='^\s*co-authored-by:(?!.*\[bot\])|\b(anthropic|claude)\b|generated (with|by) .{0,30}\b(ai|gpt|copilot|gemini|codex|cursor)\b|🤖'
text="$home|$price${PUBLIC_TEXT_EXTRA:+|$PUBLIC_TEXT_EXTRA}"
rc=0
git rev-parse -q --verify "$base^{commit}" >/dev/null || { echo "FAIL base $base is not here: fetch it (actions/checkout fetch-depth: 0)"; exit 1; }
# grep exits 2 on a pattern that does not compile, which the checks below would read as no hits.
echo | grep -iP "$credit|$text" >/dev/null; [ $? -le 1 ] || { echo "FAIL a pattern does not compile: check PUBLIC_TEXT_EXTRA"; exit 1; }

hits=$(git log --format=%B "$base..HEAD" | grep -inP "$credit|$text")
[ -z "$hits" ] || { printf '%s\n' "$hits"; echo "FAIL commit messages: no AI credit, home folder or price; reword with git rebase -i or amend"; rc=1; }

hits=$(printf '%s\n%s\n' "${PR_TITLE:-}" "${PR_BODY:-}" | grep -inP "$credit|$text")
[ -z "$hits" ] || { printf '%s\n' "$hits"; echo "FAIL pull request title or body: no AI credit, home folder or price; edit it and rerun the job"; rc=1; }

# Added lines only, each as path:text: a file's older lines were checked when they landed.
hits=$(git diff -U0 --no-color --no-ext-diff "$base...HEAD" |
  awk '/^\+\+\+ /{f=substr($0,7); next} /^\+/{print f ":" substr($0,2)}' | grep -iP "$text")
[ -z "$hits" ] || { printf '%s\n' "$hits"; echo "FAIL added lines: use a made-up owner (/home/alice, example.com) and write prices as \"by contact\""; rc=1; }

hits=$(git ls-files | grep -E '(^|/)node_modules/')
[ -z "$hits" ] || { printf '%s\n' "$hits"; echo "FAIL tracked dependencies: git rm --cached them; .gitignore covers node_modules/"; rc=1; }

exit $rc
