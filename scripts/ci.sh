#!/usr/bin/env bash
# The checks CI runs, the same here and in .github/workflows/ci.yml.
#   scripts/ci.sh             the jobs the changed paths need (against $CI_BASE, default origin/master), side by side
#   scripts/ci.sh go web ...  those jobs
#   scripts/ci.sh go_static   the parts of the go job, each a job of its own in the workflow: go_static lints and builds,
#                             go_repeat runs the race-excluded and the touched tests, go_tests the tests (one share with
#                             CI_GO_SHARD=1/4), and go_gate the coverage gate over every share's .ci/cover
#   scripts/ci.sh jobs        print the jobs the changed paths need
#   scripts/ci.sh passed      whether a run before the merge passed on exactly the code of $GITHUB_SHA (the workflow only)
#   scripts/ci.sh coverage    the Go tests and the coverage gate (make coverage)
#   scripts/ci.sh test        the Go tests without -race or coverage, as the merge gate runs them
#   scripts/ci.sh stress      the Go and web tests the change adds or touches, many times each, as the flake gate runs them
#   scripts/ci.sh nightly [invariants|fuzz|gremlins|web]...  the nightly parts, every one when none is named
# Every step logs to .ci/<step>.log and prints PASS or FAIL with its time; the exit status is non-zero on any FAIL.
# CI_CRAWL_PART=1/3 crawls one share of the crawl's roles and configurations, as each of the workflow's crawl jobs does.
# On a shared machine, CI_JS_TEST_ARGS adds to the JavaScript test runs (--maxWorkers=8) and CI_GO_PROCS caps the Go test processes.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
GOTOOLCHAIN="$(awk '/^toolchain /{print $2}' go.mod)"
# -trimpath keeps compiled packages free of the checkout's path, so one worktree's build cache serves the next.
export GOTOOLCHAIN GOFLAGS="-trimpath ${GOFLAGS:-}"
LOG=.ci ROOT=$PWD
mkdir -p "$LOG"

jobs_for_changes() {
  local changed
  changed=$(git diff --name-only "${CI_BASE:-origin/master}"...HEAD) || return 1
  has() { grep -qE "$1" <<<"$changed"; }
  local all='^(scripts/ci\.sh|Makefile|\.github/workflows/ci\.yml)$'
  # Go tests read these too: the MCP guide page, the install scripts' keys, the app's colours, the clients' copies of the
  # server's lists, the ADR numbers and the issue form.
  local read_by_go='^website/(src/content/docs/docs/guide/mcp-server\.md|public/install\.(sh|ps1))$|^web/src/index\.css$|^docs/adr/'
  read_by_go+='|^client-core/(permissionActions\.ts|liveTopics\.generated\.json|routePermissions\.json|readRoutes\.json)$|^\.github/ISSUE_TEMPLATE/triage_report\.yml$'
  has "$all|$read_by_go|"'^(server|runner|internal|cmd|ee)/|^[^/]*\.go$|^go\.(mod|sum)$|^sqlc\.yaml$|^\.goreleaser\.yaml$|^scripts/deadcode-allow\.txt$' && echo go
  # A job whose tests read a file of the server's runs for that file too.
  has "$all|"'^(web|client-core)/|^(knip\.jsonc|package\.json)$|^internal/(tickets/intake_widget\.js|workspace/model\.go)$' && echo web
  has "$all|"'^desktop/' && echo desktop
  has "$all|"'^website/' && echo website
  has "$all|"'^sdk/|^internal/eventcatalog/schemas\.json$' && echo sdk
  # automations installs the SDK from ../sdk, and bundles and tests its real client.
  has "$all|"'^(automations|sdk)/|^internal/platform/secretref/secretref_test\.go$' && echo automations
  has "$all|"'^(native|client-core)/|^(knip\.jsonc|package\.json)$|^sdk/src/events\.generated\.ts$' && echo native
  echo repo
  has "$all|"'^(web/src|client-core)/|^web/(e2e/crawl|package\.json$|bun\.lock$|index\.html$)' && echo crawl
  return 0
}

# The merge queue moves master to the very commit its own run passed on; a pull request merged past the queue counts when
# its squash holds the files its run passed on. That run stands for the push to master too, except where master's own run
# fills a cache: after a dependency change, and once a day for Go's.
passed_before() {
  local api=repos/$GITHUB_REPOSITORY head prefix
  passed_on() { [ "$(gh api "$api/actions/workflows/ci.yml/runs?head_sha=$1&event=$2&status=success" --jq .total_count)" -gt 0 ]; }
  if ! passed_on "$GITHUB_SHA" merge_group; then
    head=$(gh api "$api/commits/$GITHUB_SHA/pulls" --jq '.[0].head.sha // empty') && [ -n "$head" ] || return 1
    [ "$(gh api "$api/git/commits/$head" --jq .tree.sha)" = "$(git rev-parse 'HEAD^{tree}')" ] || return 1
    passed_on "$head" pull_request || return 1
  fi
  git diff --quiet "$CI_BASE" HEAD -- go.mod go.sum '*bun.lock' .github/workflows/ci.yml || return 1
  for prefix in go-static go-race; do
    [ "$(gh api "$api/actions/caches?ref=refs/heads/master&key=$prefix-$GO_CACHE_KEY" --jq .total_count)" -gt 0 ] || return 1
  done
}

