# Make Targets Reference

Every target defined in the [`Makefile`](../../Makefile). Run `make help` for the same list generated
from the file itself.

The Makefile switches `SHELL` to `pwsh.exe` on Windows, and has platform-specific build recipes.
Use a POSIX environment for release and license recipes. GNU Make is required on Windows
(`choco install make`).

## Build

| Target                | What it does                                                             |
| --------------------- | ------------------------------------------------------------------------ |
| `build`               | `fmt` + `vet`, then build to `bin/blip` (`bin/blip.exe` on Windows)   |
| `build-raw`           | Same build without the `fmt`/`vet` prerequisites                         |
| `build-current`       | Build for the host with `CGO_ENABLED=0` using PowerShell on Windows (`bin/blip.exe`) or the POSIX shell elsewhere |
| `build-linux`         | Cross-compile → `bin/linux/blip-amd64`                                  |
| `build-linux-arm64`   | Cross-compile → `bin/linux/blip-arm64`                                  |
| `build-darwin`        | Cross-compile → `bin/MacOS/blip-amd64`                                  |
| `build-darwin-arm64`  | Cross-compile → `bin/MacOS/blip-arm64`                                  |
| `build-windows`       | Cross-compile → `bin/windows/blip-amd64.exe`                            |
| `build-windows-arm64` | Cross-compile → `bin/windows/blip-arm64.exe`                            |
| `build-all`           | All six cross-compile targets                                            |
| `release`             | `clean fmt vet lint test license-check`, then trimmed, stripped static builds plus SHA256 checksums |
| `list-platforms`      | `go tool dist list`                                                       |
| `clean`               | Delete only the build directory (`./bin` by default)                      |

All builds stamp `main.Version`, `main.Commit`, and `main.BuildTime` via `-ldflags`. The `main`
package declares all three (`cmd/server/main.go`) and logs them on startup, so the stamped values
show up in the first log line. `release` additionally passes `-s -w` to strip the symbol table and
DWARF data.

`all`, `ci-local`, and `release` start with `clean`. On Windows and Unix, all four targets
preserve Go's shared build, test, and module caches. The three aggregate targets pass
`-count=1` to run tests afresh even when the compiled packages are cached.

Use a dedicated output directory. Cleanup recursively removes the literal path in
`BUILD_DIR` (default `./bin`). Make rejects an empty override because it could send
builds to the filesystem root. Quote the whole assignment when the path contains
spaces or brackets, as in `make 'BUILD_DIR=./release files/[1]' build-all`.
The build and run recipes read the path from the environment in both shells.

## Run

| Target       | What it does                                             |
| ------------ | -------------------------------------------------------- |
| `run`        | `build`, then run the binary in the foreground            |
| `dev`        | Run under [air](https://github.com/air-verse/air) with rebuild-on-save (config: `.air.toml`) |
| `docker-build` | `docker build -t blip:$(VERSION)` and tag `:latest`   |
| `docker-run` | `docker-build`, then run with `-p 127.0.0.1:8080:8080`              |

## Test

| Target                       | What it does                                                     |
| ---------------------------- | ---------------------------------------------------------------- |
| `test`                       | `go test -v -race ./...`                                          |
| `test-unit`                  | `./internal/...` only — the package-internal unit tests           |
| `test-integration`           | `./test/integration/...` only                                     |
| `test-coverage`              | All tests, including internal ones → `coverage.out` + `coverage.html` + a per-function summary |
| `test-coverage-unit`         | Same, unit tests only → `unit-coverage.*`                         |
| `test-coverage-integration`  | Same, integration tests only → `integration-coverage.*`           |
| `race`                       | `go test -race ./...` without `-v`                                |
| `bench`                      | `go test -run '^$' -bench=. -benchmem ./...` — hot-path benchmarks in `internal/server` |

## Quality and dependencies

| Target          | What it does                                                    |
| --------------- | --------------------------------------------------------------- |
| `fmt`           | `go fmt ./...`                                                   |
| `vet`           | `go vet ./...`                                                   |
| `lint`          | `golangci-lint run --config .golangci.yml`                       |
| `lint-fix`      | Same with `--fix`                                                |
| `security-scan` | `govulncheck ./...` then `gosec ./...`                           |
| `deps-check`    | `go list -u -m all` then `govulncheck ./...`                     |
| `deps-update`   | `go get -u ./...` and `go mod tidy`                              |
| `license-check` | Generate `licenses.txt` from local server module and toolchain licenses                            |
| `deps-graph`    | `go mod graph` piped to Graphviz `dot` → `deps-graph.png`         |
| `all`           | `clean fmt vet lint test build`                                  |
| `ci-local`      | `clean fmt vet lint test-coverage security-scan deps-check build` |

`install-tools` installs golangci-lint, govulncheck, gosec, goimports, and air with `go install`,
each at a pinned version (golangci-lint and govulncheck at the versions CI uses).

`make docs` serves this module with the Makefile's pinned version of `pkgsite`.
Open [the server package](http://localhost:6060/github.com/maltemindedal/blip/internal/server)
after the listener starts. The first run downloads the tool through Go's module cache.
Pkgsite may look up the module path and version on deps.dev for an external link.
Include the module path in `GOPRIVATE` to suppress that lookup for private modules.
Stop the server with Ctrl+C. For terminal output use `go doc ./internal/server`.

`deps-graph` needs Graphviz on `PATH`.

## Related

- [Building and releasing](../guides/building-and-releasing.md) — when to use which target
- [Testing](../guides/testing.md) — how the suite is organized
- [Contributing](../../CONTRIBUTING.md) — the checks CI runs
