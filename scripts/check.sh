#!/bin/sh
# Single entry point for every project check.
# The Makefile, the git hooks and CI all call this script, so they run exactly the same commands.
#
# Usage: sh scripts/check.sh <fmt|fmt-check|lint|arch|unit|integration|test|cover|cover-unit|mutation|build|generate|generate-check|smoke|e2e|e2e-web|images|publish|commit-msg|commits|migrations|load|profile|lighthouse>
#
#   unit        fast tests, no Docker
#   integration tests on a real PostgreSQL started by Testcontainers (needs Docker)
#   test        unit + integration + e2e (needs Docker, Node.js)
#   smoke       Docker Compose: PostgreSQL, Redis, migrations, the services, and the user flow through the API
#   cover       statement coverage per package from unit + integration tests (needs Docker)
#   cover-unit  the same from unit tests only
#   mutation    mutation testing with gremlins on the critical packages; reports go to reports/mutation
#   e2e         Playwright tests against the whole system started like the smoke test (needs Docker, Node.js)
#   e2e-web     the Playwright tests of the web page in Chromium, on the same system; not in CI (needs Docker, Node.js)
#   images      the Docker image of every service, built and not pushed (needs Docker)
#   publish     the images pushed to $IMAGE_PREFIX with the tags :<commit> and :main (CI on main only)
#   commit-msg  FILE: the message of one commit is in the format of standards/git-workflow.md (the commit-msg hook)
#   commits     BASE HEAD: every commit of the range and $PR_TITLE are in that format (CI)
#   migrations  the migration files follow the blocking/background rules of docs/spec/delivery.md
#   load        [base|stress] the load profile of docs/spec/performance.md on the load environment (needs Docker and
#               a GitHub token in load/.env); reports go to reports/load/<commit>
#   profile     one base run with the profiler on: profiles, database statistics, plans; reports/profile/<commit>
#   lighthouse  Lighthouse on the web page, mobile and desktop (needs Docker, Node.js, Chrome); reports/lighthouse/<commit>
#
# Variables: COVER_MODULES (modules to measure), COVER_MIN (fail below this percent of a module in COVER_GATED),
#            MUTATION_TARGETS ("module:package ..."), MUTATION_WORKERS, MUTATION_MIN_EFFICACY, MUTATION_FLAGS;
#            LOAD_REPEATS, LOAD_RATE, LOAD_WARMUP_S, LOAD_DURATION_S, LOAD_L3_RATE (load, profile), LIGHTHOUSE_RUNS.

set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

MODULES="shared libs/githubclient services/subscription services/tracking services/notification"
INTEGRATION_MODULES="shared services/subscription services/tracking"
SERVICES="subscription tracking notification"
BUILDINFO=github.com/ReilEgor/GitHubRepoNotifier/shared/buildinfo
BIN=bin

COVER_MODULES=${COVER_MODULES:-"$INTEGRATION_MODULES libs/githubclient"}
COVER_MIN=${COVER_MIN:-0}
# Modules that must reach COVER_MIN; the others are only reported.
COVER_GATED=${COVER_GATED:-$COVER_MODULES}
COVER_DIR=reports/coverage

# Packages whose logic matters most; each entry is module:package[:excluded-files-regexp]. gremlins walks into
# subdirectories, so a package whose subpackage has its own entry excludes it.
MUTATION_TARGETS=${MUTATION_TARGETS:-"services/subscription:./internal/infrastructure/ratelimit services/subscription:./internal/usecase services/subscription:./internal/transport/http:middleware services/subscription:./internal/transport/http/middleware services/tracking:./internal/usecase services/tracking:./internal/transport/grpc libs/githubclient:."}
MUTATION_DIR=reports/mutation
# One worker and a long timeout: on a loaded machine (and always on Windows) parallel mutants time out, which gremlins reports as a lost mutant.
MUTATION_WORKERS=${MUTATION_WORKERS:-1}
MUTATION_TIMEOUT_COEFFICIENT=${MUTATION_TIMEOUT_COEFFICIENT:-20}
MUTATION_MIN_EFFICACY=${MUTATION_MIN_EFFICACY:-0}
# The default mutators of gremlins (comparisons, arithmetic, ++/--) miss most of the logic of a Go service; these add
# && / || swaps, break/continue swaps and inverted assignments.
MUTATION_FLAGS=${MUTATION_FLAGS:---invert-logical --invert-loopctrl --invert-assignments}

# Generated code that must match its source; generate-check fails when it does not.
GENERATED="shared/infrastructure/grpc services/subscription/cmd/subscription/wire_gen.go services/tracking/cmd/tracking/wire_gen.go services/subscription/static/app.js services/subscription/static/api.js"
# The web page (docs/spec/web.md): TypeScript in ts/, compiled by the TypeScript of package-lock.json.
WEB_DIR=services/subscription/static

# The smoke test runs on its own Compose project and ports, chosen not to clash with a locally running system.
SMOKE_PROJECT=reponotifier-smoke
SMOKE_API_KEY=smoke-key
SMOKE_PORT_subscription=18080
SMOKE_PORT_tracking=18081
SMOKE_PORT_notification=18082
SMOKE_GRPC_PORT=19090
SMOKE_DB_subscription="postgres://subscription:subscription@127.0.0.1:15432/subscription_db?sslmode=disable"
SMOKE_DB_tracking="postgres://tracker:tracker@127.0.0.1:15433/tracker_db?sslmode=disable"

step() { printf '\n==> %s\n' "$*"; }

commit() { git rev-parse --verify -q HEAD 2>/dev/null || echo dev; }

need() {
	command -v "$1" >/dev/null 2>&1 || {
		echo "error: $1 is not installed; run 'make setup'" >&2
		exit 1
	}
}

cmd_fmt() {
	need golangci-lint
	for m in $MODULES; do
		step "format $m"
		(cd "$m" && golangci-lint fmt)
	done
}

cmd_fmt_check() {
	need golangci-lint
	for m in $MODULES; do
		step "format check $m"
		(cd "$m" && golangci-lint fmt --diff) || {
			echo "error: $m is not formatted; run 'make fmt'" >&2
			exit 1
		}
	done
}

# The integration build tag is linted too, so the test harness and the integration tests are checked.
cmd_lint() {
	need golangci-lint
	for m in $MODULES; do
		step "lint $m"
		(cd "$m" && golangci-lint run --timeout=5m --build-tags integration)
	done
}

# Modules a library must not reach, even indirectly (NFR-25, ADR-0020): storage drivers and this repository.
LIBRARY_FORBIDDEN='github.com/redis/go-redis|github.com/jackc/pgx|github.com/ReilEgor/GitHubRepoNotifier/(shared|services)'

