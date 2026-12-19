# AGENTS.md

OpenBar is a native Go + MyGo desktop charting app (`work/` is the Go module root).

## Personal fork workflow

This checkout maintains the owner's custom version. Apply these rules before every task and before committing.

- Keep `origin` pointed at `https://github.com/zhegeshijiehuiyouai/OpenBar.git` and `upstream` at `https://github.com/margbug01/OpenBar.git`. Push only to `origin`.
- Make all local code, documentation, and workflow changes on `personal`. Use `main` only to fast-forward to `upstream/main`. Never put personal commits on `main`.
- At the start of every task, read `git status --short --branch` and run `pwsh -NoProfile -File tools/personal-workflow.ps1`. The check fetches upstream and requires `personal` to contain the fetched `upstream/main`.
- If upstream is ahead and the working tree is clean, run `pwsh -NoProfile -File tools/personal-workflow.ps1 -Sync` before editing. It reports the fetched upstream commit and pending changes, fast-forwards `main`, and merges into `personal`, preserving personal commits. Complete conflict-free merges directly without asking for confirmation. The default check mode only fetches and checks; it never merges or commits.
- Preserve unfinished work. If the working tree is dirty, report the upstream gap and finish or checkpoint the existing work before merging. Do not discard changes, silently stash, reset, or force-push.
- If fetching fails, report that upstream freshness could not be verified. Never describe a cached remote reference as current. If merging conflicts, stop on `personal`, list each conflicting file with the competing changes, and leave the merge, index, and working tree intact. Keep automatically merged files staged. The owner decides every conflict; do not select either side, resolve conflicts, abort the merge, or commit it before that decision. After the owner decides, apply the decision, retain the required upstream behavior and personal customizations, and verify before completing the merge.
- Preserve all personal additions and modified behavior, including the local K-line cache. Accept upstream changes when they preserve those features. If an upstream change would remove or alter a personal feature, explain the impact and ask the owner to decide before applying it.
- After changing the sync script, run its offline Git regression checks with `pwsh -NoProfile -File tools/test-personal-workflow.ps1`.
- Install the commit guard outside the working tree so it also blocks commits on `main`, which has no personal workflow files. Run the following PowerShell commands once in each new clone and after changing `.githooks/pre-commit`. Keep the guard enabled.

  ```powershell
  $guardDir = Join-Path (git rev-parse --path-format=absolute --git-common-dir) "personal-hooks"
  New-Item -ItemType Directory -Force -Path $guardDir | Out-Null
  Copy-Item -LiteralPath .githooks/pre-commit -Destination (Join-Path $guardDir "pre-commit") -Force
  git config --local core.hooksPath ($guardDir.Replace([char]92, [char]47))
  ```

  The guard blocks commits outside `personal`, failed upstream fetches, and personal commits that omit fetched upstream changes.
- After integrating upstream changes, run the applicable tests, `go vet`, and a Windows build. Before installing a new binary, verify its startup. Report the checked upstream commit, current branch, and any remaining conflicts or unverified checks.
- On the owner's current Windows machine, update `D:/02-portable-softwares/openbar/OpenBar.exe` without backing up the old executable. Do not create `.backup`, `.bak`, `.old`, or timestamped copies unless the owner explicitly requests a backup. Verify the new build's startup, exit the installed app, overwrite only `OpenBar.exe`, and restart it. Preserve the adjacent `appdata/` directory.
- Keep this personal build's data in `appdata/` beside the executable (`OpenBar.app` on macOS). When integrating upstream, inspect new settings, cache, log, and temporary paths so they use the portable layout. Preserve verified legacy migration and run the portable regression tests. Never add runtime user data or credentials to Git.
- Save reviewed personal commits with `git push -u origin personal`. Update the fork's upstream mirror with `git push origin main:main` after its fast-forward. Never publish a custom build over the official upstream release.
- For concurrent tasks, use separate worktrees with `codex/` task branches based on `personal`. Do not commit there. Integrate reviewed edits into `personal` and commit there so the branch guard remains effective.

## Default Workflow: Use `pstack` (`poteto-mode`)

Before exploring code, fixing issues, reviewing PRs, or writing features, load the **`pstack`** (`poteto-mode`) skill and use it as the primary method to analyze and solve the task.

- Match the request to a `pstack` playbook (`Investigation`, `Bug fix`, `Perf issue`, `Feature`, `Refactoring`, `Shipping`, `Opening a PR`) before editing.
- Apply `pstack` core principles explicitly:
  - **Fix Root Causes**: reproduce first, trace to the first wrong decision, and fix the pattern rather than adding surface guards.
  - **Explain the Number**: profile and verify every performance or speedup claim with real measurements before acting on it.
  - **Subtract Before You Add**: remove dead code and redundant steps before introducing new abstractions.
  - **Build the Lever**: automate repeatable checks, codemods, or repros as runnable scripts/CLIs instead of manual steps.
  - **Prove It Works**: verify against the real binary, real test output, and real diff before declaring done.
  - **Encode Lessons in Structure**: turn recurring review feedback into tests, linters, or CI gates instead of longer prose.
- Run `/deslop` (or manually strip filler, redundant comments, and dead code from the diff) before committing.

## Fast Commands

```sh
# Offline full test suite (~9s, runs in CI on macOS / Windows / Linux)
cd work && go test ./...

# Targeted package test (<0.5s)
cd work && go test -count=1 ./pine ./lang ./signalbot

# Race detector check
cd work && go test -race ./pine ./lang ./market ./signalbot

# Reproduce a Pine Script compatibility issue offline (<1ms)
cd work && go run ./cmd/pinecheck path/to/script.pine
cd work && go run ./cmd/pinecheck -markdown < issue.md

# Sync third-party license bundle after touching work/go.mod
go run tools/licenses.go

# Release workflow (one-time setup installs mygo, go-winres, openbar-release)
go run tools/release.go setup
openbar-release changelog 0.12.14
openbar-release cut 0.12.14 -mode local   # local parallel build + concurrent upload
openbar-release cut 0.12.14 -mode tag     # tag push for GitHub Actions release
```

## Non-Negotiable Repository Invariants

1. **Bilingual UI (zh-CN / en)**: Every user-visible Chinese string must go through `lang.T` or `lang.F` with a matching translation in `work/lang/en.go`. `go test ./lang` and `TestEnglishShowsNoChinese` must pass.
2. **Offline, Deterministic Tests**: Every UI or chart fix must add an offscreen `ui.Tester` test built on `testApp()` (which stubs all HTTP clients and icon loaders). Never make real network requests in default `go test ./...`; live market tests must require `CANDLE_LIVE=1`.
3. **Cross-Platform Parity**: Account for macOS (`darwin/arm64`), Windows (`windows/amd64`) and Linux (`linux/amd64`) differences (HiDPI scaling, font metrics, file paths, hidden files). Keep `go vet ./...` clean on all three targets. On Linux the UI tests need Pango and Noto fonts: `.github/scripts/linux-ui-deps.sh` installs them.
4. **Pine Script Issues**: Always reproduce first with `go run ./cmd/pinecheck`, then add a focused regression test in `work/pine/`.
5. **Licenses**: Any change to `work/go.mod` must run `go run tools/licenses.go` so `TestLicensesHaveEveryModule` stays green.
6. **PR & Worktree Hygiene**: Keep one focused problem per PR. When solving multiple issues concurrently, use separate `git worktree` checkouts instead of stacking unrelated edits on `main`. Never commit scratch tests (`work/zz_*_test.go`) or `outputs/`.
