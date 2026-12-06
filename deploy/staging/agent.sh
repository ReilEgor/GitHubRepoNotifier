#!/usr/bin/env bash
# One pass of the staging deploy agent (ADR-0011, ADR-0012). systemd runs it every minute (reponotifier-deploy.timer)
# from /srv/reponotifier, next to compose.yaml and .env. It makes only outbound requests, to the registry.
#
# A pass:
#   1. finds the target commit: PIN_SHA from .env if set (rollback), else the commit :main was built from;
#   2. does nothing if every service already runs it, or if it already failed once (.failed);
#   3. per service, tracking first (subscription calls it): starts the new copy (green) next to the running one (blue)
#      and waits up to READY_TIMEOUT for Docker to report it healthy. Traefik routes to it from that moment. Then blue
#      is stopped. If green does not turn healthy, green is removed, blue never stopped, and the pass ends as failed;
#   4. applies the background migrations in a one-off container; a failure there is logged and the deploy stands.
#
# The commit each service runs is kept in .deploy.env as TAG_<service>; compose.yaml reads it. Output goes to journald:
#   journalctl -u reponotifier-deploy -f
#
# Variables (in .env): IMAGE_PREFIX, PIN_SHA, READY_TIMEOUT (seconds, default 300).
# PULL=0 skips docker pull, to try the agent with images built locally (make images).
set -euo pipefail

cd "$(dirname "$0")"

SERVICES="tracking subscription notification"
MIGRATED="tracking subscription"
STATE=.deploy.env
FAILED=.failed

exec 9>.agent.lock
flock -n 9 || exit 0

set -a
# shellcheck source=/dev/null
. ./.env
set +a
READY_TIMEOUT=${READY_TIMEOUT:-300}
PULL=${PULL:-1}

log() { echo "$*"; }

touch "$STATE"
compose() { docker compose --env-file .env --env-file "$STATE" "$@"; }

# current SERVICE: the commit SERVICE runs, as recorded in the state file.
current() { sed -n "s/^TAG_$1=//p" "$STATE"; }

# set_tag SERVICE SHA: records SHA as the commit of SERVICE (empty SHA removes the record).
set_tag() {
	grep -v "^TAG_$1=" "$STATE" >"$STATE.tmp" || true
	[ -z "$2" ] || echo "TAG_$1=$2" >>"$STATE.tmp"
	mv "$STATE.tmp" "$STATE"
}

pull() { [ "$PULL" = 0 ] || docker pull -q "$1" >/dev/null; }

# target: the commit to run. :main is resolved through the image's revision label, so the deploy uses the immutable
# :<sha> tag and /version, the state file and the registry name the same commit.
target() {
	if [ -n "${PIN_SHA:-}" ]; then
		echo "$PIN_SHA"
		return
	fi
	pull "$IMAGE_PREFIX-subscription:main"
	docker image inspect -f '{{ index .Config.Labels "org.opencontainers.image.revision" }}' \
		"$IMAGE_PREFIX-subscription:main"
}

# wait_healthy CONTAINER...: returns 0 when every container reports healthy within READY_TIMEOUT seconds.
wait_healthy() {
	deadline=$((SECONDS + READY_TIMEOUT))
	for id in "$@"; do
		while :; do
			status=$(docker inspect -f '{{ .State.Health.Status }}' "$id" 2>/dev/null || echo gone)
			[ "$status" = healthy ] && break
			if [ "$SECONDS" -ge "$deadline" ] || [ "$status" = gone ]; then
				log "container $id is $status after ${READY_TIMEOUT}s; its last log lines:"
				docker logs --tail 30 "$id" 2>&1 || true
				return 1
			fi
			sleep 2
		done
	done
}

# deploy SERVICE SHA: blue-green switch of one service to SHA.
deploy() {
	service=$1 sha=$2
	old_tag=$(current "$service")
	blue=$(compose ps -q "$service")
	# Nothing runs: there is no old commit to go back to.
	[ -n "$blue" ] || old_tag=""
	set_tag "$service" "$sha"

	if [ -z "$blue" ]; then
		log "$service: first start on $sha"
		compose up -d --no-deps "$service"
		green=$(compose ps -q "$service")
	else
		log "$service: green $sha next to blue $old_tag"
		# --no-recreate keeps blue on its image; the second copy is created from the new tag.
		compose up -d --no-deps --no-recreate --scale "$service=2" "$service"
		green=$(compose ps -q "$service" | grep -v -F -x "$blue" || true)
	fi

	# shellcheck disable=SC2086
	if ! wait_healthy $green; then
		log "$service: green $sha did not become healthy; removing it, blue $old_tag keeps serving"
		# shellcheck disable=SC2086
		docker rm -f $green >/dev/null
		set_tag "$service" "$old_tag"
		return 1
	fi

	if [ -n "$blue" ]; then
		# Traefik has seen green healthy; a request still on its way to blue is retried on green.
		sleep 5
		log "$service: green is healthy, stopping blue"
		# shellcheck disable=SC2086
		docker stop -t 30 $blue >/dev/null
		# shellcheck disable=SC2086
		docker rm $blue >/dev/null
	fi
	log "$service: on $sha"
}

main() {
	sha=$(target)
	[ -n "$sha" ] || {
		log "no commit label on $IMAGE_PREFIX-subscription:main"
		exit 1
	}

	pending=""
	for s in $SERVICES; do
		[ "$(current "$s")" = "$sha" ] || pending="$pending $s"
	done
	[ -n "$pending" ] || exit 0
	if [ "$(cat "$FAILED" 2>/dev/null)" = "$sha" ]; then
		exit 0
	fi

	log "deploying $sha to:$pending"
	for s in $pending; do pull "$IMAGE_PREFIX-$s:$sha"; done

	# Traefik, the databases and Redis: started once, then left alone. compose.yaml needs every tag to be set.
	for s in $SERVICES; do [ -n "$(current "$s")" ] || set_tag "$s" "$sha"; done
	compose up -d --no-recreate traefik postgres-subscription postgres-tracker redis

	for s in $pending; do
		if ! deploy "$s" "$sha"; then
			echo "$sha" >"$FAILED"
			log "deploy of $sha FAILED at $s; it is not retried until a new commit or PIN_SHA"
			exit 1
		fi
	done
	rm -f "$FAILED"

	for s in $MIGRATED; do
		log "$s: background migrations"
		compose run --rm --no-deps -T "$s" migrate --background ||
			log "$s: background migrations FAILED; the deploy stands, fix and rerun: docker compose run --rm $s migrate --background"
	done
	log "deployed $sha"
}

main
