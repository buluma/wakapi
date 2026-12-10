#!/bin/bash
set -o nounset -o pipefail -o errexit

DB_TYPE=${1-sqlite}

# Prefer the locked Bruno CLI from testing/bruno (npm ci --prefix testing/bruno --ignore-scripts) over a global one.
bruno_bin="$(cd "$(dirname "$0")" && pwd)/bruno/node_modules/.bin"
if [ -x "$bruno_bin/bru" ]; then
    PATH="$bruno_bin:$PATH"
fi

if ! command -v bru &> /dev/null; then
    echo "Bruno CLI could not be found. Run 'npm ci --prefix testing/bruno --ignore-scripts' first."
    exit 1
fi

for i in "$@"; do
    case $i in
        --migration)
            MIGRATION=1
            ;;
    esac
done

script_path=$(realpath "${BASH_SOURCE[0]}")
script_dir=$(dirname "$script_path")

echo "Compiling."
(cd "$script_dir/.." || exit 1; CGO_ENABLED=0 go build)

cd "$script_dir" || exit 1

# Download previous release (when upgrade testing)
if [ "${MIGRATION-0}" -eq 1 ]; then
    if [ ! -f wakapi_linux_amd64.zip ]; then
        echo "Downloading latest release"
        curl https://github.com/muety/wakapi/releases/latest/download/wakapi_linux_amd64.zip -O -L
    fi
    unzip -o wakapi_linux_amd64.zip
    echo "Running tests with release version"
fi

cleanup() {
    if [ -n "$pid" ] && ps -p "$pid" > /dev/null; then
        # Wakapi may exit between the check and the kill (kill_wakapi already sent TERM)
        kill -TERM "$pid" 2> /dev/null || true
    fi
    if [ "${docker_down-0}" -eq 1 ]; then
        docker compose -f "$script_dir/compose.yml" down
    fi
}
trap cleanup EXIT

# Initialise test data
case $DB_TYPE in
    postgres|mysql|mariadb|cockroach)
    docker compose -f "$script_dir/compose.yml" down

    docker_down=1
    docker compose -f "$script_dir/compose.yml" up --wait --detach "$DB_TYPE"

    config="config.$DB_TYPE.yml"
    if [ "$DB_TYPE" == "mariadb" ]; then
        config="config.mysql.yml"
    fi

    db_port=0
    if [ "$DB_TYPE" == "postgres" ]; then
        db_port=55432
    elif [ "$DB_TYPE" == "cockroach" ]; then
        db_port=56257
    else
        db_port=53306
    fi

    for _ in $(seq 0 30); do
        if netstat -tulpn 2>/dev/null | grep "LISTEN" | tr -s ' ' | cut -d' ' -f4 | grep -E ":$db_port$" > /dev/null; then
            break
        fi
        sleep 1
    done
    ;;

    sqlite|*)
    config="config.sqlite.yml"
    rm -f wakapi_testing.db
    ;;
esac

wait_for_wakapi () {
    counter=0
    echo "Waiting for Wakapi to come up ..."
    until curl --output /dev/null --silent --get --fail http://localhost:3000/api/health; do
        if [ "$counter" -ge 30 ]; then
            echo "Waited for 30s, but Wakapi failed to come up ..."
            exit 1
        fi

        printf '.'
        sleep 1
        counter=$((counter+1))
    done
    sleep 1
    printf "\n"
}

start_wakapi_background() {
    path=$1
    config=$2

    "$path" -config "$config" &
    pid=$!
    wait_for_wakapi
}

kill_wakapi() {
    echo "Shutting down Wakapi ..."
    kill -TERM $pid || true
}

# Run original wakapi
echo "Configuration file: $config"
if [ "${MIGRATION-0}" -eq 1 ]; then
    echo "Running last release ..."
    start_wakapi_background "./wakapi" "$config"
    kill_wakapi
fi

echo "Running current build ..."
start_wakapi_background "../wakapi" "$config"
kill_wakapi
rm -f wakapi_testing.db

if [ "$DB_TYPE" == "mysql" ] || [ "$DB_TYPE" == "mariadb" ]; then
    (cd "$script_dir/.." && WAKAPI_TEST_MYSQL_DSN="wakapi:wakapi@tcp(127.0.0.1:53306)/wakapi?parseTime=true" \
        CGO_ENABLED=0 go test ./repositories -run '^TestOptimizeMySQLTable$' -count=1)
fi

# Only sqlite has data
if [ "$DB_TYPE" == "sqlite" ]; then
    echo "Creating database and schema ..."
    sqlite3 wakapi_testing.db < schema.sql
    echo "Importing seed data ..."
    sqlite3 wakapi_testing.db < data.sql

    start_wakapi_background "../wakapi" "$config"
    echo "Running test collection ..."
    if ! (cd "wakapi_api_tests"; bru run); then
        echo "bruno cli failed"
        exit 1
    fi

    kill_wakapi
fi

if [ "$DB_TYPE" == "postgres" ]; then
    (cd "$script_dir/.." && WAKAPI_TEST_POSTGRES_DSN="host=127.0.0.1 port=55432 user=wakapi password=wakapi dbname=wakapi sslmode=disable" \
        CGO_ENABLED=0 go test ./repositories -run '^TestResetPostgresHeartbeatSequence$' -count=1)
fi
