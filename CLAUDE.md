# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

`tokenfetch`: neofetch/fastfetch-style CLI summarizing AI token usage + estimated cost. Module `github.com/fffelix-huang/tokenfetch`.

- Sources: Claude Code, Codex, Antigravity CLI (`agy`). Keep provider-agnostic — new agents = new `usage.Source`, no changes to store/report/render.
- Breakdowns: local hour (hour-of-day, weekday×hour heatmap), harness, model, project, skill, plugin, subagent. Harness (`Event.Provider`, DB `provider`, JSON `harnesses`) = the agent tool that logged usage; independent of model (Claude Code can run GPT, an open harness can run Claude) — pricing keys on model only.
- Planned: macOS menubar as thin client over `tokenfetch --json` (no usage logic outside Go); Homebrew via `git@github.com:fffelix-huang/homebrew-tap.git`.

## Commands

```sh
make build    # bin/tokenfetch, --version shows the commit
make test
make lint     # gofmt + go vet; CI runs make lint/test/build
make clean
go run ./cmd/tokenfetch [--today|--week|--month|--all] [--json] [--rebuild]
go test ./...
go test ./internal/ingest -run TestIncrementalDedup   # single test
go vet ./...
TOKENFETCH_DATA_DIR=/tmp/tf go run ./cmd/tokenfetch   # isolated database; never test against the real one
```

## Architecture

Pipeline: `usage.Source → ingest → store (SQLite) → report → render`

