# Conventions

How code in this repo is laid out and written, for the agent loop and anyone else. `CLAUDE.md` holds
the constraints and their history; this file is the short version of the habits. Follow the nearest
existing code before inventing a pattern. The orchestrator may extend this file; record why in
`docs/decisions/`.

## Layout

| Path | What goes there |
|---|---|
| `cmd/server/` | Wiring, startup and the operator's command modes. No business rules. |
| `internal/http/` | Handlers: decode (capped by `maxRequestBody`), validate (`limits.go`), call a package, answer JSON. Logic that a job or a second handler needs lives in its own package. |
| `internal/<api>/` | One package per external API, with its own types. No shared models package. |
| `internal/concerts/` | Matching, dedup, grouping and filtering. Knows nothing of Spotify. |
| `internal/jobs/` | River workers and their schedules (`DailyAt`, `WeeklyAt`: wall clock, never an interval). |
| `internal/db/` | Hand-written SQL through pgx, one file per table or concern. Bound parameters only. |
| `internal/email/`, `internal/push/` | Rendering and sending. Email previews in `testdata/` are golden files. |
| `migrations/NNNN_<name>.{up,down}.sql` | Numbered in sequence (the next is 0032). The up file opens with a comment saying what it adds and why. |
| `web/src/` | React and TypeScript: `pages/`, `components/`, `lib/`. Calls go through `apiFetch`. |
| `ios/ConcertFinder/` | SwiftUI: `Core/`, `Features/<Screen>/`, `DesignSystem/`. `ios/project.yml` is the project; the `.xcodeproj` is generated. No third-party Swift packages. |
| `docs/specs/`, `docs/decisions/`, `docs/checklists/` | Written by the orchestrator (see `CLAUDE.md`, "Agent loop"). |

## Code

- Comments say why, and name the story (`CF-B43`) when a choice comes from one. Match the density of
  the file you are in.
- Settings are environment variables read in `internal/config`, each with a safe default, listed in
  `.env.example` and, if the box sets it, `docker-compose.box.yml`. Unset means "off" or "as before".
- Limiters are built once, in `main.go`, and passed in. One built inside a handler limits nothing.
- Time comes in as a value or a clock, so a test can fix it. A show's day is the venue's
  (`Concert.LocalDay`), never the UTC date of its start.
- Errors that carry a URL go through the existing redaction: keys travel in query strings.
- Log with `slog`: the user's ID, never their address or name.
- Plain words in anything a person reads, the same on the site and in the app.
- US spelling in what people read ("Canceled").

## Two clients

- The server ships first; the site ships with it; the app follows through App Review days later. So
  a new field is optional in both directions: an old app ignores it, and a new app works against a
  server that does not send it yet.
- Response shapes are pinned by golden fixtures that Go writes and Swift decodes. Regenerate them
  with `scripts/test.sh --go ./internal/http -run TestGoldenFixtures -update`, and add a decoding
  test for the new field.
- No double hyphen in a comment in any plist, privacy manifest or entitlements file (CF-43).

## Tests

- Every "Done when" item has a test that would fail if the behaviour were wrong.
- Go: table tests beside the code. Database tests use the package's `testdb` helper, or
  `internal/testdb.Isolated` when they read a whole table. Third-party APIs are `httptest` servers
  answering recorded bodies.
- iOS: unit tests in `ConcertFinderTests`, flows in `ConcertFinderUITests`. Both run unsigned on a
  simulator, so push delivery, universal links and App Groups are checked on a device after merge.
- The site has no test runner. Keep logic in small typed functions; what it looks like is checked
  after merge.
- Run everything through `scripts/test.sh` and `scripts/ios-test.sh`.
- Save time without skipping anything. When a task needs both full scripts, start them together, as two
  foreground calls in one turn: they share no log, build folder or service. While working, narrow the
  run (`--go <package> -run ...`, `-only-testing:...`) and end on the full one. Never overlap two runs
  of the same script (the Go log and database, and the simulator, are shared), or an edit with a run.
  If the build governor refuses either run, `CLAUDE.md` rule 11 applies. Waits in a test are on a condition or an injected clock, not a sleep.

## Docs

A change that makes a sentence in `CLAUDE.md` false updates that sentence in the same task. A new
route, table, job or setting is added to `docs/design.md` where its siblings are. What people are
told about their data (`web/src/pages/privacy.tsx`, `terms.tsx`, the iOS copies and
`PrivacyInfo.xcprivacy`) changes in the task that changes the data.

## Git (the loop)

- The loop works on `loop/post-launch` in the `~/Repos/concertFinder-loop` worktree. One commit per
  task: `CF-BNN: <what changed>`. Only the orchestrator commits and pushes, and only to
  `loop/post-launch`.
- Peter merges to `main`, which deploys. Nothing in the loop merges.
