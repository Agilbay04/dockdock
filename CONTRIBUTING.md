# Contributing

Keep changes local unless publication is explicitly authorized. Building/testing does not authorize a Git commit, push, tag, remote change or release.

## Development checks

Use the Go version declared in `go.mod` on PATH, Python 3.9+ for packaging/Unix installer tests, and an interactive terminal for manual UI checks. Unit tests do not require Docker:

```sh
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
```

Check `gofmt -l cmd internal` without rewriting unrelated files. Write a failing regression before behavioral fixes; retain raw-source, endpoint, identity, private-registry and confirmation guards. Use neutral synthetic fixtures, not personal/employer data. Real Docker mutation tests must use explicitly owned disposable fixtures, never existing user resources.

Installer tooling tests need a native `bin/dockdock` test binary. In a clean disposable checkout, build it with `go build -o bin/dockdock ./cmd/dockdock`, then run `python3 -m unittest discover -s scripts -p 'test_*.py' -v`. Tests install only into temporary destinations. Do not overwrite an existing trusted local binary for convenience. Windows smoke is `scripts/test_install_windows.ps1 -Binary PATH_TO_TRUSTED_EXE`, on native Windows under normal permitted policy. Do not run Windows Unix-permission tests as if they established equivalent ACL privacy.

## Prepared CI

`.github/workflows/ci.yml` uses official checkout/setup-go actions pinned to upstream commit SHAs, `go-version-file: go.mod`, read-only contents permission, no persistent checkout credentials, no project secrets, explicit concurrency and timeouts. It runs only after a future authorized push/PR/manual dispatch. No hosted run has been established by preparing these files.

- Linux/macOS native unit tests, race detector, vet, formatting and temporary-destination Unix installer tests.
- Native Windows build and PowerShell installer smoke only. The application security suite remains blocked on a proper native Unix-mode/ACL portability review; no security tests are silently skipped or weakened.
- Offline release builder cross-compiles Linux/macOS/Windows amd64 and arm64 after an explicit dependency download step. Nothing is uploaded or published.
- Pinned Gitleaks scans Git history with redacted findings; govulncheck scans reachable vulnerabilities; actionlint validates the workflow. Their dependencies are tooling-only, not application `go.mod` changes. Scanners need network/database access; failures/findings must be reviewed, not suppressed to manufacture a green run.

The Go directive in `go.mod` is the single toolchain version source for both development and CI. It currently requires Go 1.27.5, verified in the official public download inventory. Keep this patched toolchain aligned with the version used for tests and vulnerability scans; do not select an older unpatched baseline merely because the code compiles with it. Reverify action/tool pins with official upstream metadata when updating.

Before a release, freeze source, rerun tests and candidate-bound real terminal/Docker checks, rebuild all six artifacts from that source, verify hashes and test each advertised native platform. Follow [INSTALL.md](INSTALL.md). Do not publish private verification notes, binaries, archives, `.env`, keys, logs or local paths. `VERIFICATION.md` is intentionally ignored local evidence, not public documentation.