cmd_arch() {
	need go-arch-lint
	for m in $MODULES; do
		step "layer boundaries $m"
		go-arch-lint check --project-path "./$m"
	done
	# go-arch-lint sees the imports of the library; go list sees its whole module graph, the test dependencies included.
	for m in libs/*/; do
		m=${m%/}
		step "dependencies of $m"
		found=$(cd "$m" && GOWORK=off go list -m all | grep -E "$LIBRARY_FORBIDDEN" || true)
		if [ -n "$found" ]; then
			echo "error: $m depends on modules a library must not know:" >&2
			echo "$found" >&2
			exit 1
		fi
		echo "no storage driver and no module of this repository"
	done
}

cmd_unit() {
	for m in $MODULES; do
		step "unit tests $m"
		(cd "$m" && go test -race ./...)
	done
}

cmd_integration() {
	need docker
	docker info >/dev/null 2>&1 || {
		echo "error: Docker is not running; start Docker Desktop" >&2
		exit 1
	}
	# The Ryuk cleanup container does not start under Docker Desktop on Windows; the harness stops its own container.
	if [ "$(go env GOOS)" = windows ]; then
		export TESTCONTAINERS_RYUK_DISABLED=true
	fi
	for m in $INTEGRATION_MODULES; do
		step "integration tests $m"
		(cd "$m" && go test -race -count=1 -tags integration ./...)
	done
}

cmd_test() {
	cmd_unit
	cmd_integration
	cmd_e2e
}

cmd_build() {
	version=$(commit)
	ext=$(go env GOEXE)
	mkdir -p "$BIN"
	for s in $SERVICES; do
		step "build $s ($version)"
		go build -ldflags "-X $BUILDINFO.Commit=$version" -o "$BIN/$s$ext" "./services/$s/cmd/$s"
	done
}

cmd_generate() {
	need buf
	need wire
	step "protobuf"
	(cd api/proto && buf generate)
	for s in subscription tracking; do
		step "wire $s"
		(cd "services/$s/cmd/$s" && wire)
	done
	need npm
	step "web page (TypeScript)"
	(cd "$WEB_DIR" && npm ci --no-audit --no-fund --silent && npx tsc -p ts)
}

# Regenerates the code and fails if that changes anything, i.e. if a committed generated file is stale.
cmd_generate_check() {
	cmd_generate
	step "generated code is up to date"
	# shellcheck disable=SC2086
	if [ -n "$(git status --porcelain -- $GENERATED)" ]; then
		echo "error: generated code is out of date; run 'make generate' and commit the result" >&2
		# shellcheck disable=SC2086
		git status --short -- $GENERATED >&2
		exit 1
	fi
}

# fetch URL: prints the response body, fails on a non-2xx status.
fetch() { curl -fsS --max-time 3 "$1"; }

compose() { docker compose -p "$SMOKE_PROJECT" "$@"; }

stack_pids=""

stack_down() {
	for p in $stack_pids; do kill "$p" 2>/dev/null || true; done
	compose down --remove-orphans >/dev/null 2>&1 || true
}

# wait_healthy NAME PORT
wait_healthy() {
	tries=0
	until fetch "http://127.0.0.1:$2/health" >/dev/null 2>&1; do
		tries=$((tries + 1))
		if [ "$tries" -ge 40 ]; then
			echo "error: $1 did not become healthy; log:" >&2
			cat "$BIN/$1.smoke.log" >&2
			exit 1
		fi
		sleep 0.5
	done
}

# expect_status DESCRIPTION WANT URL [curl args...]: fails unless the HTTP status equals WANT.
expect_status() {
	desc=$1 want=$2 url=$3
	shift 3
	got=$(curl -sS --max-time 5 -o "$BIN/smoke.body" -w '%{http_code}' "$@" "$url")
	if [ "$got" != "$want" ]; then
		echo "error: $desc: got $got, want $want; body: $(cat "$BIN/smoke.body")" >&2
		exit 1
	fi
	echo "$desc -> $got"
}

# stack_up builds and starts the whole system on the smoke ports and waits until every service is healthy.
# The caller sets a trap on stack_down. Optional settings, passed to the services when set:
#   STACK_GITHUB_API_URL  where tracking asks for repositories (default: GitHub; the seed makes golang/go known without it)
#   STACK_RATE_LIMIT, STACK_TRUSTED_PROXIES  the rate limit settings of subscription
stack_up() {
	need curl
	need docker
	cmd_build
	version=$(commit)
	ext=$(go env GOEXE)

	step "start PostgreSQL and Redis"
	compose up -d --wait postgres-subscription postgres-tracker redis
	step "apply migrations"
	compose --profile migrate run --rm migrate-subscription
	compose --profile migrate run --rm migrate-tracker
	# tracking knows golang/go from the seed, so the smoke test needs no access to GitHub.
	compose exec -T postgres-tracker psql -v ON_ERROR_STOP=1 -q -U tracker -d tracker_db \
		<services/tracking/migrations/testdata/seed.sql

	step "start the services"
	redis_env="REDIS_HOST=127.0.0.1 REDIS_PORT=16379"
	# shellcheck disable=SC2086
	env $redis_env APP_API_KEY="$SMOKE_API_KEY" DB_URL="$SMOKE_DB_tracking" APP_GRPC_PORT="$SMOKE_GRPC_PORT" \
		WORKER_HEALTH_PORT="$SMOKE_PORT_tracking" ${STACK_GITHUB_API_URL:+GITHUB_API_URL="$STACK_GITHUB_API_URL"} \
		"$BIN/tracking$ext" >"$BIN/tracking.smoke.log" 2>&1 &
	stack_pids="$stack_pids $!"
	# shellcheck disable=SC2086
	env $redis_env APP_API_KEY="$SMOKE_API_KEY" DB_URL="$SMOKE_DB_subscription" APP_HTTP_PORT="$SMOKE_PORT_subscription" \
		TRACKING_GRPC_ADDR="127.0.0.1:$SMOKE_GRPC_PORT" ${STACK_RATE_LIMIT:+RATE_LIMIT="$STACK_RATE_LIMIT"} \
		${STACK_TRUSTED_PROXIES:+TRUSTED_PROXIES="$STACK_TRUSTED_PROXIES"} \
		"$BIN/subscription$ext" >"$BIN/subscription.smoke.log" 2>&1 &
	stack_pids="$stack_pids $!"
	SENDER_HEALTH_PORT="$SMOKE_PORT_notification" "$BIN/notification$ext" >"$BIN/notification.smoke.log" 2>&1 &
	stack_pids="$stack_pids $!"

	for s in $SERVICES; do
		eval "port=\$SMOKE_PORT_$s"
		step "wait for $s on :$port"
		wait_healthy "$s" "$port"
		echo "/health  -> 200"

		body=$(fetch "http://127.0.0.1:$port/version")
		case "$body" in
		*"\"$version\""*) echo "/version -> $version" ;;
		*)
			echo "error: $s reports $body, expected version $version" >&2
			exit 1
			;;
		esac
	done
}

cmd_smoke() {
	trap stack_down EXIT INT TERM
	stack_up

	step "user flow: subscribe, confirm, list, unsubscribe"
	api="http://127.0.0.1:$SMOKE_PORT_subscription/api/v1"
	email=smoke@example.com
	expect_status "subscribe" 202 "$api/subscribe" -X POST -H "X-API-Key: $SMOKE_API_KEY" \
		-H 'Content-Type: application/json' -d "{\"email\":\"$email\",\"repository\":\"golang/go\"}"
	# No email is sent yet, so the token is read straight from the database.
	token=$(compose exec -T postgres-subscription psql -U subscription -d subscription_db -tA \
		-c "SELECT s.token FROM subscriptions s JOIN users u ON u.id = s.user_id WHERE u.email = '$email'")
	[ -n "$token" ] || {
		echo "error: no token stored for $email" >&2
		exit 1
	}
	expect_status "confirm" 200 "$api/confirm/$token"
	expect_status "list" 200 "$api/subscriptions?email=$email" -H "X-API-Key: $SMOKE_API_KEY"
	case "$(cat "$BIN/smoke.body")" in
	*'"confirmed":true'*) ;;
	*)
		echo "error: the subscription is not confirmed: $(cat "$BIN/smoke.body")" >&2
		exit 1
		;;
	esac
	expect_status "unsubscribe" 200 "$api/unsubscribe/$token"
	expect_status "unsubscribe again" 404 "$api/unsubscribe/$token"
	expect_status "list after unsubscribe" 200 "$api/subscriptions?email=$email" -H "X-API-Key: $SMOKE_API_KEY"
	case "$(cat "$BIN/smoke.body")" in
	*'"total":0'*) ;;
	*)
		echo "error: the subscription is still listed: $(cat "$BIN/smoke.body")" >&2
		exit 1
		;;
	esac

	step "smoke passed"
}

# cover_run TAGS: measures every module in COVER_MODULES. -coverpkg=./... counts a package as covered by the tests
# of any other package, so the integration tests and the handler tests count towards the code they exercise.
# Generated code, wiring (cmd/), test helpers and mocks are left out of the numbers.
cover_run() {
	tags=$1
	mkdir -p "$COVER_DIR"
	failed=""
	for m in $COVER_MODULES; do
		step "coverage $m${tags:+ (tags: $tags)}"
		name=$(echo "$m" | tr / -)
		profile="$ROOT/$COVER_DIR/$name.out"
		# shellcheck disable=SC2086
		(cd "$m" && go test -count=1 ${tags:+-tags $tags} -coverpkg=./... -coverprofile="$profile" ./... >/dev/null) || {
			echo "error: tests of $m failed; run 'make unit' to see why" >&2
			exit 1
		}
		modpath=$(awk '$1 == "module" { print $2 }' "$m/go.mod")
		cover_report "$profile" "$modpath" "$COVER_DIR/$name.total"
		case " $COVER_GATED " in
		*" $m "*)
			if awk -v p="$(cat "$COVER_DIR/$name.total")" -v min="$COVER_MIN" 'BEGIN { exit !(p + 0 < min + 0) }'; then
				failed="$failed $m"
			fi
			;;
		esac
	done
	if [ -n "$failed" ]; then
		echo "error: coverage is below ${COVER_MIN}% in:$failed" >&2
		exit 1
	fi
	echo
	echo "profiles: $COVER_DIR/*.out; per function: go tool cover -func=<profile>; in a browser: go tool cover -html=<profile>"
}

# cover_report PROFILE MODULE_PATH TOTAL_FILE: prints statement coverage per package and writes the module total
# (a bare percent) to TOTAL_FILE.
cover_report() {
	awk -v mod="$2/" -v totalfile="$3" '
		NR == 1 { next }
		# Every test binary reports every block of -coverpkg: a block counts once, covered if any binary ran it.
		{
			block = $1
			stmtsOf[block] = $2
			if ($3 > 0) hitBlock[block] = 1
		}
		END {
			for (block in stmtsOf) {
				split(block, a, ":")
				file = a[1]
				if (file ~ /\.pb\.go$/ || file ~ /_gen\.go$/ || file ~ /\/cmd\// || file ~ /\/mocks\// || file ~ /\/pgtest\// || file ~ /\/redistest\//) continue
				sub(mod, "", file)
				n = split(file, parts, "/")
				pkg = ""
				for (i = 1; i < n; i++) pkg = pkg (i > 1 ? "/" : "") parts[i]
				if (pkg == "") pkg = "."
				stmts[pkg] += stmtsOf[block]
				all += stmtsOf[block]
				if (block in hitBlock) {
					cov[pkg] += stmtsOf[block]
					hit += stmtsOf[block]
				}
			}
			# Insertion sort by package name: no dependence on sort(1), whose Windows namesake ignores the options.
			count = 0
			for (p in stmts) {
				i = ++count
				while (i > 1 && names[i - 1] > p) { names[i] = names[i - 1]; i-- }
				names[i] = p
			}
			for (i = 1; i <= count; i++) {
				p = names[i]
				printf "  %6.1f%%  %5d/%-5d  %s\n", 100 * cov[p] / stmts[p], cov[p], stmts[p], p
			}
			total = (all ? 100 * hit / all : 0)
			printf "  %6.1f%%  %5d/%-5d  TOTAL\n", total, hit, all
			printf "%.1f\n", total > totalfile
		}
	' "$1"
}

cmd_cover() {
	need docker
	docker info >/dev/null 2>&1 || {
		echo "error: Docker is not running; use 'cover-unit' for unit tests only" >&2
		exit 1
	}
	if [ "$(go env GOOS)" = windows ]; then
		export TESTCONTAINERS_RYUK_DISABLED=true
	fi
	cover_run integration
}

cmd_cover_unit() {
	cover_run ""
}

cmd_mutation() {
	need gremlins
	mkdir -p "$ROOT/$MUTATION_DIR"
	failed=""
	for target in $MUTATION_TARGETS; do
		m=${target%%:*}
		rest=${target#*:}
		pkg=${rest%%:*}
		exclude=""
		case "$rest" in *:*) exclude=${rest#*:} ;; esac
		name=$(echo "$m-$pkg" | tr -c 'A-Za-z0-9\n' - | sed 's/--*/-/g; s/-$//')
		step "mutation $m $pkg"
		# shellcheck disable=SC2086
		(cd "$m" && gremlins unleash "$pkg" ${exclude:+-E "$exclude"} $MUTATION_FLAGS --workers "$MUTATION_WORKERS" \
			--timeout-coefficient "$MUTATION_TIMEOUT_COEFFICIENT" --output "$ROOT/$MUTATION_DIR/$name.json" \
			--threshold-efficacy "$MUTATION_MIN_EFFICACY") || failed="$failed $m:$pkg"
	done
	if [ -n "$failed" ]; then
		echo "error: test efficacy is below ${MUTATION_MIN_EFFICACY}% in:$failed" >&2
		exit 1
	fi
}

