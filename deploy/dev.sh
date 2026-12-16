#!/usr/bin/env bash
# Dev supervisor for PandaLibrary: native Go backend + Vite hot-reload frontend.
#
#   ./deploy/dev.sh start             stop both, install deps, rebuild stale UI/Go, start OpenList + local services
#   ./deploy/dev.sh stop              stop everything, remove dev artifacts and the OpenList container
#   ./deploy/dev.sh logs [name]       follow logs (backend|frontend|openlist); default both local services
#
# `start` always performs a fresh start and prints URLs plus embedded UI state.
# While the dev servers run, Vite hot-reloads UI edits without a command.
#
# State (pids, logs, compiled binary) lives in deploy/.dev/.
# `stop` deletes deploy/.dev, web/build, .svelte-kit, Paraglide output, and the
# Vite cache. It also removes the OpenList container but keeps deploy/data so
# local libraries survive.
#
# OpenList is the WebDAV bridge for cloud-backup tests. `start` brings it up on
# 127.0.0.1:5244 before the backend and waits until it answers; `stop` removes
# the container, so a finished session never leaves it behind. `logs openlist`
# follows its output. Without Docker the bridge is skipped with a warning and
# the rest of the dev stack still starts.
#
# Browser UI: use http://<host>:5173 (Vite, hot reload).
# Port 8080 redirects browser navigations to Vite so it cannot show stale embedded UI.
#
# Dev hosts run several projects, so a busy port is never fatal: each port is
# probed first and a random free one is used instead (the switch is printed).
# Production runs in a container with pinned ports, so it never hits this path.
#
# Overrides (env):
#   PANDA_DEV_LISTEN=127.0.0.1:8080         backend listen address
#   PANDA_DEV_BASE_URL=http://...           backend public base URL / Vite proxy target
#   PANDA_DATA_DIR=./deploy/data            backend data directory
#   PANDA_DEV_VITE_HOST=0.0.0.0             Vite bind address
#   PANDA_DEV_VITE_PORT=5173                Vite port
#   PANDA_DEV_FRONTEND_PORT=5173            port used for 8080 browser redirects; empty disables
#   PANDA_DEV_TRUSTED_ORIGINS=http://...    extra cookie-protection origins; empty disables (default: localhost + LAN)
#   PANDA_DEV_READY_TIMEOUT=60              seconds to wait for readiness
#
# Any PANDA_* variable can also live in deploy/.env.dev (git-ignored), which is
# sourced before the defaults below. Copy .env.dev.example to start.

set -euo pipefail

ROOT_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
WEB_DIR="$ROOT_DIR/web"
COMPOSE_FILE="$ROOT_DIR/deploy/docker-compose.yml"
RUN_DIR="$ROOT_DIR/deploy/.dev"
LOG_DIR="$RUN_DIR/logs"
BIN="$RUN_DIR/pandalibrary"
DEPS_STAMP="$WEB_DIR/node_modules/.panda-dev-install"

# Optional local overrides. Copy .env.dev.example to .env.dev to point the dev
# server at a cloud bridge; the file is git-ignored and only read by this script.
if [[ -f "$ROOT_DIR/deploy/.env.dev" ]]; then
	set -a
	# shellcheck disable=SC1091
	. "$ROOT_DIR/deploy/.env.dev"
	set +a
fi

LISTEN=${PANDA_DEV_LISTEN:-127.0.0.1:8080}
BASE_URL=${PANDA_DEV_BASE_URL:-}
DATA_DIR=${PANDA_DATA_DIR:-$ROOT_DIR/deploy/data}
VITE_HOST=${PANDA_DEV_VITE_HOST:-0.0.0.0}
VITE_PORT=${PANDA_DEV_VITE_PORT:-5173}
DEV_FRONTEND_PORT=${PANDA_DEV_FRONTEND_PORT-$VITE_PORT}
DEV_FRONTEND_PORT_SET=${PANDA_DEV_FRONTEND_PORT+x}
READY_TIMEOUT=${PANDA_DEV_READY_TIMEOUT:-60}

log() { printf '%s\n' "$*"; }
die() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

mkdir -p "$RUN_DIR" "$LOG_DIR"