# How many processes the kernel has killed for memory in this session; nothing where that isn't counted (macOS).
oom_kills() { awk '/^oom_kill / { print $2 }' "/sys/fs/cgroup$(sed -n 's/^0:://p' /proc/self/cgroup)/memory.events" 2>/dev/null; }

pids=()
step() { # step <name> <command...>: runs beside the other steps, logged to .ci/<name>.log
  local name=$1
  shift
  (
    start=$SECONDS kills=$(oom_kills 2>/dev/null) note=
    if "$@" >"$LOG/$name.log" 2>&1; then
      echo "PASS $name ($((SECONDS - start))s)"
      exit 0
    fi
    # The count is the session's, so it can't say which of the steps running side by side lost a process.
    [ "$(oom_kills 2>/dev/null)" = "$kills" ] || note=" OUT OF MEMORY: the kernel killed a process meanwhile, so run this step alone before you trust it"
    echo "FAIL $name ($((SECONDS - start))s, log: $LOG/$name.log)$note"
    exit 1
  ) &
  pids+=($!)
}

migrated_image() { # builds the migrated test database once for every test binary of this run
  go build -o "$LOG/migrated-image" ./internal/platform/storage/testutil/migrated/image || return 1
  local dir=${XDG_CACHE_HOME:-$HOME/.cache}/nexul-test id
  id=$(go tool buildid "$LOG/migrated-image" | sha256sum | cut -c1-16)
  NEXUL_TEST_MIGRATED_DB=$dir/migrated-$id.db
  mkdir -p "$dir"
  # Named after the builder's build id: a schema change builds a new file, and runs on the same schema share one.
  if [ ! -f "$NEXUL_TEST_MIGRATED_DB" ]; then
    "$LOG/migrated-image" "$NEXUL_TEST_MIGRATED_DB.$$" && mv "$NEXUL_TEST_MIGRATED_DB.$$" "$NEXUL_TEST_MIGRATED_DB" || return 1
  fi
  find "$dir" -name 'migrated-*' -mtime +7 -delete
  export NEXUL_TEST_MIGRATED_DB
}

# The coverage gate leaves out generated code, test helpers and commands (practices/testing.md section 1).
EXEMPT='/cmd/|/testutil/|/sqlcgen/|/t3rpctest/|/harnesstest/|/outboundtest/'
# -race for our code and the SQLite driver, not for the C engine compiled to Go below it: the engine keeps its data outside
# Go's memory, where the detector looks at nothing, and watching it made a database test take several times as long.
RACE='-race -gcflags=modernc.org/sqlite/lib=-race=false -gcflags=modernc.org/libc=-race=false -gcflags=modernc.org/memory=-race=false'
# The storage package, the largest suite, skips -race, which still doubles its time; server/cmd races storage.
NORACE='^github.com/otal-labs/nexul/internal/platform/storage$'
# Packages whose few tests are each slow, split into more processes than their test count gives (package=processes).
SPLIT_MORE='internal/backups=8'
# A test process over this many seconds fails the run: split its package further, or speed its slowest test up.
small_machine() { [ -r /proc/meminfo ] && [ "$(awk '/^MemTotal/ { print int($2 / 1048576) }' /proc/meminfo)" -lt 32 ]; }
# A small machine's few cores take about twice as long over the same tests.
BUDGET=${CI_GO_PROCESS_BUDGET:-$(small_machine && echo 600 || echo 240)}
# A server/cmd test process grows to about 1.5 GB, and a session may hold half a small machine's memory: one process per 4 GB.
if [ -z "${CI_GO_PROCS:-}" ] && small_machine; then
  CI_GO_PROCS=$(awk -v cores="$(nproc)" '/^MemTotal/ { n = int($2 / 4194304 + 0.5); print (n < cores ? n : cores) }' /proc/meminfo)
fi

run_unit() { # run_unit <weight> <binary> <package dir> <name> [<shard> <of>]: one test process, its profile and log in .ci/cover/
  local bin=$2 dir=$3 name=$4 shard=${5:-} of=${6:-} run=() start=$SECONDS rc=0
  if [ -n "$shard" ]; then
    run=(-test.run "^($(awk -v of="$of" -v i="$shard" 'NR % of == i' "$LOG/cover/$name.list" | paste -sd'|'))\$")
    name=$name-$shard
  fi
  # -parallel 8: past that, parallel tests contend on the SQLite engine under -race and async waits starve on many-core hosts.
  (cd "$dir" && "$bin" -test.parallel=8 -test.timeout=40m -test.coverprofile="$ROOT/$LOG/cover/$name.out" "${run[@]}") \
    >"$LOG/cover/$name.log" 2>&1 || rc=1
  local secs=$((SECONDS - start))
  echo "$secs $name" >>"$LOG/cover/seconds"
  # Every process of a package lists the same blocks: the first keeps them all, the others only what they ran.
  if [ $rc = 0 ] && [ "${shard:-0}" != 0 ]; then sed -i.all '/ 0$/d' "$LOG/cover/$name.out" && rm "$LOG/cover/$name.out.all"; fi
  [ $rc = 0 ] && [ $secs -le "$BUDGET" ] && return 0
  [ $rc = 0 ] && echo "--- $name took ${secs}s, over the ${BUDGET}s budget for one test process" && return 1
  echo "--- FAIL $name"
  cat "$LOG/cover/$name.log"
  return 1
}
list_tests() { # list_tests <binary> <package dir>: the binary's tests, one a line, in .ci/cover/<name>.list
  # A cover binary run without a profile warns on stderr; the list is all this needs.
  (cd "$2" && "$ROOT/$1" -test.list . 2>/dev/null) | grep -E '^(Test|Fuzz|Example)' >"$LOG/cover/$(tr '/.' '__' <<<"$2").list"
  return 0
}
export -f run_unit list_tests
export LOG ROOT BUDGET