# Commit message format from standards/git-workflow.md: <type>[(<scope>)]: <description>, the description up to 72
# characters. Only the form is checked; lower case, imperative mood and the meaning are left to the reviewer.
COMMIT_TYPES="feat|fix|refactor|test|docs|chore|ci"
COMMIT_SCOPES="subscription|tracking|notification|shared|libs|deployments"
COMMIT_DESCRIPTION_MAX=72

# check_subject SUBJECT WHERE: fails when SUBJECT is not in the commit format; WHERE names it in the error.
check_subject() {
	subject=$1 where=$2
	description=${subject#*: }
	if ! printf '%s\n' "$subject" | grep -Eq "^($COMMIT_TYPES)(\(($COMMIT_SCOPES)\))?: [^ ]" ||
		[ "${#description}" -gt "$COMMIT_DESCRIPTION_MAX" ]; then
		echo "error: $where: \"$subject\"" >&2
		echo "  expected <type>(<scope>): <description>; type: $COMMIT_TYPES; optional scope: $COMMIT_SCOPES;" >&2
		echo "  description up to $COMMIT_DESCRIPTION_MAX characters (standards/git-workflow.md)" >&2
		return 1
	fi
}

# commit-msg FILE: the commit-msg hook. The subject is the first line that is neither empty nor a git comment.
# A merge commit made by git keeps its generated subject and is not checked.
cmd_commit_msg() {
	[ -n "${1:-}" ] || {
		echo "usage: sh scripts/check.sh commit-msg <message-file>" >&2
		exit 2
	}
	subject=$(grep -v '^#' "$1" | grep -m 1 -v '^[[:space:]]*$' || true)
	case "$subject" in Merge\ *) return ;; esac
	check_subject "$subject" "commit message" || exit 1
}