# Probe host for the backend health endpoint: a wildcard bind still answers on loopback.
probe_host() {
	local host=${LISTEN%:*} port=${LISTEN##*:}
	if [[ -z $host || $host == "0.0.0.0" || $host == "*" || $host == "::" || $host == "[::]" ]]; then
		host=127.0.0.1
	elif [[ $host == \[*\] ]]; then
		host=${host:1:${#host}-2}
	fi
	printf '%s:%s' "$host" "$port"
}

valid_port() {
	[[ $1 =~ ^[0-9]+$ ]] || return 1
	local n=${1#"${1%%[!0]*}"}
	[[ -n $n ]] || return 1
	((n >= 1 && n <= 65535))
}

# 0 when something already listens on the port (any local address).
port_in_use() {
	local port=$1
	if command -v ss >/dev/null 2>&1; then
		if [[ $(ss -ltn 2>/dev/null | awk -v p="$port" '{ n = split($4, a, ":"); if (n > 1 && a[n] == p) found = 1 } END { print found + 0 }') == 1 ]]; then
			return 0
		fi
	fi
	(exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null
}

# Preferred port when free, otherwise a random free port in the 20000-29999 range.
pick_free_port() {
	local preferred=${1:-} candidate tries=0
	if [[ -n $preferred ]] && ! port_in_use "$preferred"; then
		printf '%s' "$preferred"
		return 0
	fi
	while ((tries < 50)); do
		candidate=$((RANDOM % 10000 + 20000))
		if ! port_in_use "$candidate"; then
			printf '%s' "$candidate"
			return 0
		fi
		tries=$((tries + 1))
	done
	die "no free TCP port found after 50 attempts"
}

# Resolve every dev port before anything starts, so a busy port only shifts the URL.
requested_backend=${LISTEN##*:}
valid_port "$requested_backend" || die "invalid PANDA_DEV_LISTEN '$LISTEN': expected a port in 1-65535"
BACKEND_PORT=$(pick_free_port "$requested_backend") || exit 1
if [[ $BACKEND_PORT != "$requested_backend" ]]; then
	log "backend: $requested_backend is in use, using $BACKEND_PORT"
fi
LISTEN=${LISTEN%:*}:$BACKEND_PORT
PROBE=$(probe_host)
BASE_URL=${BASE_URL:-http://$LISTEN}

requested_vite=$VITE_PORT
valid_port "$requested_vite" || die "invalid PANDA_DEV_VITE_PORT '$VITE_PORT': expected 1-65535"
if [[ $requested_vite == "$BACKEND_PORT" ]]; then
	requested_vite=
	log "frontend: port $BACKEND_PORT is taken by the backend, using a random port"
fi
VITE_PORT=$(pick_free_port "$requested_vite") || exit 1
if [[ -n $requested_vite && $VITE_PORT != "$requested_vite" ]]; then
	log "frontend: $requested_vite is in use, using $VITE_PORT"
fi

if [[ -n $DEV_FRONTEND_PORT_SET ]]; then
	if [[ -n $DEV_FRONTEND_PORT ]]; then
		valid_port "$DEV_FRONTEND_PORT" || die "invalid PANDA_DEV_FRONTEND_PORT '$DEV_FRONTEND_PORT': expected 1-65535"
		requested_dev_frontend=$DEV_FRONTEND_PORT
		if [[ $requested_dev_frontend == "$BACKEND_PORT" ]]; then
			requested_dev_frontend=
		fi
		DEV_FRONTEND_PORT=$(pick_free_port "$requested_dev_frontend") || exit 1
		if [[ -n $requested_dev_frontend && $DEV_FRONTEND_PORT != "$requested_dev_frontend" ]]; then
			log "redirect: $requested_dev_frontend is in use, using $DEV_FRONTEND_PORT"
		fi
	fi
else
	DEV_FRONTEND_PORT=$VITE_PORT
fi

pid_file() { printf '%s/%s.pid' "$RUN_DIR" "$1"; }
log_file() { printf '%s/%s.log' "$LOG_DIR" "$1"; }

detect_lan_ip() {
	local ip
	ip=$(hostname -I 2>/dev/null | tr ' ' '\n' | grep -E '^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$' | head -n 1 || true)
	if [[ -z $ip ]]; then
		ip=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for (i = 1; i <= NF; i++) if ($i == "src") { print $(i + 1); exit }}' || true)
	fi
	printf '%s' "$ip"
}

default_trusted_origins() {
	local origins ip
	origins="http://127.0.0.1:$VITE_PORT,http://localhost:$VITE_PORT,http://[::1]:$VITE_PORT"
	ip=$(detect_lan_ip)
	if [[ -n $ip && $ip != 127.0.0.1 ]]; then
		origins+=",http://$ip:$VITE_PORT"
	fi
	printf '%s' "$origins"
}

if [[ -n ${PANDA_DEV_TRUSTED_ORIGINS+x} ]]; then
	TRUSTED_ORIGINS=$PANDA_DEV_TRUSTED_ORIGINS
elif [[ -n ${PANDA_TRUSTED_ORIGINS+x} ]]; then
	TRUSTED_ORIGINS=$PANDA_TRUSTED_ORIGINS
else
	TRUSTED_ORIGINS=$(default_trusted_origins)
fi

# pgid of a process, empty when gone
pgid_of() {
	local pid=$1 out
	out=$(ps -o pgid= -p "$pid" 2>/dev/null | tr -d ' ' || true)
	printf '%s' "$out"
}

is_running() {
	local name=$1 file pid
	file=$(pid_file "$name")
	[[ -f $file ]] || return 1
	pid=$(<"$file")
	[[ -n $pid ]] || return 1
	kill -0 "$pid" 2>/dev/null
}

pid_of() {
	local file
	file=$(pid_file "$1")
	[[ -f $file ]] && printf '%s' "$(<"$file")"
}

# Run a command in its own session/process group so children (vite, go) die with it.
launch() {
	local name=$1
	shift
	: >"$(log_file "$name")"
	setsid "$@" >>"$(log_file "$name")" 2>&1 &
	local pid=$!
	printf '%s' "$pid" >"$(pid_file "$name")"
}

stop_one() {
	local name=$1 file pid pgid waited=0
	file=$(pid_file "$name")
	if ! is_running "$name"; then
		rm -f "$file"
		log "$name: not running"
		return 0
	fi
	pid=$(<"$file")
	pgid=$(pgid_of "$pid")
	[[ -n $pgid ]] || pgid=$pid
	log "$name: stopping (pid $pid, pgid $pgid)"
	kill -TERM -- "-$pgid" 2>/dev/null || kill -TERM "$pid" 2>/dev/null || true
	while kill -0 "$pid" 2>/dev/null && ((waited < 100)); do
		sleep 0.1
		waited=$((waited + 1))
	done
	if kill -0 "$pid" 2>/dev/null; then
		log "$name: SIGTERM timeout, sending SIGKILL"
		kill -KILL -- "-$pgid" 2>/dev/null || kill -KILL "$pid" 2>/dev/null || true
	fi
	rm -f "$file"
	log "$name: stopped"
}

wait_http() { # url label [name]
	command -v curl >/dev/null || die "curl not found in PATH"
	local url=$1 label=$2 name=${3:-} waited=0
	while ((waited < READY_TIMEOUT * 2)); do
		if curl -fs -o /dev/null --max-time 2 "$url"; then return 0; fi
		if [[ -n $name ]] && ! is_running "$name"; then
			die "$label: process exited during startup, see $(log_file "$name")"
		fi
		sleep 0.5
		waited=$((waited + 1))
	done
	die "$label: not ready after ${READY_TIMEOUT}s, see $(log_file "${name:-$label}")"
}

align_toolchain() {
	# One-time alignment: honor .nvmrc for Node and web/package.json's
	# packageManager for pnpm, so version drift is handled once, not every
	# session. Missing tooling degrades to a warning; it never blocks startup.
	local want_node
	if [[ -f $ROOT_DIR/.nvmrc ]]; then
		want_node=$(tr -d '[:space:]' <"$ROOT_DIR/.nvmrc")
		if [[ -n $want_node ]]; then
			export NVM_DIR=${NVM_DIR:-$HOME/.nvm}
			# shellcheck disable=SC1090
			if [[ -s $NVM_DIR/nvm.sh ]] && . "$NVM_DIR/nvm.sh" >/dev/null 2>&1 &&
				nvm use "$want_node" >/dev/null 2>&1; then
				log "toolchain: node $(node -v 2>/dev/null) (.nvmrc)"
			else
				log "toolchain: node $want_node from .nvmrc unavailable; run 'nvm install $want_node' (continuing)"
			fi
		fi
	fi
	if command -v corepack >/dev/null 2>&1; then
		if corepack enable >/dev/null 2>&1; then
			log "toolchain: corepack enabled (pnpm pinned by web/package.json)"
		else
			log "toolchain: corepack enable failed; using existing pnpm (continuing)"
		fi
	fi
}

ensure_web_deps() {
	command -v pnpm >/dev/null || die "pnpm not found in PATH"
	if [[ ! -d "$WEB_DIR/node_modules" || ! -f $DEPS_STAMP ||
		"$WEB_DIR/package.json" -nt "$DEPS_STAMP" || "$WEB_DIR/pnpm-lock.yaml" -nt "$DEPS_STAMP" ||
		"$WEB_DIR/pnpm-workspace.yaml" -nt "$DEPS_STAMP" ]]; then
		log "web: installing dependencies"
		pnpm --dir "$WEB_DIR" install --frozen-lockfile
		touch "$DEPS_STAMP"
	fi
}

web_build_stale() {
	local build="$WEB_DIR/build/index.html"
	[[ -f $build ]] || return 0
	[[ -n $(find "$WEB_DIR/src" "$WEB_DIR/messages" "$WEB_DIR/static" "$WEB_DIR/scripts" \
		"$WEB_DIR/project.inlang" "$WEB_DIR/package.json" "$WEB_DIR/pnpm-lock.yaml" \
		"$WEB_DIR/pnpm-workspace.yaml" "$WEB_DIR/vite.config.ts" "$WEB_DIR/tsconfig.json" \
		"$DEPS_STAMP" \
		-type f ! -path '*/paraglide/*' ! -path '*/paraglide-dev/*' \
		! -path '*/project.inlang/cache/*' \
		-newer "$build" -print -quit 2>/dev/null) ]]
}

build_web() {
	log "web: building embedded UI"
	pnpm --dir "$WEB_DIR" build
}

start_backend() {
	command -v go >/dev/null || die "go not found in PATH"
	mkdir -p "$DATA_DIR"
	log "backend: building $BIN"
	(cd "$ROOT_DIR" && go build -o "$BIN" ./cmd/pandalibrary)
	log "backend: starting on $LISTEN"
	local args=(serve --data-dir "$DATA_DIR" --listen "$LISTEN" --base-url "$BASE_URL")
	if [[ -n $DEV_FRONTEND_PORT ]]; then
		args+=(--dev-frontend-port "$DEV_FRONTEND_PORT")
	fi
	launch backend env PANDA_TRUSTED_ORIGINS="$TRUSTED_ORIGINS" "$BIN" "${args[@]}"
	wait_http "http://$PROBE/healthz" backend backend
	log "backend: ready  pid $(pid_of backend)  http://$PROBE"
}

start_frontend() {
	command -v pnpm >/dev/null || die "pnpm not found in PATH"
	log "frontend: starting vite on $VITE_HOST:$VITE_PORT"
	launch frontend env VITE_API_PROXY_TARGET="$BASE_URL" \
		pnpm --dir "$WEB_DIR" dev --host "$VITE_HOST" --port "$VITE_PORT"
	wait_http "http://127.0.0.1:$VITE_PORT/" frontend frontend
	log "frontend: ready  pid $(pid_of frontend)  http://127.0.0.1:$VITE_PORT"
}

format_mtime() {
	local file=$1
	[[ -f $file ]] && date -r "$file" '+%Y-%m-%d %H:%M:%S' 2>/dev/null || printf 'missing'
}

print_embedded_status() {
	local build="$WEB_DIR/build/index.html"
	if [[ ! -f $build ]]; then
		log "embedded UI   missing (start builds it)"
	elif web_build_stale; then
		log "embedded UI   STALE (built $(format_mtime "$build")); start rebuilds it"
	else
		log "embedded UI   current (built $(format_mtime "$build"))"
	fi
}

cmd_start() {
	cmd_stop_services
	align_toolchain
	ensure_web_deps
	if web_build_stale; then
		build_web
	else
		log "web: embedded build is current"
	fi
	start_openlist
	start_backend
	start_frontend
	print_status
}

cmd_stop_services() {
	stop_one frontend
	stop_one backend
}

# OpenList is a Docker container, not a local process: the compose project name
# comes from deploy/, matching the container `deploy-openlist-1`.
openlist_compose() {
	command -v docker >/dev/null || die "docker not found in PATH"
	docker compose -f "$COMPOSE_FILE" --profile cloud "$@"
}

openlist_running() {
	command -v docker >/dev/null 2>&1 || return 1
	local id
	id=$(openlist_compose ps -q openlist 2>/dev/null) || return 1
	[[ -n $id ]]
}

wait_openlist() {
	command -v curl >/dev/null 2>&1 || return 1
	local waited=0
	while ((waited < 60)); do
		if curl -fs -o /dev/null --max-time 2 http://127.0.0.1:5244/; then return 0; fi
		sleep 0.5
		waited=$((waited + 1))
	done
	return 1
}

start_openlist() {
	if ! command -v docker >/dev/null 2>&1; then
		log "openlist: docker not found, skipping WebDAV bridge"
		return 0
	fi
	log "openlist: starting WebDAV bridge"
	if ! openlist_compose up -d openlist; then
		log "openlist: failed to start; continuing without the bridge"
		return 0
	fi
	if wait_openlist; then
		log "openlist: ready  http://127.0.0.1:5244"
	else
		log "openlist: started but not answering at http://127.0.0.1:5244"
	fi
}

stop_openlist() {
	if ! command -v docker >/dev/null 2>&1; then
		log "openlist: docker not found, skipping container cleanup"
		return 0
	fi
	log "openlist: stopping and removing bridge container (if any)"
	openlist_compose rm -sf openlist || log "openlist: cleanup failed (continuing)"
}

cmd_stop() {
	cmd_stop_services
	stop_openlist
	rm -rf "$RUN_DIR" "$WEB_DIR/build" "$WEB_DIR/.svelte-kit" \
		"$WEB_DIR/src/lib/paraglide" "$WEB_DIR/src/lib/paraglide-dev" \
		"$WEB_DIR/project.inlang/cache" "$WEB_DIR/node_modules/.vite"
	log "removed generated dev artifacts; data kept in $DATA_DIR"
}

print_status() {
	local name state lan
	for name in backend frontend; do
		if is_running "$name"; then
			state="running pid $(pid_of "$name")"
		else
			state=stopped
		fi
		printf '%-9s %s\n' "$name:" "$state"
	done
	if openlist_running; then
		state="running  http://127.0.0.1:5244"
	else
		state=stopped
	fi
	printf '%-9s %s\n' "openlist:" "$state"
	log ""
	log "UI (hot reload)  http://127.0.0.1:$VITE_PORT"
	lan=$(detect_lan_ip)
	if [[ -n $lan && $lan != 127.0.0.1 ]]; then
		log "LAN UI           http://$lan:$VITE_PORT"
	fi
	log "API              http://$PROBE   (data: $DATA_DIR)"
	log "proxy            /api,/opds,/kosync -> $BASE_URL"
	if [[ -n $DEV_FRONTEND_PORT ]]; then
		log "$BACKEND_PORT UI redirects browser navigations to http://<same-host>:$DEV_FRONTEND_PORT"
	fi
	log "trusted origins  $TRUSTED_ORIGINS"
	log "toolchain        node $(node -v 2>/dev/null || echo '?')  pnpm $(cd "$WEB_DIR" && pnpm -v 2>/dev/null || echo '?')"
	print_embedded_status
	log "logs             $(log_file backend) , $(log_file frontend)"
}

cmd_logs() {
	local name=${1:-}
	local files=()
	case "$name" in
		"") files=("$(log_file backend)" "$(log_file frontend)") ;;
		backend | frontend) files=("$(log_file "$name")") ;;
		openlist)
			openlist_compose logs -f --tail 40 openlist
			return 0
			;;
		*) die "unknown log target '$name' (backend|frontend|openlist)" ;;
	esac
	touch "${files[@]}"
	tail -n 40 -f "${files[@]}"
}

usage() {
	awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "${BASH_SOURCE[0]}"
}

case "${1:-start}" in
	start) cmd_start ;;
	stop) cmd_stop ;;
	logs)
		shift || true
		cmd_logs "${1:-}"
		;;
	help | -h | --help) usage ;;
	*)
		usage
		exit 1
		;;
esac