# Seconds each heavy package's test processes add up to on a runner, for sharing the packages out; one not listed counts as 3.
# After a colon, how many pieces its processes are dealt out in, since a share runs whole packages otherwise. Nothing
# refreshes these: add up the "seconds" files in a run's go-cover-* artifacts by package when the shares drift apart.
WEIGHTS='server/cmd=745:8 internal/platform/storage=510:4 internal/plays=190 internal/runner=85 internal/deploy=85
  internal/tickets=70 internal/platform/logstore=60 internal/platform/boundaries=45 internal/backups=35 internal/install=30
  internal/workspace=30 internal/mcp=30 internal/dns=25 internal/platform/richtext=25 internal/auth=25 internal/automations=25
  internal/pairing=25 internal/platform/redact=20 internal/platform/toolrules=20 internal/docs=20'
share() { # share <i> <of>: from the import paths on stdin, prints "<path> <piece> <pieces>" for the i-th of the even shares
  awk -v weights="$WEIGHTS" -v of="$2" '
    BEGIN { split(weights, m, " "); for (i in m) { split(m[i], kv, "[=:]")
      p = "github.com/otal-labs/nexul/" kv[1]; seconds[p] = kv[2]; pieces[p] = kv[3] } }
    { s = $1 in seconds ? seconds[$1] : 3; n = pieces[$1] ? pieces[$1] : 1
      for (j = 0; j < n; j++) print s / n, $1, j, n }' | sort -k1,1nr -k2,3 |
    awk -v i="$1" -v of="$2" '
      { best = 1; for (s = 2; s <= of; s++) if (sum[s] < sum[best]) best = s; sum[best] += $1; if (best == i) print $2, $3, $4 }'
}

coverage() { # the Go tests, then the coverage gate over what they wrote
  local rc=0
  cover_tests || rc=1
  cover_gate || rc=1
  return $rc
}

