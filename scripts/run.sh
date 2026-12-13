#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p .run
if [[ -f .run/server.pid ]] && kill -0 "$(cat .run/server.pid)" 2>/dev/null; then
    echo 'Server is already running.'
    exit 0
fi
go build -o .run/prices .
nohup .run/prices >.run/server.log 2>&1 </dev/null &
server_pid=$!
echo "$server_pid" > .run/server.pid
for ((attempt=0; attempt<100; attempt++)); do
    if ! kill -0 "$server_pid" 2>/dev/null; then
        cat .run/server.log >&2
        exit 1
    fi
    if curl --fail --silent http://localhost:8080/api/v0/prices -o /dev/null; then
        echo "Server ready at http://localhost:8080 (PID $server_pid). Log: .run/server.log"
        exit 0
    fi
    sleep 0.2
done
kill "$server_pid"
echo 'Server did not become ready; see .run/server.log.' >&2
exit 1