# commits BASE HEAD: every commit of BASE..HEAD except merges, and the pull request title when PR_TITLE is set.
# CI passes the range of the pull request or of the push.
cmd_commits() {
	[ -n "${2:-}" ] || {
		echo "usage: sh scripts/check.sh commits <base> <head>" >&2
		exit 2
	}
	failed=0
	step "commit messages $1..$2"
	for sha in $(git rev-list --no-merges "$1..$2"); do
		check_subject "$(git log -1 --format=%s "$sha")" "commit $(git rev-parse --short "$sha")" || failed=1
	done
	if [ -n "${PR_TITLE:-}" ]; then
		step "pull request title"
		check_subject "$PR_TITLE" "pull request title" || failed=1
	fi
	[ "$failed" -eq 0 ] || exit 1
	echo "commit messages are in the format"
}

# migration_error FILE MESSAGE
migration_error() {
	echo "error: $1: $2" >&2
	migrations_failed=1
}

# sql_of FILE: the SQL of FILE without -- comments, so a comment does not trip the checks.
sql_of() { sed 's/--.*//' "$1"; }

# migrations: the rules of docs/spec/delivery.md (ADR-0014) that a pattern can check.
#   migrations/              structural changes only: from 000002 no index and no data change, whose time grows with
#                            the table; 000001 runs on an empty database and is the exception
#   migrations/background/   every index is built and dropped CONCURRENTLY, one statement per such file, since
#                            CONCURRENTLY cannot run in a transaction
#   both                     every up has its down
cmd_migrations() {
	migrations_failed=0
	for s in subscription tracking; do
		dir=services/$s/migrations
		step "migration rules $s"
		for f in "$dir"/*.up.sql "$dir"/background/*.up.sql; do
			[ -e "$f" ] || continue
			down=${f%.up.sql}.down.sql
			[ -e "$down" ] || migration_error "$f" "has no ${down##*/}"
		done
		for f in "$dir"/*.up.sql; do
			case "${f##*/}" in 000001_*) continue ;; esac
			if sql_of "$f" | grep -Eiq 'CREATE[[:space:]]+(UNIQUE[[:space:]]+)?INDEX'; then
				migration_error "$f" "an index is built in migrations/background/ with CREATE INDEX CONCURRENTLY"
			fi
			if sql_of "$f" | grep -Eiq '^[[:space:]]*(UPDATE|DELETE|INSERT)[[:space:]]'; then
				migration_error "$f" "a data change goes to migrations/background/, in batches"
			fi
		done
		for f in "$dir"/background/*.sql; do
			[ -e "$f" ] || continue
			if sql_of "$f" | grep -Eio '(CREATE[[:space:]]+(UNIQUE[[:space:]]+)?|DROP[[:space:]]+)INDEX([[:space:]]+CONCURRENTLY)?' |
				grep -viq CONCURRENTLY; then
				migration_error "$f" "an index is created and dropped CONCURRENTLY, so writes to the table go on"
			fi
			if sql_of "$f" | grep -iq CONCURRENTLY && [ "$(sql_of "$f" | tr -cd ';' | wc -c)" -gt 1 ]; then
				migration_error "$f" "a CONCURRENTLY statement is alone in its file: it cannot run in a transaction"
			fi
		done
	done
	[ "$migrations_failed" -eq 0 ] || exit 1
	echo "migrations follow the rules"
}

# Images are tagged $IMAGE_PREFIX-<service>:<commit>; CI sets the prefix to the registry path before publishing.
IMAGE_PREFIX=${IMAGE_PREFIX:-reponotifier}

# images: builds the Docker image of every service from the one Dockerfile; nothing is pushed.
cmd_images() {
	need docker
	version=$(commit)
	for s in $SERVICES; do
		step "image $s ($version)"
		docker build --build-arg SERVICE="$s" --build-arg COMMIT="$version" \
			-t "$IMAGE_PREFIX-$s:$version" .
	done
}

# publish: builds the images and pushes each with two tags: :<commit>, immutable, which /version reports and a rollback
# pins, and :main, which moves to the newest commit and which the staging agent watches (ADR-0011). Only CI runs it, on
# main, after every required check passed; IMAGE_PREFIX is the registry path and docker is already logged in.
cmd_publish() {
	case "$IMAGE_PREFIX" in */*) ;; *)
		echo "error: IMAGE_PREFIX must be a registry path such as ghcr.io/<owner>/reponotifier" >&2
		exit 1
		;;
	esac
	cmd_images
	version=$(commit)
	for s in $SERVICES; do
		image=$IMAGE_PREFIX-$s
		step "push $image:$version and :main"
		docker push "$image:$version"
		docker tag "$image:$version" "$image:main"
		docker push "$image:main"
	done
}