cover_tests() { # runs the test processes, every one or CI_GO_SHARD's, and leaves their profiles in .ci/cover
  local out=$LOG/cover rc=0
  rm -rf "$out" && mkdir -p "$out" || return 1
  migrated_image || return 1
  local pkgs tested
  # A package inside web/node_modules is not ours, and is only there once the web job has installed.
  pkgs=$(go list ./... | grep -v /node_modules/) || return 1
  # shellcheck disable=SC2086 # one argument per package
  tested=$(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' $pkgs) || return 1
  local i=1 of=1
  [ -z "${CI_GO_SHARD:-}" ] || { i=${CI_GO_SHARD%/*} of=${CI_GO_SHARD#*/}; }
  share "$i" "$of" <<<"$tested" >"$out/share" || return 1
  tested=$(cut -d' ' -f1 "$out/share" | sort -u)
  # Every test binary counts every package (-coverpkg), so one run yields both the own-package number and the whole one.
  local flags=(-covermode=atomic -coverpkg="$(paste -sd, <<<"$pkgs")")
  # go test -c names a binary after its package's last element, so namesakes build in separate batches.
  awk -F/ '{ print ++seen[$NF], $0 }' <<<"$tested" >"$out/batches"
  local b race list p
  for b in $(cut -d' ' -f1 "$out/batches" | sort -u); do
    for race in "$RACE" ''; do
      if [ -n "$race" ]; then
        list=$(awk -v b="$b" '$1 == b { print $2 }' "$out/batches" | grep -vE "$NORACE")
      else
        list=$(awk -v b="$b" '$1 == b { print $2 }' "$out/batches" | grep -E "$NORACE")
      fi
      [ -n "$list" ] || continue
      # shellcheck disable=SC2086 # one argument per package
      go test -c $race "${flags[@]}" -o "$out/bin/$b${race:+-race}/" $list || return 1
      for p in $list; do echo "$out/bin/$b${race:+-race}/${p##*/}.test ${p#github.com/otal-labs/nexul/}"; done >>"$out/binaries"
    done
  done
  # One process per 20 tests, at most 24 a package: the SQLite engine's allocator takes a process-wide lock, so one
  # process tops out at a few cores whatever -parallel says. Heaviest first, so the long ones start at once.
  # Listing starts every binary once; side by side, since one after another it took minutes on a loaded host.
  xargs -P "${CI_GO_PROCS:-$(nproc)}" -L 1 bash -c 'list_tests "$@"' _ <"$out/binaries" || return 1
  local bin dir name n
  while read -r bin dir; do
    name=$(tr '/.' '__' <<<"$dir")
    n=$(wc -l <"$out/$name.list")
    of=$(awk -v d="$dir" -v of=$(((n + 19) / 20)) -v more="$SPLIT_MORE" 'BEGIN {
      split(more, m, " "); for (i in m) { split(m[i], kv, "="); if (kv[1] == d && kv[2] > of) of = kv[2] }
      print (of > 24 ? 24 : of) }')
    if [ "$of" -le 1 ]; then
      echo "$n $ROOT/$bin $dir $name"
      continue
    fi
    for i in $(seq 0 $((of - 1))); do echo "$((n / of)) $ROOT/$bin $dir $name $i $of"; done
  done <"$out/binaries" | sort -rn >"$out/units.all"
  # A package split between shares runs this share's pieces: every <pieces>th process of it.
  awk 'NR == FNR { p = $1; sub(/^github.com\/otal-labs\/nexul\//, "", p); mine[p, $2] = 1; pieces[p] = $3; next }
    ($3, $5 % pieces[$3]) in mine' "$out/share" "$out/units.all" >"$out/units"
  xargs -P "${CI_GO_PROCS:-$(nproc)}" -L 1 bash -c 'run_unit "$@"' _ <"$out/units" || rc=1
  echo "test processes: $(wc -l <"$out/units"); slowest (seconds):"
  sort -rn "$out/seconds" | head -5
  return $rc
}

cover_gate() {
  local out=$LOG/cover rc=0
  # Own tests: a block counts as covered only in its own package's processes, as go test without -coverpkg counts it.
  LC_ALL=C awk -v exempt="$EXEMPT" '
    FNR == 1 { own = FILENAME; sub(/.*\//, "", own); sub(/\.out$/, "", own); sub(/-[0-9]+$/, "", own) }
    /^mode:/ { next }
    { dir = $1; sub(/\/[^\/]*$/, "", dir); sub(/^github\.com\/otal-labs\/nexul\//, "", dir); gsub(/[\/.]/, "_", dir)
      n[$1] = $2; if (dir == own) mine[$1] += $3; if ($3 > 0) any[$1] = 1 }
    END {
      print "mode: atomic" > "coverage.out"; print "mode: atomic" > "coverage.filtered.out"
      for (b in n) {
        line = b " " n[b] " " mine[b] + 0
        print line > "coverage.out"
        if (b ~ exempt) continue
        print line > "coverage.filtered.out"
        total += n[b]; if (mine[b] > 0) own += n[b]; if (b in any) all += n[b]
      }
      printf "Coverage (exempt paths excluded): %.1f%% (threshold 80%%)\n", own * 100 / total
      printf "Coverage counting every package'"'"'s tests (-coverpkg, not gated, ADR 0318): %.1f%%\n", all * 100 / total
      exit !(own * 100 / total >= 80)
    }' "$out"/*.out || rc=1
  go tool cover -html=coverage.filtered.out -o coverage.html || rc=1
  return $rc
}

# Packages the plain run splits into several processes (package=processes): the SQLite engine's allocator is one
# process-wide lock, so as one process storage took 212 s and server/cmd 56 s of a merge-gate run.
SPLIT_PLAIN='internal/platform/storage=24 server/cmd=12'
# A package process over this many seconds fails the plain run: split it further, or speed its slowest test up.
PLAIN_BUDGET=${CI_GO_PACKAGE_BUDGET:-90}

plain_tests() { # the Go tests without -race or coverage, as the merge gate runs them; results stay cached per process
  local out=$LOG/plain pkgs p of i list run rc=0 ps=() split=''
  rm -rf "$out" && mkdir -p "$out" || return 1
  migrated_image || return 1
  for p in $SPLIT_PLAIN; do split="$split|github.com/otal-labs/nexul/${p%=*}"; done
  pkgs=$(go list ./... | grep -v /node_modules/) || return 1
  # shellcheck disable=SC2046 # one argument per package
  go test -timeout "${PLAIN_TIMEOUT:-10m}" $(grep -vE "^(${split#|})\$" <<<"$pkgs") >"$out/rest.log" 2>&1 &
  ps+=($!)
  for p in $SPLIT_PLAIN; do
    of=${p#*=} p=./${p%=*}
    list=$(go test -list . "$p" | grep -E '^(Test|Fuzz|Example)') || return 1
    for i in $(seq 0 $((of - 1))); do
      run="^($(awk -v of="$of" -v i="$i" 'NR % of == i' <<<"$list" | paste -sd'|'))\$"
      go test -timeout "${PLAIN_TIMEOUT:-10m}" -run "$run" "$p" >"$out/${p##*/}-$i.log" 2>&1 &
      ps+=($!)
    done
  done
  for p in "${ps[@]}"; do wait "$p" || rc=1; done
  cat "$out"/*.log
  # go test prints each package's seconds on its ok or FAIL line; a cached result prints none.
  awk -v budget="$PLAIN_BUDGET" '$1 ~ /^(ok|FAIL)$/ && $3 ~ /^[0-9.]+s$/ && $3 + 0 > budget {
    print "--- " $2 " took " $3 ", over the " budget "s budget for one test process"; over = 1 } END { exit over }' \
    "$out"/*.log || rc=1
  return $rc
}

race_excluded() { # the tests in files a race build leaves out, once: the coverage run builds with -race and never sees them
  local files names pkgs
  files=$(git grep -lE '^//go:build !race' -- '*_test.go') || return 0
  # shellcheck disable=SC2086 # one argument per file
  names=$(grep -hoE '^func Test[A-Za-z0-9_]*' $files | cut -d' ' -f2 | paste -sd'|')
  pkgs=$(while read -r f; do echo "./$(dirname "$f")"; done <<<"$files" | sort -u)
  # shellcheck disable=SC2086 # one argument per package
  go test -run "^($names)\$" $pkgs
}

# The flake gate: the tests a change adds or touches run many times before merge, so a new flaky test fails its own PR
# (practices/testing.md section 9); a package whose tests the change leaves alone costs nothing.
STRESS_CAP=40
stress_base() { # the merge base the change is measured from; GitHub checks out with fetch-depth 0 for it
  git merge-base "${CI_BASE:-origin/master}" HEAD 2>/dev/null && return 0
  echo "no merge base with ${CI_BASE:-origin/master}: fetch it, or set CI_BASE" >&2
  return 1
}
touched_go_tests() { # prints "<package dir> <Test name>" for each Test function in a changed hunk; a new file counts whole
  local base=$1 f
  # awk, not grep -v: grep exits 1 on a change with no test file, and pipefail turns that into a red stress step.
  git diff --name-only --diff-filter=AM "$base" HEAD -- '*_test.go' | awk '!/(^|\/)(testdata|node_modules)\//' |
    while read -r f; do
      awk -v dir="$(dirname "$f")" '
        NR == FNR {
          if ($0 ~ /^--- \/dev\/null/) { s[++h] = 1; e[h] = 1e9 }
          if ($0 ~ /^@@ /) { split(substr($3, 2), p, ","); n = (2 in p) ? p[2] : 1; s[++h] = p[1]; e[h] = p[1] + (n > 0 ? n : 1) - 1 }
          next
        }
        /^func Test[A-Za-z0-9_]*\(/ { name = $2; sub(/\(.*/, "", name); start = FNR }
        /^}/ && name != "" { for (i = 1; i <= h; i++) if (s[i] <= FNR && e[i] >= start) { print dir, name; break }; name = "" }
      ' <(git diff -U0 "$base" HEAD -- "$f") <(git show "HEAD:$f")
    done | sort -u
}
stress_unit() { # stress_unit <package dir> <run regex>: one package's touched tests, repeated in one process
  local dir=$1 flags log
  read -ra flags <<<"$RACE -count=8"
  # server/cmd and storage skip -race as the coverage run does (a -race server/cmd binary takes ~3 GB); server/cmd runs 5.
  case $dir in server/cmd) flags=(-count=5) ;; internal/platform/storage) flags=(-count=8) ;; esac
  log=$LOG/stress/$(tr '/.' '__' <<<"$dir")-$$.log
  if ! go test "${flags[@]}" -run "$2" "./$dir" >"$log" 2>&1; then
    echo "--- FAIL $dir: a test this change adds or touches failed in one of its repeated runs (${flags[*]}); it is flaky"
    cat "$log"
    return 1
  fi
  # go test prints the process's seconds, build excluded, on its ok line.
  awk -v budget="$BUDGET" -v f="${flags[*]}" '$1 == "ok" { print; if ($3 + 0 > budget) {
    print "--- " $2 " took " $3 " for " f ", over the " budget "s budget for one test process: speed its slowest test up"; over = 1 } }
    END { exit over }' "$log"
}
export -f stress_unit
export RACE
stress_go() {
  local base dir names
  base=$(stress_base) || return 1
  rm -rf "$LOG/stress" && mkdir -p "$LOG/stress" || return 1
  touched_go_tests "$base" >"$LOG/stress/tests" || return 1
  [ -s "$LOG/stress/tests" ] || { echo "no Go test function added or changed"; return 0; }
  for dir in $(cut -d' ' -f1 "$LOG/stress/tests" | uniq); do
    names=$(awk -v d="$dir" '$1 == d { print $2 }' "$LOG/stress/tests")
    [ "$(wc -l <<<"$names")" -gt "$STRESS_CAP" ] && echo "$dir: $(wc -l <<<"$names") touched tests, stressing the first $STRESS_CAP" >&2
    # Four a process: a day's changes at once repeat 40 of a package's tests, which one process can't in its time.
    head -n "$STRESS_CAP" <<<"$names" | xargs -n 4 | sed "s/ /|/g; s/.*/${dir//\//\\/} ^(&)\$/"
  done >"$LOG/stress/units"
  xargs -P "${CI_GO_PROCS:-$(nproc)}" -L 1 bash -c 'stress_unit "$@"' _ <"$LOG/stress/units"
}
stress_web() { # the changed web and client-core test files, each test run 5 times
  local base files
  base=$(stress_base) || return 1
  files=$(git diff --name-only --diff-filter=AM "$base" HEAD | grep -E '^(web/src/.*\.test\.tsx?|client-core/.*\.test\.ts)$' |
    grep -v /node_modules/ | sed 's|^web/||; s|^client-core/|../client-core/|')
  [ -n "$files" ] || { echo "no web test file added or changed"; return 0; }
  # shellcheck disable=SC2086 # one argument per file
  (cd web && bun run test -- --repeats 4 --maxWorkers=3 $files)
}

