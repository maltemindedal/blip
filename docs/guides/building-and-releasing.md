# Building and Releasing

Build for your own machine, cross-compile for every supported platform, and cut a release.

Full target list: [Make targets reference](../reference/make-targets.md).

## Build for the current platform

```bash
make build
```

Runs `go fmt ./...` and `go vet ./...`, then writes `bin/blip` (`bin/blip.exe` on Windows).
Use `make build-raw` to skip the checks during a tight edit loop.

Without Make:

```bash
go build -o bin/blip ./cmd/server        # macOS / Linux
go build -o bin\blip.exe .\cmd\server    # Windows PowerShell
```

## Cross-compile

The server is pure Go with one direct dependency, so cross-compiling needs no toolchain beyond Go itself.

```bash
make build-linux           # bin/linux/blip-amd64
make build-linux-arm64     # bin/linux/blip-arm64
make build-darwin          # bin/MacOS/blip-amd64
make build-darwin-arm64    # bin/MacOS/blip-arm64
make build-windows         # bin/windows/blip-amd64.exe
make build-windows-arm64   # bin/windows/blip-arm64.exe
make build-all             # all six
```

Each target sets `CGO_ENABLED=0` with `GOOS`/`GOARCH`. For a platform without a Make target, set the
variables directly:

```bash
GOOS=freebsd GOARCH=amd64 go build -o bin/blip-freebsd-amd64 ./cmd/server
GOOS=linux GOARCH=arm GOARM=7 go build -o bin/blip-linux-armv7 ./cmd/server
```

`make list-platforms` prints everything Go supports.

## Release builds

```bash
make release
```

Run release recipes from a POSIX shell. This runs `clean fmt vet lint test license-check` first — a lint or test failure aborts the release — then builds
all six platforms with:

- `CGO_ENABLED=0` — static binary, runs on any distro and in `scratch`/`alpine` images
- `-trimpath` — removes local build paths. Compare hashes of two clean builds with identical inputs before claiming reproducibility
- `-ldflags="-s -w"` — symbol table and DWARF data stripped, roughly 30% smaller

It copies `licenses.txt` into each platform directory, then writes `checksums.txt` (SHA256) into each platform directory:

```
bin/
├── linux/    blip-amd64, blip-arm64, licenses.txt, checksums.txt
├── MacOS/    blip-amd64, blip-arm64, licenses.txt, checksums.txt
└── windows/  blip-amd64.exe, blip-arm64.exe, licenses.txt, checksums.txt
```

In each directory run `sha256sum -c checksums.txt` or `shasum -a 256 -c checksums.txt`.
The manifest covers the two named binaries and `licenses.txt`. The generator uses
`shasum` when `sha256sum` is unavailable. A missing input fails the release.

`make release` starts by removing `bin/` so stale files stay out of the checksums.
Go can reuse its shared build, test, and module caches.

### Version stamping

The Makefile passes `-X main.Version`, `-X main.Commit`, and `-X main.BuildTime`, which `main`
declares and logs in its first record at startup:

```
level=INFO msg="starting Blip server" version=v1.2.0 commit=48ab334 build_time=2026-07-23T13:51:57Z
```

The Dockerfile takes `VERSION`, `COMMIT` and `BUILD_TIME` as build arguments.
`make docker-build` supplies all three. Plain Docker builds default to dev and unknown values.
Check the startup record and image revision label against the approved commit.

On non-Windows hosts the values come from `git describe --tags --always --dirty`, `git rev-parse --short HEAD`
and the commit timestamp (`git show -s --format=%cI HEAD`). Supply explicit stamps for archives.
On Windows the Makefile defaults them to `dev`/`unknown` and stamps
only the build time.

## Release checks

Build from a clean checkout. Record the full commit, toolchain, module versions and base image
digests. Keep the binary notices beside the checksums. `make license-check` reads the licenses
of Blip, the Go toolchain and modules used by the server on the build host. Review all shipped
targets and the container package inventory separately. Missing or empty license files fail the
command. This inventory still needs license review before redistribution.

Retain the previous verified image or binary and configuration. Rehearse a stop, replacement,
reconnect and rollback with synthetic traffic. A checksum detects changes only when its source is
trusted. Sign the manifest through the distributor's trusted release process before public delivery.

## Container images

```bash
docker build -t blip:latest .
make docker-build             # tags blip:$(VERSION) and blip:latest
```

The multi-stage `Dockerfile` compiles with the same static/stripped flags and copies the binary into
`alpine:3.24`. Details in [Running with Docker](running-with-docker.md).

Multi-architecture images need buildx:

```bash
docker buildx create --use
docker buildx build --platform linux/amd64,linux/arm64 -t blip:latest --push .
```

The build stage reads buildx's `TARGETOS` and `TARGETARCH` build arguments, so each manifest entry
gets a binary for its own platform. Leave both unset to use BuildKit's target platform.

## Troubleshooting

**`go: cannot find main module`** — run the command from the repository root.

**Cross-compiled binary is much larger than expected** — you used `make build` rather than
`make release`; development builds keep symbols and debug info.

**macOS refuses to run a downloaded binary** — `xattr -d com.apple.quarantine bin/blip`.

**`permission denied` on Linux** — `chmod +x bin/blip`.

## Related

- [Make targets reference](../reference/make-targets.md) — every target
- [Running with Docker](running-with-docker.md) — image build and run
- [Deploying to production](deploying-to-production.md) — where the binary goes
- [Testing](testing.md) — the suite `make release` depends on