E2E_GITHUB_PORT=18099

# e2e_run api|web: the Playwright tests of the API, or those of the web page (tag @browser) in Chromium.
e2e_run() {
	need node
	need npm
	step "install Playwright"
	(cd e2e && npm ci --no-audit --no-fund)
	if [ "$1" = web ]; then
		step "install Chromium"
		(cd e2e && npx playwright install chromium)
	fi

	fake_github_pid=""
	trap 'kill "$fake_github_pid" 2>/dev/null || true; stack_down' EXIT INT TERM
	step "start the fake GitHub on :$E2E_GITHUB_PORT"
	# bin/ does not exist on a clean checkout until the services are built; the log would fail to open and node would not start.
	mkdir -p "$BIN"
	E2E_GITHUB_PORT=$E2E_GITHUB_PORT node e2e/fake-github.mjs >"$BIN/fake-github.log" 2>&1 &
	fake_github_pid=$!
	tries=0
	until fetch "http://127.0.0.1:$E2E_GITHUB_PORT/__calls" >/dev/null 2>&1; do
		tries=$((tries + 1))
		if [ "$tries" -ge 20 ]; then
			echo "error: the fake GitHub did not start; log:" >&2
			cat "$BIN/fake-github.log" >&2
			exit 1
		fi
		sleep 0.5
	done

	# Every test sends its own X-Forwarded-For, so the tests do not share a rate limit; 127.0.0.1 is the trusted proxy.
	STACK_GITHUB_API_URL="http://127.0.0.1:$E2E_GITHUB_PORT" STACK_RATE_LIMIT=5-M STACK_TRUSTED_PROXIES=127.0.0.1 stack_up

	step "run the Playwright tests ($1)"
	(cd e2e && \
		E2E_BROWSER=$([ "$1" = web ] && echo 1 || true) \
		E2E_BASE_URL="http://127.0.0.1:$SMOKE_PORT_subscription" E2E_API_KEY="$SMOKE_API_KEY" \
		E2E_GITHUB_URL="http://127.0.0.1:$E2E_GITHUB_PORT" E2E_RATE_LIMIT=5 \
		E2E_SUBSCRIPTION_DB="$SMOKE_DB_subscription" E2E_TRACKING_DB="$SMOKE_DB_tracking" \
		npx playwright test)
}

cmd_e2e() { e2e_run api; }

cmd_e2e_web() { e2e_run web; }

# The load environment (docs/spec/performance.md, ADR-0017): the images of the current commit on Docker Compose with
# fixed CPU and memory limits, started from scratch for every run. The settings live in load/.env (load/.env.example),
# which is read as text and never executed; the GitHub token in it is passed on stdin and never printed.
LOAD_PROJECT=reponotifier-load
LOAD_HTTP_PORT=${LOAD_HTTP_PORT:-18180}
LOAD_URL=http://127.0.0.1:$LOAD_HTTP_PORT
LOAD_REPEATS=${LOAD_REPEATS:-5}
LOAD_RATE=${LOAD_RATE:-20}
LOAD_WARMUP_S=${LOAD_WARMUP_S:-30}
LOAD_DURATION_S=${LOAD_DURATION_S:-180}
LOAD_L3_RATE=${LOAD_L3_RATE:-1}
# Five steps of a minute each (load/k6/load.ts).
LOAD_STRESS_S=300
# A scenario whose p95 varies more than this between repeats makes the run noisy.
LOAD_NOISY_CV=10
PPROF_PORT_subscription=16060
PPROF_PORT_tracking=16061
LIGHTHOUSE_VERSION=13.7.0
LIGHTHOUSE_RUNS=${LIGHTHOUSE_RUNS:-3}

lc() { docker compose -p "$LOAD_PROJECT" --env-file load/.env -f docker-compose.yml -f load/compose.load.yaml "$@"; }

# load_setting KEY: the value of KEY in load/.env.
load_setting() { sed -n "s/^$1=//p" load/.env | tail -n 1 | tr -d '\r"'; }

load_require_env() {
	need docker
	need curl
	[ -f load/.env ] || {
		echo "error: load/.env is missing; copy load/.env.example to load/.env and fill it in" >&2
		exit 1
	}
}

load_require_token() {
	[ -n "$(load_setting GITHUB_TOKEN)" ] || {
		echo "error: GITHUB_TOKEN in load/.env is empty: scenario L3 checks new repositories on the real GitHub" >&2
		exit 1
	}
}

# load_github_budget REQUESTS: fails unless the token has REQUESTS GitHub requests left in the current hour.
load_github_budget() {
	body=$(printf 'Authorization: Bearer %s\n' "$(load_setting GITHUB_TOKEN)" |
		curl -fsS --max-time 10 -H @- https://api.github.com/rate_limit) || {
		echo "error: GitHub did not answer /rate_limit; check GITHUB_TOKEN in load/.env" >&2
		exit 1
	}
	core=$(printf '%s' "$body" | tr -d ' \n' | grep -o '"core":{[^}]*}')
	remaining=$(printf '%s' "$core" | grep -o '"remaining":[0-9]*' | cut -d: -f2)
	reset=$(printf '%s' "$core" | grep -o '"reset":[0-9]*' | cut -d: -f2)
	echo "GitHub requests left this hour: ${remaining:-?}; the run needs $1"
	if [ "${remaining:-0}" -lt "$1" ]; then
		echo "error: not enough GitHub requests; the limit resets at $(date -d "@$reset" 2>/dev/null || echo "$reset")" >&2
		exit 1
	fi
}

