package repocheck

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var (
	documentedTarget = regexp.MustCompile(`^## ([A-Za-z0-9_.-]+):`)
	ruleLine         = regexp.MustCompile(`^([A-Za-z0-9_.-]+)\s*:([^=]|$)`)
)

func documentedTargets(t *testing.T) []string {
	t.Helper()
	var names []string
	eachLine(readFile(t, "Makefile"), func(_ int, line string) {
		if m := documentedTarget.FindStringSubmatch(line); m != nil {
			names = append(names, m[1])
		}
	})
	if len(names) == 0 {
		t.Fatal("Makefile has no `## target: description` lines; `make help` and this check both read them")
	}
	return names
}

// TestMakefileDocumentedTargetsHaveRules fails when a `## name:` help comment
// is not followed by the `name:` rule line. Deleting only the rule line leaves
// its recipe attached to the previous target, which make accepts silently.
//
// It does not check that a rule's recipe works; the dry run below does that.
func TestMakefileDocumentedTargetsHaveRules(t *testing.T) {
	t.Parallel()
	lines := strings.Split(readFile(t, "Makefile"), "\n")
	for i, line := range lines {
		m := documentedTarget.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		j := i + 1
		for j < len(lines) && (strings.HasPrefix(lines[j], "#") || strings.TrimSpace(lines[j]) == "") {
			j++
		}
		got := ""
		if j < len(lines) {
			if r := ruleLine.FindStringSubmatch(lines[j]); r != nil {
				got = r[1]
			}
		}
		if got != m[1] {
			t.Errorf("Makefile:%d documents target %q but the next rule line is %q (line %d). "+
				"Restore the `%s: <prerequisites>` line directly above its recipe in Makefile; "+
				"without it the recipe runs inside the previous target.",
				i+1, m[1], strings.TrimSpace(lines[min(j, len(lines)-1)]), j+1, m[1])
		}
	}
}

// TestMakefilePhonyTargets reads literal .PHONY declarations. It does not
// expand Make variables or evaluate conditional blocks.
func TestMakefilePhonyTargets(t *testing.T) {
	t.Parallel()
	phony := map[string]bool{}
	eachLine(readFile(t, "Makefile"), func(_ int, line string) {
		if names, ok := strings.CutPrefix(line, ".PHONY:"); ok {
			for name := range strings.FieldsSeq(names) {
				phony[name] = true
			}
		}
	})
	for _, name := range documentedTargets(t) {
		if !phony[name] {
			t.Errorf("Makefile: add %q to .PHONY so a file of that name cannot suppress its recipe", name)
		}
	}
}

// TestMakefileDryRunsEveryDocumentedTarget runs `make -n <target>` for each
// documented target, so an undefined prerequisite or a syntax error in the
// Makefile fails here instead of when someone first runs the target. A dry run
// prints recipes without executing them, so it needs no network and does not
// run `clean`.
//
// It does not run any recipe, so it cannot see a recipe that fails when
// executed. It is skipped, not failed, where make is not installed.
func TestMakefileDryRunsEveryDocumentedTarget(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not on PATH; Makefile targets were not dry-run")
	}
	root := repoRoot(t)
	for _, name := range documentedTargets(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			//nolint:gosec // name comes from the repository's own Makefile
			cmd := exec.CommandContext(ctx, "make", "-n", name)
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("`make -n %s` failed (%v): %s\nFix the rule or prerequisite in Makefile, or delete the `## %s:` help line if the target is gone.",
					name, err, lastLine(out), name)
			}
		})
	}
}

// TestMakefilePreservesGoCaches checks the commands printed for both shells.
// It does not execute the recipes or inspect scripts they might call.
func TestMakefilePreservesGoCaches(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not on PATH")
	}
	if !regexp.MustCompile(`(?m)^export BUILD_DIR=\./bin\r?$`).MatchString(readFile(t, "Makefile")) {
		t.Error("Makefile: export BUILD_DIR with ./bin as its default for both cleanup recipes")
	}
	for _, platform := range []struct{ os, remove string }{
		{"Unix", `rm -rf -- "$BUILD_DIR"`},
		{"Windows_NT", "Remove-Item -LiteralPath $env:BUILD_DIR -Recurse -Force -ErrorAction Stop"},
	} {
		for _, target := range []string{
			"clean", "all", "ci-local", "release",
			"test all", "test release", "test-coverage ci-local", "all FRESH_TESTS=",
		} {
			t.Run(platform.os+"/"+target, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
				defer cancel()
				// Supply stamps so neither shell needs to run during expansion.
				//nolint:gosec // platforms and targets are literals above
				cmd := exec.CommandContext(ctx, "make", "-n", "OS="+platform.os,
					"VERSION=dev", "COMMIT=unknown", "BUILD_TIME=test")
				cmd.Args = append(cmd.Args, strings.Fields(target)...)
				cmd.Dir = repoRoot(t)
				if target == "clean" {
					cmd.Args = append(cmd.Args, "BUILD_DIR=./test build/[1]")
				}
				cmd.Env = append(cmd.Environ(), "MAKEFLAGS=", "GNUMAKEFLAGS=", "MFLAGS=")
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("make -n %s failed (%v): %s", target, err, lastLine(out))
				}
				if target != "clean" && !strings.Contains(string(out), "-race -count=1 ") {
					t.Errorf("Makefile: %s should run fresh tests:\n%s", target, out)
				}
				if !strings.Contains(string(out), platform.remove) || strings.Contains(string(out), "go clean") {
					t.Errorf("Makefile: %s should remove one literal build path without running go clean:\n%s", target, out)
				}
			})
		}
	}
}

