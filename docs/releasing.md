# Releasing

Releases are cut by pushing a `v*` tag. The `release` workflow
(`.github/workflows/release.yml`) then:

1. runs `go test ./...`;
2. takes the release notes from the matching section of `CHANGELOG.md`
   (`scripts/release-notes.sh`) and fails if that section is missing or empty;
3. builds binaries for darwin, linux and windows (amd64, arm64) with goreleaser and
   publishes a GitHub Release with the archives and `SHA256SUMS`;
4. only after step 3 succeeds, builds the multi-arch image and pushes
   `ghcr.io/shidoh/tamx:<tag>` and `:<version>`; `:latest` moves only for
   non-pre-release tags.

## Checklist

1. Move the entries under `## [Unreleased]` in `CHANGELOG.md` into a new section
   `## [X.Y.Z] - YYYY-MM-DD`, written for users. Keep the `[Unreleased]` heading,
   and update the compare links at the bottom of the file.
2. If the default image tag of the Helm chart should follow, bump `version` and
   `appVersion` in `deploy/helm/tamx/Chart.yaml`.
3. Check the notes locally: `scripts/release-notes.sh vX.Y.Z`.
4. Run `go vet ./... && go test ./... && go test -tags e2e ./e2e/...`.
5. Commit (`chore: release vX.Y.Z`), then tag and push:

   ```sh
   git tag -a vX.Y.Z -m "tamx vX.Y.Z"
   git push origin main vX.Y.Z
   ```

6. Watch the run: `gh run watch` (or the Actions tab). If it fails before the
   GitHub Release is published, fix the cause, delete the tag locally and on the
   remote, and tag again.

## Versions

Semantic Versioning. Until 1.0.0, a minor bump (0.x.0) may break the API or the
config format; say so in the changelog under `### Changed` with the migration step.
Pre-releases use a suffix (`v0.2.0-rc1`); goreleaser marks them as pre-releases and
they never move `:latest`.