# load_require_repos COUNT: fails unless load/data/repos.txt has COUNT repositories, so no L3 request repeats one.
load_require_repos() {
	pool=$(grep -cv '^[[:space:]]*\(#\|$\)' load/data/repos.txt 2>/dev/null || true)
	if [ "${pool:-0}" -lt "$1" ]; then
		echo "error: load/data/repos.txt has ${pool:-0} repositories, the run needs $1; run sh load/data/fetch-repos.sh" >&2
		exit 1
	fi
}

load_down() { lc --profile k6 down -v --remove-orphans >/dev/null 2>&1 || true; }

# load_psql SERVICE USER DB [psql args...]: psql in a database container; SQL comes on stdin or in the arguments.
load_psql() {
	service=$1 user=$2 db=$3
	shift 3
	lc exec -T "$service" psql -X -v ON_ERROR_STOP=1 -q -U "$user" -d "$db" "$@"
}

# load_up seed|empty: starts the environment from scratch: databases, blocking migrations, the seed (for seed), the
# background migrations, ANALYZE, then the services, and checks that /version reports $COMMIT.
load_up() {
	load_down
	step "start PostgreSQL and Redis"
	lc up -d --wait postgres-subscription postgres-tracker redis
	step "blocking migrations"
	lc run --rm --no-deps -T subscription migrate
	lc run --rm --no-deps -T tracking migrate
	if [ "$1" = seed ]; then
		step "seed (docs/spec/performance.md, Дані)"
		load_psql postgres-subscription subscription subscription_db <load/seed/subscription.sql >/dev/null
		load_psql postgres-tracker tracker tracker_db <load/seed/tracking.sql >/dev/null
	fi
	step "background migrations and ANALYZE"
	lc run --rm --no-deps -T subscription migrate --background
	lc run --rm --no-deps -T tracking migrate --background
	load_psql postgres-subscription subscription subscription_db -c ANALYZE
	load_psql postgres-tracker tracker tracker_db -c ANALYZE
	step "start the services ($COMMIT)"
	lc up -d --wait subscription tracking
	body=$(fetch "$LOAD_URL/version")
	case "$body" in
	*"\"$COMMIT\""*) echo "/version -> $COMMIT" ;;
	*)
		echo "error: subscription reports $body, expected version $COMMIT" >&2
		exit 1
		;;
	esac
}

# load_prepare KIND: the commit, the report directory and the images; KIND is load, profile or lighthouse.
load_prepare() {
	COMMIT=$(commit)
	export COMMIT
	report=reports/$1/$COMMIT
	rm -rf "$report"
	mkdir -p "$report"
	export LOAD_REPORT_DIR="./$report" LOAD_HTTP_PORT LOAD_RATE LOAD_WARMUP_S LOAD_DURATION_S LOAD_L3_RATE
	if [ -n "$(git status --porcelain 2>/dev/null)" ]; then
		echo "warning: the working tree has uncommitted changes; the images contain them, /version shows only $COMMIT" >&2
	fi
	cmd_images
}

# load_env_txt FILE PROFILE REPEATS: what the numbers depend on, written next to them.
load_env_txt() {
	{
		echo "commit: $COMMIT"
		echo "working tree: $(git status --porcelain 2>/dev/null | wc -l | tr -d ' ') changed files"
		echo "date: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
		echo "profile: $2; repeats: $3"
		echo "rates: L1+L2+L4+L5 $LOAD_RATE/s (50/25/15/10%), L3 $LOAD_L3_RATE/s"
		echo "phases: warm-up ${LOAD_WARMUP_S}s, steady ${LOAD_DURATION_S}s (stress: 5 steps of 60s, 20..320/s)"
		echo "docker: $(docker info --format '{{.ServerVersion}}; {{.OperatingSystem}}; kernel {{.KernelVersion}}; {{.NCPU}} CPUs; {{.MemTotal}} bytes')"
		# One argument for sh -c: Git Bash rewrites a bare /proc/... argument of docker into a Windows path.
		echo "cpu: $(lc exec -T postgres-subscription sh -c "grep -m 1 'model name' /proc/cpuinfo" | sed 's/.*: //')"
		echo "limits: subscription, tracking 1 CPU 512m; PostgreSQL x2 1 CPU 1g; Redis 0.5 CPU 256m; k6 1 CPU 1g"
		echo "k6: $(grep -o 'grafana/k6:[0-9.]*' load/compose.load.yaml)"
	} >"$1"
}

# load_k6 RUN: one k6 run of $LOAD_PROFILE; RUN names its files in the report.
load_k6() {
	step "k6 $LOAD_PROFILE profile: $1"
	export LOAD_RUN=$1
	lc --profile k6 run --rm --no-deps -T k6 run --quiet k6/load.ts
}

# load_summary DIR: the median of every percentile over the repeats in DIR/run-*.tsv, its spread and the coefficient of
# variation of p95, written to DIR/summary.md.
load_summary() {
	awk -v noisy="$LOAD_NOISY_CV" -v commit="$COMMIT" -v envfile="$1/env.txt" '
		FNR == 1 { run++; next }
		{
			s = $1
			if (!(s in seen)) { seen[s] = 1; order[++n] = s }
			k = ++count[s]
			p50[s, k] = $3; p95[s, k] = $4; p99[s, k] = $5; mx[s, k] = $6
			req[s, k] = $7; fail[s, k] = $8; chk[s, k] = $9; t429[s] += $10; t503[s] += $11
			perrun[s, run] = $4
		}
		function median(a, s, c,    i, j, v, tmp) {
			for (i = 1; i <= c; i++) tmp[i] = a[s, i] + 0
			for (i = 2; i <= c; i++) { v = tmp[i]; j = i - 1; while (j > 0 && tmp[j] > v) { tmp[j + 1] = tmp[j]; j-- } tmp[j + 1] = v }
			return c % 2 ? tmp[(c + 1) / 2] : (tmp[c / 2] + tmp[c / 2 + 1]) / 2
		}
		END {
			print "# Навантаження: базовий профіль, " commit
			print ""
			while ((getline line < envfile) > 0) print "- " line
			print ""
			print "Медіана за " run " повторами; у дужках — min–max p95 між повторами. CV — коефіцієнт варіації p95."
			print ""
			print "| Сценарій | p50, мс | p95, мс | p99, мс | max, мс | CV p95 | запитів | помилок | не пройшли перевірку | 429 | 503 |"
			print "|---|---|---|---|---|---|---|---|---|---|---|"
			for (i = 1; i <= n; i++) {
				s = order[i]; c = count[s]
				lo = hi = p95[s, 1]; sum = sq = 0
				for (j = 1; j <= c; j++) {
					v = p95[s, j] + 0; sum += v; sq += v * v
					if (v < lo) lo = v
					if (v > hi) hi = v
				}
				mean = sum / c; sd = sq / c - mean * mean; sd = sd > 0 ? sqrt(sd) : 0
				cv = mean > 0 ? 100 * sd / mean : 0
				flag = cv > noisy ? " (шумно)" : ""
				if (cv > noisy) noisyrun = 1
				printf "| %s | %.1f | %.1f (%.1f–%.1f) | %.1f | %.1f | %.1f%%%s | %d | %.2f%% | %.2f%% | %d | %d |\n", \
					s, median(p50, s, c), median(p95, s, c), lo, hi, median(p99, s, c), median(mx, s, c), cv, flag, \
					median(req, s, c), 100 * median(fail, s, c), 100 * median(chk, s, c), t429[s], t503[s]
			}
			print ""
			printf "p95 кожного повтору, мс:\n\n| Сценарій |"
			for (r = 1; r <= run; r++) printf " %d |", r
			printf "\n|---|"
			for (r = 1; r <= run; r++) printf "---|"
			print ""
			for (i = 1; i <= n; i++) {
				s = order[i]; printf "| %s |", s
				for (r = 1; r <= run; r++) printf " %s |", perrun[s, r]
				print ""
			}
			if (noisyrun) { print ""; print "**Прогін шумний:** CV p95 щонайменше одного сценарію понад " noisy "%; причину треба знайти до висновків." }
		}
	' $(ls "$1"/run-*.tsv | sort -t- -k2 -n) >"$1/summary.md"
	echo "report: $1/summary.md"
	cat "$1/summary.md"
}