wait_steps() {
  local rc=0 p
  for p in "${pids[@]}"; do wait "$p" || rc=1; done
  pids=()
  return $rc
}

go_deadcode() { # every function is reachable from a main or a test; one only tests reach is listed with its reason
  local pkgs out
  pkgs=$(go list ./... | grep -v /node_modules/) || return 1
  # shellcheck disable=SC2086 # one argument per package
  out=$(go tool deadcode -test $pkgs) || return 1
  [ -z "$out" ] || { echo "$out"; echo "--- nothing calls these, not even a test: delete them"; return 1; }
  # shellcheck disable=SC2086
  out=$(go tool deadcode -f='{{range .Funcs}}{{$.Path}}.{{.Name}}{{"\n"}}{{end}}' $pkgs) || return 1
  # Test-helper packages (testutil, *test) exist for tests, so the pass without tests leaves them out.
  diff <(grep -v '^#' scripts/deadcode-allow.txt | cut -f1 | sort) \
    <(echo "${out//github.com\/otal-labs\/nexul\//}" | grep -vE '^$|(^|/)(testutil|[a-z0-9]+test)(/|\.[A-Za-z])' | sort) &&
    return 0
  echo "--- > only tests reach it: delete it, move it into a _test.go file, or list it with why in scripts/deadcode-allow.txt"
  echo "--- < listed, but no longer reached only by tests: remove its line"
  return 1
}

