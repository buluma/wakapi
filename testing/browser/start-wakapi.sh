#!/usr/bin/env bash
set -euo pipefail

fixture_dir=$(mktemp -d)
server_pid=
cleanup() {
    if [[ -n "$server_pid" ]]; then
        kill -TERM "$server_pid" 2>/dev/null || true
        wait "$server_pid" || true
    fi
    rm -rf -- "$fixture_dir"
}
trap cleanup EXIT
trap 'exit 143' TERM
trap 'exit 130' INT

CGO_ENABLED=0 go build -o "$fixture_dir/wakapi" .
cd "$fixture_dir"
ENVIRONMENT=prod WAKAPI_LISTEN_IPV4=127.0.0.1 WAKAPI_LISTEN_IPV6=- \
    WAKAPI_INSECURE_COOKIES=true WAKAPI_ALLOW_SIGNUP=true WAKAPI_DB_TYPE=sqlite3 \
    WAKAPI_DB_NAME="$fixture_dir/wakapi.db" WAKAPI_MAIL_ENABLED=false \
    ./wakapi &
server_pid=$!
wait "$server_pid"