# load_stress_summary DIR: p95 and errors of every scenario on every step, and the first step past the limits.
load_stress_summary() {
	awk -v commit="$COMMIT" '
		NR == 1 { next }
		{ s = $1; t = $2; if (!(s in seen)) { seen[s] = 1; order[++n] = s }; if (t > steps) steps = t
		  p95[s, t] = $4; fail[s, t] = $8 }
		END {
			split("20 40 80 160 320", rate, " ")
			print "# Навантаження: стрес-профіль, " commit
			print ""
			print "p95, мс / частка помилок на кожному ступені (сумарна частота L1+L2+L4+L5; L3 — 1 запит/с)."
			print ""
			printf "| Сценарій |"; for (t = 1; t <= steps; t++) printf " %s/с |", rate[t]; print ""
			printf "|---|"; for (t = 1; t <= steps; t++) printf "---|"; print ""
			for (i = 1; i <= n; i++) {
				s = order[i]; printf "| %s |", s
				for (t = 1; t <= steps; t++) {
					if ((s, t) in p95) {
						printf " %.0f / %.2f%% |", p95[s, t], 100 * fail[s, t]
						if (!limit && (p95[s, t] > 1000 || fail[s, t] > 0.01)) { limit = t; first = s }
					} else printf " — |"
				}
				print ""
			}
			print ""
			if (limit) print "Межа: ступінь " rate[limit] "/с — першим p95 > 1 с або помилок > 1% дав сценарій " first "."
			else print "Межу не досягнуто: на всіх ступенях p95 ≤ 1 с і помилок ≤ 1%."
		}
	' "$1/stress.tsv" >"$1/stress.md"
	echo "report: $1/stress.md"
	cat "$1/stress.md"
}

# load: make load [PROFILE=stress]. The base profile runs LOAD_REPEATS times, each on a fresh environment.
cmd_load() {
	profile=${1:-base}
	case "$profile" in
	base) repeats=$LOAD_REPEATS l3=$((LOAD_L3_RATE * (LOAD_WARMUP_S + LOAD_DURATION_S) + 10)) ;;
	stress) repeats=1 l3=$((LOAD_L3_RATE * LOAD_STRESS_S)) ;;
	*)
		echo "error: unknown load profile '$profile'; use base or stress" >&2
		exit 2
		;;
	esac
	load_require_env
	load_require_token
	load_require_repos "$l3"
	# A new repository costs two GitHub requests: HEAD /repos/<name> and the latest release.
	load_github_budget $((2 * l3 * repeats))
	export LOAD_PROFILE=$profile PPROF_ADDR=
	load_prepare load
	trap load_down EXIT INT TERM

	i=1
	while [ "$i" -le "$repeats" ]; do
		load_up seed
		[ "$i" -gt 1 ] || load_env_txt "$report/env.txt" "$profile" "$repeats"
		if [ "$profile" = stress ]; then load_k6 stress; else load_k6 "run-$i"; fi
		i=$((i + 1))
	done
	load_down
	if [ "$profile" = stress ]; then load_stress_summary "$report"; else load_summary "$report"; fi
}

# pprof_get SERVICE PATH FILE [SECONDS]: saves one profiler endpoint of SERVICE.
pprof_get() {
	eval "port=\$PPROF_PORT_$1"
	curl -fsS --max-time "$((${4:-0} + 30))" -o "$3" "http://127.0.0.1:$port$2" ||
		echo "warning: $1 $2 failed" >&2
}

# profile_snapshot DIR NAME: goroutines and /debug/vars of both services at one moment.
profile_snapshot() {
	for s in subscription tracking; do
		pprof_get "$s" "/debug/pprof/goroutine?debug=1" "$1/$s-goroutines-$2.txt"
		pprof_get "$s" /debug/vars "$1/$s-vars-$2.json"
	done
}