# Side by side these steps take over 16 GB, a GitHub runner's all: a machine with less than 32 runs them in five rounds.
go_static_steps() {
  local rc=0
  step go-sqlc-vet go tool sqlc vet
  step go-sqlc-diff go tool sqlc diff
  step go-build-vet sh -c 'go build ./... && go vet ./...'
  step go-lint golangci-lint run --allow-parallel-runners ./...
  ! small_machine || wait_steps || rc=1
  step go-vuln go tool govulncheck ./...
  ! small_machine || wait_steps || rc=1
  # Both deadcode passes take about 20s.
  step go-deadcode go_deadcode
  return $rc
}
go_repeat_steps() {
  step go-race-excluded race_excluded
  step go-stress stress_go
}
job_go() {
  local rc=0
  go_static_steps || rc=1
  ! small_machine || wait_steps || rc=1
  step go-coverage coverage
  ! small_machine || wait_steps || rc=1
  go_repeat_steps
  wait_steps || rc=1
  return $rc
}
# The workflow's go jobs, one part of job_go each.
job_go_static() { local rc=0; go_static_steps || rc=1; wait_steps || rc=1; return $rc; }
job_go_repeat() { go_repeat_steps; wait_steps; }
job_go_tests() { step go-tests cover_tests; wait_steps; }
job_go_gate() { step go-gate cover_gate; wait_steps; }

js_install() { # js_install <dir>: one install at a time in a folder; two at once collide on its node_modules
  (
    cd "$ROOT/$1" || exit 1
    lock=(flock "$ROOT/$LOG/install-$1.lock")
    # Its install copies ../sdk, node_modules included, so it also waits for the sdk's own install.
    [ "$1" = automations ] && lock=(flock "$ROOT/$LOG/install-sdk.lock" "${lock[@]}")
    # macOS ships no flock: installs there can still collide.
    command -v flock >/dev/null || lock=()
    # A download cut short fails bun's integrity check: once more, and a lockfile that is really wrong fails again.
    ${lock[@]+"${lock[@]}"} bun install --frozen-lockfile >/dev/null || ${lock[@]+"${lock[@]}"} bun install --frozen-lockfile >/dev/null
  )
}
export -f js_install

js_job() { # js_job <dir> <test command, or ''> <step=command>...: installs once, runs the steps side by side, then the tests
  local dir=$1 tests=$2 s rc=0
  shift 2
  js_install "$dir" || { echo "FAIL $dir-install"; return 1; }
  for s in "$@"; do step "$dir-${s%%=*}" bash -c "cd $dir && ${s#*=}"; done
  wait_steps || rc=1
  [ -n "$tests" ] || return $rc
  # The tests run after the other steps: beside a lint and a build, their waits time out on a loaded machine.
  step "$dir-test" sh -c "cd $dir && $tests"
  wait_steps || rc=1
  return $rc
}

jsargs=${CI_JS_TEST_ARGS:-}
# knip (knip.jsonc) fails a file, export or dependency nothing uses in web, native or client-core; it takes about 2s.
# It holds all three in one graph and loads both apps' configs, so each job installs the other app first.
knip_from() { echo "knip=js_install $1 && bunx knip --no-progress --directory .."; }
job_web() { web_job "bun run test -- --coverage $jsargs"; }
# The workflow's web jobs, one part of job_web each. The 80% gate needs every share's coverage, so web_gate holds it.
job_web_static() { web_job ''; }
job_web_tests() { # runs CI_WEB_SHARD=1/2's test files, its report in .ci/web-reports
  local shard=${CI_WEB_SHARD:-1/1}
  js_job web "bun run test -- --shard=$shard --reporter=default --reporter=blob --outputFile.blob=$ROOT/$LOG/web-reports/${shard/\//-}.json \
    --coverage --coverage.reporter=json $(printf -- '--coverage.thresholds.%s=0 ' lines branches functions statements)$jsargs"
}
job_web_gate() { js_job web "bun run test -- --merge-reports=$ROOT/$LOG/web-reports --coverage"; }
web_job() { # web_job <test command, or ''>
  local rc=0
  js_job web "$1" "typecheck=bun run typecheck" "lint=bun run lint" "build=bun run build" "$(knip_from native)" || rc=1
  step web-stress stress_web
  wait_steps || rc=1
  return $rc
}
job_website() { js_job website "bun run test" "build=bun run build"; }
job_desktop() { ELECTRON_SKIP_BINARY_DOWNLOAD=1 js_job desktop "bun run test -- --coverage $jsargs" "typecheck=bun run typecheck" "build=bun run build"; }
job_sdk() { js_job sdk "bun run test" "typecheck=bun run typecheck"; }
job_automations() { js_job automations "bun run test" "typecheck=bun run typecheck"; }
# What every change must pass whatever it touches; scripts/public-text.sh takes under a second.
job_repo() { step repo-public-text scripts/public-text.sh; wait_steps; }
# Its tests run beside the other steps, which a kept lint cache makes short; the workflow keeps node_modules/.cache.
job_native() {
  js_job native '' "test=bun run test -- --cacheDirectory=node_modules/.cache/jest $jsargs" "typecheck=bun run typecheck" "lint=bun run lint" "$(knip_from web)"
}