- `cmd/tokenfetch` — dir name = binary name for `go install …/cmd/tokenfetch@latest`.
- `internal/usage` — `Event` (normalized record) + `Source` interface, either a `LineSource` (append-only JSONL, read incrementally) or a `FileSource` (changes in place, e.g. SQLite: `ReadFile` returns every event, re-read whole when the file or a `Companions` file (`-wal`) changes size/mtime). Only `internal/source/<provider>` knows log formats. `LineSource.NewParser()` per file; a `ContextParser` (Codex: model/cwd logged per turn, not per response) gets the already-ingested prefix replayed through `Context` on incremental runs, emitting nothing.
- `internal/ingest` — incremental: per-file offset/size/mtime in store; only newline-terminated lines consumed (half-written tail picked up next run). A file source that fails to open (locked) is skipped, state unsaved, retried next run. Events from deleted logs (or rows, e.g. agy rewind) stay in the DB — Claude Code prunes transcripts (`cleanupPeriodDays`, default 30), so the DB is the only long-term history.
- `internal/store` — `modernc.org/sqlite` (no cgo), WAL, at `~/Library/Application Support/tokenfetch/tokenfetch.db` (XDG data dir on Linux, `%AppData%` on Windows; `TOKENFETCH_DATA_DIR` overrides). **Not a cache: never drop/wipe `events`.** Schema changes = append to `migrations` (user_version). `--rebuild` only clears `files` offsets. Old `~/Library/Caches/tokenfetch` DB is auto-moved. Upsert on `(provider, message_id)` keeping max `output`, refreshing all columns. Queries group into 15-min slots (+5:30/+5:45 zones need it to map to local hours).
- `internal/pricing` — hardcoded list prices + `Normalize` for id variants (date suffix, `[1m]`, Bedrock/Vertex forms). Cost computed at report time, never stored. Unknown model → excluded from cost and listed in `unpriced_models`. Update table from https://platform.claude.com/docs/en/about-claude/pricing (fast mode — Fable/Mythos 5.2 $16/$80, Opus 5.6/5.5 is $8/$40, Opus 5/4.8 $10/$50; 1h = 2x and 5m = 1.25x base input; cache read 0.1x base except 0.025x Fable/Mythos 5.1/5.2 and 0.05x Opus 5.6/5.5 / Sonnet 5.6/5.5; 1.1x `inference_geo: us` on 4.6+; web search $10/1k). Per-request prompt-length tiers: `Rates.LongPrompt` above `Rates.LongPromptAbove` (Haiku 5.5: 5x every category over 100k input incl. cache; OpenAI: >272K input); `store.Groups` buckets by the largest of `pricing.PromptThresholds()` each prompt exceeds (`Group.PromptOver`) so aggregated cost stays exact. Speed `fast`/`flex`/`ultrafast` pick `Rates.Fast`/`Flex`/`Ultrafast`, which carry their own `LongPrompt`. Gemini prices live in `internal/pricing/gemini.go`, hand-copied from https://aistudio.google.com/docs/pricing (Standard paid tier; Fast = Priority, Flex = Flex; implicit caching only → writes at input; no prompt-length tiers on Gemini 4; prices are current-only, dated changes on the page not modeled). OpenAI prices live in `internal/pricing/openai.go`, extracted once by a throwaway script (not kept: the page markup changes) (every text-token model on https://developers.openai.com/api/docs/pricing; no Batch, embedding, moderation, audio, image, fine-tuned). Extracted from the page's Astro props (`TextTokenPricingTables` rows per tier; Flex = Batch table's `alternateRows`; cyber/life-sciences `longContextRows`; `GroupedPricingTable` specialized Standard+Fast) and the component JS's >272K map per tier — WebFetch summaries misread these tables, parse the raw page. Page rules: 30m write as listed, 12h write = input × 2.5, no write price → writes at input, no cached price → no discount. `CacheWrite5m/1h` = short/long write lifetime (OpenAI 30m/12h). Ingest commits per file; the report still prints from the DB if ingest fails (e.g. locked by the service job). Lines with no id or timestamp count as malformed.
- `internal/report` — builds `Report`; its JSON is the menubar contract, keep field names stable.
- Subcommands `ingest` (record only, one timestamped line = the job's log) and `service install|uninstall|status [--interval=hourly|daily|weekly]` are dispatched on `os.Args[1]` before the top-level flags; `service` re-parses after the command so flags work on either side. Anything else stays a flag.
- `internal/service` — periodic `tokenfetch ingest` job, default hourly. Unit rendering is pure in `service.go` (tested on every OS); `service_darwin.go` = launchd agent `~/Library/LaunchAgents/com.github.fffelix-huang.tokenfetch.plist` (`StartInterval`, `RunAtLoad`, log `~/Library/Logs/tokenfetch.log` whose mtime is the last-run time), `service_linux.go` = systemd user `tokenfetch.{service,timer}` (`OnCalendar`, `Persistent=true`; last run = service `ExecMainExitTimestamp` via `--timestamp=unix`, since install starts the service directly), e2e in CI job `service-linux` (`.github/scripts/service-e2e.sh`: linger, install, delete transcripts, check the job's usage survived, uninstall), `service_other.go` = unsupported error. Job gets `TOKENFETCH_DATA_DIR`/`CLAUDE_CONFIG_DIR`/`CODEX_HOME` as set at install. Install refuses a binary under `os.TempDir()` (`go run`) and writes the `<prefix>/bin` symlink, not the versioned Homebrew Cellar path (`stableExe`): `brew upgrade` deletes the latter. Uninstall never touches the store. Don't install/uninstall against the real launchd/systemd in tests.
- `cmd/tokenfetch` `usageText` — hand-written `--help`; when adding flags or commands also update `internal/completion/completion.{bash,zsh,fish}` (embedded, printed by `--bash/--zsh/--fish`; Homebrew formula installs them via `generate_completions_from_executable(..., shell_parameter_format: :flag)`). bash script must work on macOS bash 3.2 (no split on `=` in `COMP_WORDS`).
- `--color=auto|always|never`: auto honors `NO_COLOR`; always forces ANSI256/TrueColor even when piped.
- `internal/render` — lipgloss. Stats column left, top harnesses/models/projects/skills/plugins right (rows shared round-robin to match stats height; stacks if terminal too narrow). Main chart per range: `--today` hour bars, `--week` day bars, `--month` Sun-first calendar, `--all` (default) past-year Sun-first grid; non-today ranges also get hour-of-day bars. Hour chart is mirrored: am bars grow up, pm bars grow down, shared `12,1..11` axis, one peak for both halves. All bar charts use `labeledBars`: cost then tokens hug each bar's end, inside its own 6-wide column. `fitTokens`/`fitMoney` use as many decimals as fit the column (tokens ≤3, cost ≤2; cost switches to K/M only when the plain amount can't fit). Month + all use fixed daily tiers (0, <10M, <100M, <1B, ≥1B). Heat ramp is orange-only (user rejected red), on xterm-256 cube colors so steps stay distinct (`TestHeatLevelsDistinct`); solid `██` on 256/truecolor, shade glyphs otherwise.

## Claude Code log format (verified CC 2.1.273, undocumented — parse leniently)

- `$CLAUDE_CONFIG_DIR` (comma-separated) or `~/.claude` + `~/.config/claude`, then `projects/<cwd, / → ->/<sessionId>.jsonl`; subagents in `<sessionId>/subagents/agent-<id>.jsonl`. Dir names start with `-` — beware in shell (`find ... -print0`, `--`).
- Only `type=="assistant"` lines with `message.usage` count; skip model `<synthetic>`.
- One response = several lines sharing `message.id`, early ones with partial `output_tokens` → dedup keep max. No message id spans files.
- Project = line's `cwd` (dir-name encoding is lossy). Attribution fields top-level: `attributionSkill`, `attributionPlugin`, `attributionAgent` (null = main thread).
- `usage.cache_creation.ephemeral_{5m,1h}_input_tokens` split; older lines lack it (remainder billed as 5m) and lack `speed`/`iterations`. Don't add `iterations[]` on top of top-level counts. `inference_geo: "not_available"` = none.
- No cost field in logs. `~/.claude/stats-cache.json` has lifetime `modelUsage` + `dailyModelTokens` (covers pruned transcripts) but sums every streamed line without dedup (~1.9x overcount) and buckets by UTC date — not a reliable source.
- Cross-check totals: jq over all files, `group_by(.message.id) | map(max_by(.message.usage.output_tokens))`, sum — must equal `tokenfetch --all --json`.

## Codex log format (verified Codex CLI 0.167.0, undocumented — parse leniently)

- `$CODEX_HOME` or `~/.codex`, then `sessions/YYYY/MM/DD/rollout-*.jsonl` (+ `archived_sessions/`). Never read `auth.json`/config; keep no transcript content.
- Lines: `{"timestamp","ordinal","type","payload"}`. Usage = `token_usage_record` (one per response, key `payload.response_id`); `payload.usage` is the per-response delta (sums to the final `thread_token_usage`). Never ingest `turn_token_usage`/`thread_token_usage` or `event_msg`/`token_count` snapshots (cumulative; rate limits live there).
- `usage.input_tokens` includes `cached_input_tokens` and `cache_write_input_tokens` (`total_tokens == input_tokens + output_tokens`); `reasoning_output_tokens` ⊂ output. Stored Input = input − cached − cache write. Cache-write lifetime not logged → filed as short (30m) write; no non-zero sample seen yet.
- Model per turn: `turn_context.payload.{turn_id,model,cwd}` ↔ record `turn_id`; no context → model `unknown` (unpriced), never guessed from `config.toml`. Session/cwd/branch fallback from `session_meta.payload.{session_id,cwd,git.branch}`. Speed from latest `event_msg/thread_settings_applied.thread_settings.service_tier` (`flex`; `fast`/`priority` → fast; only `default` seen). Agent from `event_msg/task_started.turn_attribution.initiating_agent_path` when a string (only null seen).
- Not in logs: skill/plugin attribution, geo, web search count, cache-write lifetime.
- Cross-check totals: jq `[.[]|select(.type=="token_usage_record")] | group_by(.payload.response_id) | map(.[0].payload.usage.total_tokens) | add` — must equal the `codex` row of `harnesses`.

## Antigravity log format (verified agy 1.5.21, undocumented protobuf — parse leniently)

- `~/.gemini/antigravity-cli` (agy's default app data dir; overridable on agy's side, we read the default only), then `conversations/<cascade_id>.db`: one SQLite db (WAL) per conversation; a subagent is its own conversation (nothing written to the parent). Open `?mode=ro`. Never read `oauth_creds.json`/`google_accounts.json`; keep no transcript content.
- No `.proto` published: blobs decoded by field number with `protowire` wire primitives (`internal/source/antigravity/pb.go`), no generated code. Field numbers are reverse-engineered — an agy update may move them; skip what doesn't decode, never guess.
- `gen_metadata.data` (one row per model request) field 1 = generation: `4` usage {`2` input (uncached), `3` output (incl. thinking `9`; `10` response), `4` cache write, `5` cache read, `7` message id → `11` response id → `12` provider message id}, `19` raw model id (no effort suffix; `21` display name "Gemini 4 Carbon (High)"), `20` repeated {`1` key, `2` value} incl. `last_step_index`. Rows with no usage = cancelled/failed, skipped.
- No timestamp on the generation: `last_step_index` → `steps.idx`, whose `metadata` field `1` = Timestamp {1 s, 2 ns}; fallback trajectory created-at.
- `trajectory_metadata_blob.data`: `1` workspace {`1` file URI → project, `4` git branch}, `2` created at, `6` cascade id (= session), `7` workspace URI.
- Rewind truncates `steps` after the rewind point and deletes their `gen_metadata` rows; the store keeps them (already billed).
- Not in data: skill/plugin/MCP attribution, speed tier, geo, web searches, cache-write lifetime (Gemini 4 writes are 0). agy running Claude models: not handled yet (model id form unknown).
- Cross-check: sum `gen_metadata` usage fields over all dbs (copy them first, or open read-only) — must equal the `antigravity` row of `harnesses`.

## Release

- Manual, directly on master (no PR), clean tree, after CI green on master:
  ```sh
  # cmd/tokenfetch/main.go: only change `var version = "X.Y.Z"`
  git commit --no-gpg-sign -am "release: X.Y.Z"   # message exactly this, nothing else in the commit
  git tag -a vX.Y.Z -m vX.Y.Z                      # annotated, unsigned (v0.2.0+); tag msg = tag name
  git push origin master vX.Y.Z
  ```
  Semver without `v` in code/commit, with `v` in the tag. New features → minor bump (every release so far: 0.1.0 … 0.6.0); fixes only → patch. GitHub Release name = `X.Y.Z`, body = GoReleaser changelog of commits since last tag. Pushing the tag triggers `.github/workflows/release.yml`:
  1. `release` job: fails if tag ≠ `var version`, tests, GoReleaser (`.goreleaser.yml`) → GitHub Release with darwin/linux × amd64/arm64 tarballs. No Homebrew config in GoReleaser.
  2. `homebrew` job: renders `.github/homebrew/tokenfetch.rb` (`@VERSION@`, `@SHA256@` of the tag's source tarball) and pushes `Formula/tokenfetch.rb` to `fffelix-huang/homebrew-tap` (secret `HOMEBREW_TAP_TOKEN`). Formula builds from source, not a cask — no quarantine/xattr handling needed.
- Version (fzf style): `var version = "X.Y.Z"`, `var revision = "devel"`. GoReleaser sets `-X main.revision={{.ShortCommit}}`; the formula sets `-X main.revision=#{tap.user}` (fzf style: `fffelix-huang` from our tap). `--version` prints `0.1.0 (devel|abc1234|fffelix-huang)`.
- Dry run: Actions → Release → Run workflow (snapshot, publishes nothing, skips homebrew job).
- v2+ requires module path `/v2` suffix.