# profile: one base run with the profiler on; in the middle of the steady phase the CPU and wall-clock profiles of
# both services over the same 30 seconds, then the heap, block and mutex profiles, the database statistics, the plans
# of the API queries and the container usage (docs/spec/performance.md, "Процесор проти очікування", "Пам'ять", "База").
cmd_profile() {
	load_require_env
	load_require_token
	l3=$((LOAD_L3_RATE * (LOAD_WARMUP_S + LOAD_DURATION_S) + 10))
	load_require_repos "$l3"
	load_github_budget $((2 * l3))
	export LOAD_PROFILE=base PPROF_ADDR=:6060
	load_prepare profile
	stats_pid=""
	trap 'kill "$stats_pid" 2>/dev/null || true; load_down' EXIT INT TERM

	load_up seed
	load_env_txt "$report/env.txt" "base, profiled" 1
	for db in "postgres-subscription subscription subscription_db" "postgres-tracker tracker tracker_db"; do
		# shellcheck disable=SC2086
		load_psql $db <load/tables.sql >"$report/tables-before-${db%% *}.txt"
	done

	window=30
	[ "$LOAD_DURATION_S" -ge 60 ] || window=$((LOAD_DURATION_S / 2))
	lead=$(((LOAD_DURATION_S - window) / 2))

	(while :; do
		docker stats --no-stream --format '{{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}' 2>/dev/null |
			grep "^$LOAD_PROJECT-" | sed "s/^/$(date +%s)\t/"
		sleep 1
	done) >"$report/docker-stats.tsv" &
	stats_pid=$!

	export LOAD_RUN=run
	lc --profile k6 run --rm --no-deps -T k6 run --quiet k6/load.ts >"$report/k6.txt" 2>&1 &
	k6_pid=$!

	sleep "$LOAD_WARMUP_S"
	step "steady phase: reset pg_stat_statements, first snapshot"
	load_psql postgres-subscription subscription subscription_db -c 'SELECT pg_stat_statements_reset()' >/dev/null
	load_psql postgres-tracker tracker tracker_db -c 'SELECT pg_stat_statements_reset()' >/dev/null
	profile_snapshot "$report" start

	sleep "$lead"
	step "CPU and wall-clock profiles over the same ${window}s"
	profile_pids=""
	for s in subscription tracking; do
		pprof_get "$s" "/debug/pprof/profile?seconds=$window" "$report/$s-cpu.pprof" "$window" &
		profile_pids="$profile_pids $!"
		pprof_get "$s" "/debug/fgprof?seconds=$window&format=pprof" "$report/$s-wall.pprof" "$window" &
		profile_pids="$profile_pids $!"
	done
	# shellcheck disable=SC2086
	wait $profile_pids
	profile_snapshot "$report" middle

	rest=$((LOAD_DURATION_S - lead - window - 5))
	[ "$rest" -le 0 ] || sleep "$rest"
	step "end of the steady phase: heap, block, mutex, last snapshot"
	for s in subscription tracking; do
		pprof_get "$s" /debug/pprof/heap "$report/$s-heap.pprof"
		pprof_get "$s" /debug/pprof/block "$report/$s-block.pprof"
		pprof_get "$s" /debug/pprof/mutex "$report/$s-mutex.pprof"
	done
	profile_snapshot "$report" end

	wait "$k6_pid" || {
		echo "error: k6 failed; see $report/k6.txt" >&2
		exit 1
	}
	kill "$stats_pid" 2>/dev/null || true

	step "database: statements, tables, plans"
	load_psql postgres-subscription subscription subscription_db <load/statements.sql >"$report/statements-subscription.txt"
	load_psql postgres-tracker tracker tracker_db <load/statements.sql >"$report/statements-tracking.txt"
	for db in "postgres-subscription subscription subscription_db" "postgres-tracker tracker tracker_db"; do
		# shellcheck disable=SC2086
		load_psql $db <load/tables.sql >"$report/tables-after-${db%% *}.txt"
	done
	load_psql postgres-subscription subscription subscription_db <load/explain.sql >"$report/explain-subscription.txt"

	# The peak CPU and memory of every container over the run.
	awk -F '\t' '
		{ name = $2; cpu = $3 + 0; mem = $4; sub(/ \/.*/, "", mem)
		  v = mem + 0; if (mem ~ /GiB/) v *= 1024; else if (mem ~ /KiB/) v /= 1024; else if (mem ~ /[0-9]B$/) v /= 1048576
		  if (cpu > maxcpu[name]) maxcpu[name] = cpu; if (v > maxmem[name]) maxmem[name] = v; seen[name] = 1 }
		END { print "container\tpeak_cpu_percent\tpeak_mem_mib"; for (n in seen) printf "%s\t%.1f\t%.1f\n", n, maxcpu[n], maxmem[n] }
	' "$report/docker-stats.tsv" >"$report/docker-stats-peak.tsv"

	load_down
	echo
	echo "report: $report"
	cat "$report/k6.txt"
	echo "view a profile: go tool pprof -http=: $report/subscription-wall.pprof"
}

# lighthouse: Lighthouse on the web page, LIGHTHOUSE_RUNS times on the mobile and the desktop preset, the median
# checked against the limits of NFR-26 (docs/spec/performance.md, "Веб-сторінка"). Needs Node.js and Chrome.
cmd_lighthouse() {
	load_require_env
	need node
	need npx
	export LOAD_PROFILE=base PPROF_ADDR=
	load_prepare lighthouse
	trap load_down EXIT INT TERM
	load_up empty

	for preset in mobile desktop; do
		i=1
		while [ "$i" -le "$LIGHTHOUSE_RUNS" ]; do
			step "Lighthouse $preset $i/$LIGHTHOUSE_RUNS"
			out="$report/$preset-$i"
			preset_flag=""
			[ "$preset" = mobile ] || preset_flag="--preset=$preset"
			# On Windows Lighthouse may fail to remove the temporary Chrome profile after the report is written; the
			# run counts when the report exists.
			# shellcheck disable=SC2086
			npx --yes "lighthouse@$LIGHTHOUSE_VERSION" "http://localhost:$LOAD_HTTP_PORT/" $preset_flag --quiet \
				--only-categories=performance,accessibility,best-practices --output=json --output=html \
				--output-path="$out" --chrome-flags="--headless=new" || true
			[ -s "$out.report.json" ] || {
				echo "error: Lighthouse wrote no report for $preset $i" >&2
				exit 1
			}
			i=$((i + 1))
		done
	done
	load_down
	node load/lighthouse.mjs "$report" "$COMMIT"
}

case "${1:-}" in
fmt) cmd_fmt ;;
fmt-check) cmd_fmt_check ;;
lint) cmd_lint ;;
arch) cmd_arch ;;
unit) cmd_unit ;;
integration) cmd_integration ;;
test) cmd_test ;;
build) cmd_build ;;
generate) cmd_generate ;;
generate-check) cmd_generate_check ;;
smoke) cmd_smoke ;;
cover) cmd_cover ;;
cover-unit) cmd_cover_unit ;;
mutation) cmd_mutation ;;
e2e) cmd_e2e ;;
e2e-web) cmd_e2e_web ;;
images) cmd_images ;;
publish) cmd_publish ;;
commit-msg) cmd_commit_msg "${2:-}" ;;
commits) cmd_commits "${2:-}" "${3:-}" ;;
migrations) cmd_migrations ;;
load) cmd_load "${2:-}" ;;
profile) cmd_profile ;;
lighthouse) cmd_lighthouse ;;
*)
	echo "usage: sh scripts/check.sh <fmt|fmt-check|lint|arch|unit|integration|test|cover|cover-unit|mutation|build|generate|generate-check|smoke|e2e|e2e-web|images|publish|commit-msg|commits|migrations|load|profile|lighthouse>" >&2
	exit 2
	;;
esac
