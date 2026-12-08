#!/usr/bin/env bash
# Agent-style smoke test: discover commands with "s247cli schema", then answer
# sample questions ("which monitors are down?", "availability of X over 7
# days?") and check the JSON is valid and compact.
#
#   ./scripts/agent-test.sh          offline, against docs fixtures (no login)
#   ./scripts/agent-test.sh --live   also against the real API (needs a login)
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

S247_TOKEN_STORE=file go test ./internal/cli -run 'TestAgentScenarios|TestSchema' -count=1

if [ "${1:-}" = "--live" ]; then
  S247_LIVE_TEST=1 go test ./internal/cli -run 'TestLive' -count=1 -v
fi
echo "agent test: ok"
