# Releasing

Releases are built with [GoReleaser](https://goreleaser.com) (`.goreleaser.yaml`). Pushing a `v*` tag runs `.github/workflows/release.yaml`, which builds the UI, cross-compiles the server for Linux, macOS and Windows (amd64 and arm64), and publishes the archives to a GitHub release. The Docker workflow pushes the scanned image to `ghcr.io/nils-witt/tmd-units` with the semver tags and `latest`; pushes to `main` publish the `main` tag. The version is stamped into the binary and logged at startup.

Try a local build without publishing with `goreleaser release --snapshot --clean` (output in `dist/`).

Changes an operator has to act on go into [Upgrading](../operations/upgrading.md), newest release first.
