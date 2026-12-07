# Contributing

Thanks for helping. Bug reports, fixes and documentation improvements are welcome; for a larger
feature, open an issue first so we can agree on the approach.

## Build and test

Go version: see `go.mod`.

```sh
go build -o tamx ./cmd/tamx
go vet ./...
go test ./...
go test -tags e2e ./e2e/...      # end-to-end tests: start a real server and clients
```

CI runs the same on Linux, macOS and Windows (end-to-end on Linux and macOS); on Linux the tests
run with the race detector (`go test -race ./...`).

## Changes

- Add or update tests with the change; fix the cause, not the symptom.
- Update `docs/` and add a line under `## [Unreleased]` in `CHANGELOG.md` for anything users notice.
- Commit messages are one line in English, in conventional style: `fix: reject empty group name`,
  `feat: ...`, `docs: ...`, `test: ...`, `chore: ...`.
- Use neutral examples (`sam`, `jack`, team `corp`, `example.com`). No real names, hosts, tokens or
  other personal data in code, tests, docs or issues.
- Report security problems privately, see [SECURITY.md](SECURITY.md).

## License

By contributing you agree that your contribution is licensed under AGPL-3.0, like the rest of the project.