// TestEmptyBuildDirectory checks Make's expansion without writing a binary.
func TestEmptyBuildDirectory(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not on PATH")
	}
	cmd := exec.CommandContext(t.Context(), "make", "-n", "BUILD_DIR=", "VERSION=dev", "COMMIT=unknown", "BUILD_TIME=test", "build-raw")
	cmd.Dir = repoRoot(t)
	cmd.Env = append(cmd.Environ(), "MAKEFLAGS=", "GNUMAKEFLAGS=", "MFLAGS=")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "BUILD_DIR must not be empty") {
		t.Errorf("Makefile: reject an empty BUILD_DIR before expanding output paths (%v):\n%s", err, out)
	}
}

// TestBuildOutputPaths checks the generated shell commands. It does not run
// the server, remove files or build release artifacts.
func TestBuildOutputPaths(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not on PATH")
	}
	for _, platform := range []struct{ os, root, run string }{
		{"Unix", "$BUILD_DIR", `"$BUILD_DIR/blip"`},
		{"Windows_NT", "$env:BUILD_DIR", `& "$env:BUILD_DIR/blip.exe"`},
	} {
		t.Run(platform.os, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			//nolint:gosec // the platform names are literal test cases above
			cmd := exec.CommandContext(ctx, "make", "-n", "OS="+platform.os,
				"BUILD_DIR=./release files/[1]", "VERSION=dev", "COMMIT=unknown", "BUILD_TIME=test",
				"build-current", "build-raw", "build-all", "run")
			if platform.os == "Unix" {
				cmd.Args = append(cmd.Args, "release")
			}
			cmd.Dir = repoRoot(t)
			cmd.Env = append(cmd.Environ(), "MAKEFLAGS=", "GNUMAKEFLAGS=", "MFLAGS=")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("make -n failed: %v: %s", err, out)
			}
			commands := strings.ReplaceAll(string(out), "\r\n", "\n")
			if strings.Contains(commands, "release files") || !strings.Contains(commands, "\n"+platform.run+"\n") {
				t.Errorf("Makefile: use the exported BUILD_DIR as a quoted path for build and run on %s", platform.os)
			}
			for line := range strings.SplitSeq(commands, "\n") {
				if strings.Contains(line, "go build ") && (!strings.Contains(line, `-o "`+platform.root+"/") ||
					!strings.HasSuffix(line, `" ./cmd/server`)) {
					t.Errorf("Makefile: quote the build output path in %s", line)
				}
			}
			if platform.os == "Unix" && !strings.Contains(commands, `for dir in "$BUILD_DIR/linux" "$BUILD_DIR/MacOS" "$BUILD_DIR/windows"`) {
				t.Error("Makefile: quote each destination when copying release notices")
			}
		})
	}
}

// TestBuildCurrentOnWindows inspects the PowerShell recipe on any host.
func TestBuildCurrentOnWindows(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not on PATH")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "make", "-n", "OS=Windows_NT",
		"VERSION=dev", "COMMIT=unknown", "BUILD_TIME=test", "build-current")
	cmd.Dir = repoRoot(t)
	cmd.Env = append(cmd.Environ(), "MAKEFLAGS=", "GNUMAKEFLAGS=", "MFLAGS=")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "$env:CGO_ENABLED='0'; go build ") ||
		!strings.Contains(string(out), `-o "$env:BUILD_DIR/blip.exe" ./cmd/server`) {
		t.Errorf("Makefile: build-current needs a PowerShell build of blip.exe (%v):\n%s", err, out)
	}
}

// TestReleaseChecksumFallback hides sha256sum and verifies the manifest even
// when a previous checksums.txt is already in the output directory.
func TestReleaseChecksumFallback(t *testing.T) {
	t.Parallel()
	shasum, lookupErr := exec.LookPath("shasum")
	if lookupErr != nil {
		t.Skip("shasum is not on PATH")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is not on PATH")
	}
	dir := t.TempDir()
	if err := os.Symlink(shasum, filepath.Join(dir, "shasum")); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"amd64", "arm64", "licenses.txt", "checksums.txt"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(file), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-s", ".", "amd64", "arm64")
	cmd.Stdin = strings.NewReader(readFile(t, "scripts/checksums.sh"))
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "PATH="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generating checksums: %v: %s", err, out)
	}
	verify := exec.CommandContext(ctx, "shasum", "-a", "256", "-c", "checksums.txt")
	verify.Dir = dir
	out, err := verify.CombinedOutput()
	if err != nil || string(out) != "amd64: OK\narm64: OK\nlicenses.txt: OK\n" {
		t.Fatalf("verifying checksums: %v: %s", err, out)
	}
}

func lastLine(out []byte) string {
	s := strings.TrimSpace(string(out))
	return s[strings.LastIndex(s, "\n")+1:]
}