# The crawl gate (web/e2e/crawl.ts): the built app on a fresh seeded database at every width, theme and pointer, failing
# on a deterministic finding web/e2e/crawl-baseline.txt lacks. Budget: 15 minutes for a full crawl; a change that only
# pages import crawls those pages' routes.
crawl_gate() {
  local dir port=${CRAWL_PORT:-18080} pid rc=0 changed=()
  # Downloads only when the pinned version is missing; --no-remove keeps other checkouts' versions in the shared cache.
  (cd web && bunx playwright install --no-remove --only-shell chromium) || return 1
  # The web job's build runs at the same time: its own output folder, and past Vite's lock, which allows one build a project.
  (cd web && VITE_API_URL=/ bun run build --outDir ../server/webui/dist --emptyOutDir --bypass-lock) || return 1
  CGO_ENABLED=0 go build -tags embed -o "$LOG/crawl-server" ./server/cmd || return 1
  rm -rf server/webui/dist
  dir=$(mktemp -d)
  NEXUL_DB_PATH=$dir/nexul.db NEXUL_HTTP_ADDR=127.0.0.1:$port NEXUL_AUTH_SECRET=dev-secret-rotate-me NEXUL_LOG_LEVEL=warn \
    "$LOG/crawl-server" >"$LOG/crawl-server.log" 2>&1 &
  pid=$!
  git diff --name-only "${CI_BASE:-origin/master}"...HEAD -- web client-core >"$LOG/crawl-changed.txt" &&
    changed=(--changed "$ROOT/$LOG/crawl-changed.txt")
  (cd web && node --test e2e/crawl-gate.test.ts &&
    NEXUL_BASE_URL=http://127.0.0.1:$port NEXUL_E2E_DB=$dir/nexul.db CRAWL_OUT="$ROOT/$LOG/crawl" \
      node e2e/crawl.ts --baseline e2e/crawl-baseline.txt --part "${CI_CRAWL_PART:-1/1}" "${changed[@]}") || rc=1
  kill "$pid"
  rm -rf "$dir"
  return $rc
}
job_crawl() {
  js_install web || { echo "FAIL web-install"; return 1; }
  step crawl crawl_gate
  wait_steps
}

# The nightly parts (.github/workflows/nightly.yml), too slow for a pull request: each is red on what it breaks and
# writes what a person should act on to the job summary. Mutation scores are reported, not gated, for their first month.
SUMMARY=${GITHUB_STEP_SUMMARY:-$LOG/nightly-summary.md}
GREMLINS_VERSION=0.9.2
MUTATED_GO=${MUTATED_GO:-internal/platform/fence internal/platform/redact internal/platform/netguard internal/platform/identity}

