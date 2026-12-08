# AGENTS.md

Notes for AI agents (and people) working on this repository. To *use* the CLI,
read [SKILL.md](SKILL.md) instead.

## What this is

s247cli is a Go and Cobra CLI that reads Site24x7 monitoring data through Zoho OAuth.
The current state, decisions and known API quirks are in [docs/STATUS.md](docs/STATUS.md).
Read it before you change anything.

## Layout

| Path | Contents |
|---|---|
| `cmd/s247cli` | `main`, which calls `cli.Execute` |
| `internal/cli` | One file per command group, plus `schema.go`. Commands are built by factories, so tests run them in-process |
| `internal/api` | The Site24x7 HTTP client. It only has `Get` and `GetVersion` |
| `internal/auth` | OAuth (browser with PKCE, device flow), token stores, refresh and revoke |
| `internal/site24x7` | Response parsing and the compact output models |
| `internal/output` | JSON, YAML and table rendering, error types, exit codes, agent detection |
| `internal/config`, `internal/dc`, `internal/timeutil` | Settings, data centers, time windows |
| `internal/scrub` | Scrubs recorded API responses. `Leaks` gates fixtures |
| `internal/zohotest` | A fake Zoho accounts server for tests |
| `testdata/fixtures/docs` | Response samples from the API reference |
| `testdata/fixtures/recorded` | Real responses, scrubbed and reviewed |
| `testdata/docs` | Endpoint notes, checked against the docs and live |

## Rules

1. **GET only.** Never add a method to `api.Client` that sends anything else.
   `TestClientIsGETOnly` and `TestEveryCommandIsGETOnly` enforce this.
2. **User input never changes a request path.** IDs go through `checkID`, which only accepts
   digits. `api <path>` rejects `://` and `..`.
3. **Each new command needs:**
   - examples in `--help`;
   - `apiDoc(...)` with its scope, API version, endpoints and output shape, so `schema` lists it.
     `TestSchemaCoversEveryCommand` fails without it;
   - an entry in the run list of `TestEveryCommandIsGETOnly`;
   - tests against `testdata/fixtures/docs`.
4. **Check endpoints before coding them.** Compare the path, version header, scope and
   response shape against https://www.site24x7.com/help/api/. Write the result in
   `testdata/docs/` and note any place the docs and the live API disagree.
5. **Output contract.**
   - stdout gets `{"data":...,"meta":{count,truncated}}`; stderr gets
     `{"error":{code,message,hint}}`.
   - The exit codes 0 to 5 in `internal/output/errors.go` are a stable contract. Never change
     what one means.
   - Lists default to `--limit 100`, and `--full` returns the raw API records.
   - Keep the compact output small, and leave out empty fields.
6. **No secrets in the repo.**
   - Never commit a client ID or secret. The client ID comes from `S247_CLIENT_ID`, `--client-id`
     or the user's `config.toml`. Never store client secrets.
   - Raw live responses go to `testdata/raw/`, which is gitignored.
   - A recorded fixture goes through `internal/scrub` and is reviewed by a person before commit.
     The CI test `TestRecordedFixturesHaveNoLeaks` runs `scrub.Leaks` over all of them.
   - Compact output leaves out share links, such as dashboard permalinks.

## Commands

Run these in Git Bash from the repo root:

```sh
export PATH="/c/Program Files/Go/bin:$PATH"          # Windows only
S247_TOKEN_STORE=file go test -race -count=1 ./...
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...
./scripts/check-secrets.sh
./scripts/agent-test.sh                                 # agent-style smoke test, no login needed
S247_LIVE_TEST=1 go test ./internal/cli -run Live -count=1 -v              # needs a login
S247_LIVE_TEST=1 S247_RECORD=1 go test ./internal/cli -run Live -count=1  # re-record fixtures
```

Git Bash rewrites a leading `/` in arguments. Use `api monitors` or set `MSYS_NO_PATHCONV=1`.

CI (`.github/workflows/go-ci.yml`) runs the tests on Linux, macOS and Windows, plus lint,
gitleaks over the full history, and a release check.

## Commits

Use small commits with plain messages. Run tests, lint and `check-secrets.sh` before every commit.
