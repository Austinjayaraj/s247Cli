#!/usr/bin/env bash
# Fails if credential files or real-looking tokens are tracked by git, or are
# untracked but not ignored (so they would be picked up by "git add .").
# Runs in CI (safety job) and locally: ./scripts/check-secrets.sh
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

fail=0

# 1. Credential-looking files must never be tracked.
bad_files=$(git ls-files -co --exclude-standard | grep -Ei '(^|/)(credentials[^/]*\.json|token\.json|\.env(\..*)?|[^/]*\.pem|[^/]*\.key)$' || true)
if [ -n "$bad_files" ]; then
  echo "ERROR: credential files are tracked:"; echo "$bad_files"; fail=1
fi

# 2. Zoho tokens look like 1000.<32 hex>.<32 hex>; client secrets are 42 hex-ish chars
#    after client_secret. Raw recordings must stay in the ignored testdata/raw/.
pattern='1000\.[0-9a-f]{32}\.[0-9a-f]{32}|client_secret["'"'"' :=]+[0-9a-f]{30,}|Zoho-oauthtoken [0-9]{4}\.[0-9a-f]{20,}'
hits=$(git ls-files -co --exclude-standard -z | xargs -0 grep -nEI "$pattern" -- 2>/dev/null || true)
if [ -n "$hits" ]; then
  echo "ERROR: possible Zoho tokens/secrets in tracked files:"; echo "$hits"; fail=1
fi

if git ls-files -co --exclude-standard | grep -q '^testdata/raw/'; then
  echo "ERROR: unscrubbed recordings under testdata/raw/ are tracked"; fail=1
fi

if [ "$fail" -eq 0 ]; then echo "check-secrets: ok"; fi
exit "$fail"