nightly_invariants() { # the Go suite with every test database checked against the invariants (ADR 0325), rapid at 1,000 checks
  local rc=0 cores SPLIT_PLAIN
  cores=$(nproc)
  # The gate's 36 processes on a runner's four cores starve tests that wait a second for something. This part checks data,
  # not speed, so it splits by the cores there are and gives each process longer.
  SPLIT_PLAIN="internal/platform/storage=$((cores < 24 ? cores : 24)) server/cmd=$((cores < 12 ? cores : 12))"
  NEXUL_INVARIANTS=1 RAPID_CHECKS=${RAPID_CHECKS:-1000} PLAIN_BUDGET=1800 PLAIN_TIMEOUT=30m plain_tests || rc=1
  { echo "### Go suite with NEXUL_INVARIANTS=1"
    grep -hE -- '--- FAIL|database invariant broken' "$LOG"/plain/*.log || echo "Every test passed and kept every invariant."
  } >>"$SUMMARY"
  return $rc
}

nightly_fuzz() { # every fuzz target for FUZZ_TIME; a failing input Go writes is copied to .ci/fuzz for the artifact
  local dir target f rc=0
  rm -rf "$LOG/fuzz"
  echo "### Fuzz targets, ${FUZZ_TIME:-60s} each" >>"$SUMMARY"
  for dir in $(grep -rlE --include='*_test.go' --exclude-dir=node_modules '^func Fuzz' . | xargs dirname | sort -u); do
    for target in $(go test -list '^Fuzz' "$dir" | grep '^Fuzz'); do
      go test -run '^$' -fuzz "^$target\$" -fuzztime "${FUZZ_TIME:-60s}" "$dir" && continue
      rc=1
      echo "- \`$dir\` $target failed" >>"$SUMMARY"
    done
  done
  # Go writes a failing input under its package's testdata/fuzz/<target>/; the committed seeds are tracked, a new one is not.
  for f in $(git ls-files --others --exclude-standard -- '*testdata/fuzz/*'); do
    mkdir -p "$LOG/fuzz/${f%/*}" && cp "$f" "$LOG/fuzz/$f" && echo "- new failing input \`$f\`, in the fuzz artifact" >>"$SUMMARY"
  done
  [ $rc = 1 ] || echo "Every target ran clean." >>"$SUMMARY"
  return $rc
}

nightly_gremlins() { # Go mutation testing of the guard packages; lists every mutant their tests let live
  local p
  # gremlins needs a newer Go to build than the repository pins; it runs the tests with the pinned one.
  GOTOOLCHAIN=$GOTOOLCHAIN+auto GOBIN=$ROOT/$LOG/bin go install "github.com/go-gremlins/gremlins/cmd/gremlins@v$GREMLINS_VERSION" || return 1
  echo "### Go mutation testing" >>"$SUMMARY"
  for p in $MUTATED_GO; do
    "$LOG/bin/gremlins" unleash --output "$LOG/gremlins-${p##*/}.json" "./$p" || return 1
    jq -r --arg p "$p" '"\n**\($p)**: test efficacy \(.test_efficacy | floor)%, mutant coverage \(.mutations_coverage | floor)%\n",
      (.files[] | .file_name as $f | .mutations[] | select(.status == "LIVED" or .status == "NOT COVERED")
        | "- `\($p)/\($f):\(.line):\(.column)` \(.status) \(.type)")' "$LOG/gremlins-${p##*/}.json" >>"$SUMMARY" || return 1
  done
}

nightly_web() { # client-core's properties at 1,000 runs, then Stryker on client-core through web's vitest
  local rc=0
  js_install web || return 1
  (cd web && FAST_CHECK_NUM_RUNS=${FAST_CHECK_NUM_RUNS:-1000} bun run test -- property) || rc=1
  # In place, since a sandbox copy of client-core would lose web's node_modules; Stryker restores every file it mutated.
  # Stryker runs the tests in its own process, so web's vitest env never sets the locale the date tests read, nor can a
  # test in its worker threads set the time zone.
  (cd client-core && TZ=Europe/London LC_ALL=en_GB.UTF-8 LANG=en_GB.UTF-8 ../web/node_modules/.bin/stryker run) || return 1
  echo "### TypeScript mutation testing (client-core)" >>"$SUMMARY"
  jq -r '[.files[].mutants[].status] as $s | ($s | map(select(. == "Killed" or . == "Timeout")) | length) as $k
    | ($s | map(select(. == "Survived" or . == "NoCoverage")) | length) as $l
    | "Mutation score \(if $k + $l > 0 then $k * 100 / ($k + $l) | floor else 0 end)%: \($k) killed, \($l) lived\n",
      (.files | to_entries[] | .key as $f | .value.mutants[] | select(.status == "Survived" or .status == "NoCoverage")
        | "- `client-core/\($f):\(.location.start.line):\(.location.start.column)` \(.status) \(.mutatorName): `\(.replacement // "" | gsub("[\n`]"; " ") | .[0:80])`")' \
    "$LOG/stryker.json" >>"$SUMMARY" || rc=1
  return $rc
}

if [ "${1:-}" = nightly ]; then
  shift
  parts=("$@")
  [ ${#parts[@]} -gt 0 ] || parts=(invariants fuzz gremlins web)
  rc=0
  for p in "${parts[@]}"; do
    declare -F "nightly_$p" >/dev/null || { echo "unknown nightly part: $p"; exit 2; }
    step "nightly-$p" "nightly_$p"
    wait_steps || rc=1
  done
  exit $rc
fi

case "${1:-}" in
jobs)
  jobs_for_changes
  exit $?
  ;;
passed)
  passed_before
  exit $?
  ;;
coverage)
  coverage
  exit $?
  ;;
test)
  plain_tests
  exit $?
  ;;
stress)
  js_install web || exit 1
  stress_go
  rc=$?
  stress_web || rc=1
  exit $rc
  ;;
esac

jobs=("$@")
[ ${#jobs[@]} -gt 0 ] || mapfile -t jobs < <(jobs_for_changes)
[ ${#jobs[@]} -gt 0 ] || { echo "no CI job covers the changed paths"; exit 0; }
start=$SECONDS
for j in "${jobs[@]}"; do declare -F "job_$j" >/dev/null || { echo "unknown job: $j"; exit 2; }; done
rc=0
for j in "${jobs[@]}"; do
  (pids=() && "job_$j") &
  pids+=($!)
  # Side by side, the Go, web, phone and crawl jobs take more than a small machine has.
  ! small_machine || wait_steps || rc=1
done
wait_steps || rc=1
[ $rc = 0 ] && echo "CI GREEN: ${jobs[*]} in $((SECONDS - start))s on $(git rev-parse --short HEAD)" && exit 0
echo "CI RED: ${jobs[*]} in $((SECONDS - start))s; read the FAIL logs above"
exit 1
