# Contributing to PiDrop

Thanks for helping. This guide covers the dev setup, how commits and pull
requests are written, and the one rule that matters most in a public
repository: no personal values and no secrets in Git.

## Dev setup

You need Go (the version in `go.mod`), Node.js (LTS), Docker,
[gitleaks](https://github.com/gitleaks/gitleaks), and
[golangci-lint](https://golangci-lint.run/) v2.

```bash
brew install gitleaks golangci-lint   # or see each tool's README for Linux and Windows
make setup                            # commitlint, lefthook git hooks, web dependencies
```

`make setup` installs two git hooks:

- **commit-msg** runs commitlint, so every commit message is a Conventional
  Commit.
- **pre-commit** runs gitleaks on your staged changes and stops the commit if
  it finds something that looks like a secret.

Day to day:

| Command | What it does |
| --- | --- |
| `make dev` | Runs the Go server and Vite together; open http://localhost:5173 |
| `make test` | `go test -race ./...` and the web tests |
| `make lint` | `go vet`, golangci-lint, ESLint and the TypeScript check |
| `make check` | CI's repository checks: workflows, compose file, secrets |
| `make image` | Builds the linux/arm64 image for the Pi |
| `make deploy PI=<ssh host>` | Copies that image to the Pi and restarts PiDrop |

`make dev` keeps its database and files in `.dev-data/` (ignored by Git) and
prints a setup link on first start. To act as a second device, open
`http://127.0.0.1:5173`: a different host gets its own cookie.

The layout:

- `cmd/pidrop`: the binary and its subcommands (`serve`, `setup-link`, `healthcheck`).
- `internal/`: the server, one package per concern (`pairing`, `transfers`,
  `uploads`, `hub`, `httpapi`, ...). `internal/app` wires them together, and
  its tests drive the whole server over HTTP and WebSocket.
- `migrations/`: SQL migrations, embedded and run at startup.
- `web/`: the React app. `npm run build` writes `web/dist`, which the Go
  binary embeds. `web/src/sw.ts` is the service worker (app shell cache and
  the share target). App icons are generated from `web/public/logo.svg` with
  `npm --prefix web run icons`.

Installing the app, the share target and the service worker need a secure
context: `http://localhost` counts, a LAN address over plain http does not.

## Commit messages

Every commit message follows [Conventional Commits](https://www.conventionalcommits.org/):

```
type(scope): summary
```

Write the summary in the imperative ("add", not "added") and keep the whole
first line under 72 characters.

| Type | Use for |
| --- | --- |
| `feat` | A new user-facing feature |
| `fix` | A bug fix |
| `perf` | Faster or lighter, with no behaviour change |
| `refactor` | Code restructuring, with no behaviour change |
| `docs` | README, docs, comments |
| `test` | Tests only |
| `build` | Dockerfile, Makefile, dependencies |
| `ci` | GitHub Actions workflows |
| `chore` | Repository housekeeping |
| `revert` | Undoing an earlier commit |

Scopes are optional: `server`, `web`, `sw`, `api`, `pairing`, `transfers`,
`uploads`, `push`, `deploy`, `docs`, `ci`.

A `feat` bumps the minor version and a `fix` bumps the patch version. Add `!`
after the type, or a `BREAKING CHANGE:` footer, for a breaking change.

```
feat(pairing): add QR invite links
fix(uploads): resume after an offset mismatch
build(deploy): bind Caddy ports to LAN_IP
feat(api)!: rename /api/quick to /api/shortcut
```

## Branches and pull requests

- `main` is always deployable. Nobody pushes to it directly; every change
  goes through a pull request, and CI must pass.
- Work on a short-lived branch such as `feat/qr-pairing` or
  `fix/resume-offset`.
- Pull requests are squash-merged, so **the PR title becomes the commit on
  `main`**. It must be a Conventional Commit too; CI checks it.
- Explain *why* in the PR description, and say how you tested it. For UI
  changes, list the devices and browsers you tried.

## Releases

[release-please](https://github.com/googleapis/release-please) reads the
commits on `main`, keeps a release pull request open with the next version
and the changelog, and tags the release when that PR is merged. Do not edit
`CHANGELOG.md` by hand.

## No personal values, no secrets

- Domains, LAN addresses, emails and tokens come from `deploy/.env`, which is
  ignored by Git. Docs and examples use `drop.example.com` and `192.168.1.1`.
- Commit with your GitHub `noreply` email address if you want to keep your
  personal address out of the public history.
- If a secret is ever committed, rotate it first. Rewriting history comes
  second, because clones and forks may already have it.
