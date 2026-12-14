package repocheck

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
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
	for _, platform := range []struct{ os, remove string }{
		{"Unix", "rm -rf ./bin"},
		{"Windows_NT", "Remove-Item -Recurse -Force ./bin"},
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
				// Test the defaults even when a parent make overrides BUILD_DIR.
				cmd.Env = append(cmd.Environ(), "MAKEFLAGS=", "GNUMAKEFLAGS=", "MFLAGS=")
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("make -n %s failed (%v): %s", target, err, lastLine(out))
				}
				if target != "clean" && !strings.Contains(string(out), "-race -count=1 ") {
					t.Errorf("Makefile: %s should run fresh tests:\n%s", target, out)
				}
				if !strings.Contains(string(out), platform.remove) || strings.Contains(string(out), "go clean") {
					t.Errorf("Makefile: %s should remove ./bin without running go clean:\n%s", target, out)
				}
			})
		}
	}
}

func lastLine(out []byte) string {
	s := strings.TrimSpace(string(out))
	return s[strings.LastIndex(s, "\n")+1:]
}

// TestMakefileTestWorkers records the flags passed to Go, without running a
// nested test suite. Go applies repeated flags in order, last value wins.
func TestMakefileTestWorkers(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the Makefile uses the worker helper only on Unix")
	}
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not on PATH")
	}
	// Never fall through to a real go test if the stub cannot execute.
	dir, err := filepath.Abs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(dir, filepath.ListSeparator) {
		t.Skip("the temporary directory cannot be a single PATH entry")
	}
	for _, name := range []string{"sh", "sed", "echo"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("%s is not on PATH", name)
		}
		if err := os.Symlink(path, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	const stub = `#!/bin/sh
case "$1" in
    tool) printf '  -c int\n    concurrency (default %s)\n' "$GOMAXPROCS" ;;
    env)
        # Simulate a persisted setting. A plain go env would return JSON.
        [ -z "$GOFLAGS" ] || exit 1
        [ "$*" = "env -json=false -u=false -w=false -changed=false GOFLAGS" ] || exit 1
        echo "-json -short" ;;
    *) echo "$GOFLAGS $*" ;;
esac
`
	// #nosec G306 -- make must execute this owner-only stub in the test's private directory.
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(stub), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ hint, procs, flags, want string }{
		{"", "8", "-short", "-short"},
		{"2", "8", "-short", "-p=2 -short"},
		{"2", "8", "-json -short", "-p=2 -json -short"},
		{"2", "8", "", "-p=2 -json -short"},
		{"1", "8", "-p=3", "-p=1 -p=3"},
		{"4", "1", "-short", "-short"},
		{"4", "2", "-short", "-short"},
		{"2", "", "-short", "-short"},
		{"0", "8", "-short", "-short"},
		{"2 -race=false", "8", "-short", "-short"},
		{"9999999999999999999999", "8", "-short", "-short"},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		cmd := exec.CommandContext(ctx, "make", "-s", "race", "OS=Unix")
		cmd.Dir = repoRoot(t)
		cmd.Env = append(cmd.Environ(), "PATH="+dir, "MAKEFLAGS=", "MFLAGS=", "GNUMAKEFLAGS=",
			"AGENT_TEST_WORKERS="+tc.hint, "GOMAXPROCS="+tc.procs, "GOFLAGS="+tc.flags)
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil || lastLine(out) != tc.want+" test -race ./..." {
			t.Errorf("make race with %+v: %v\n%s", tc, err, out)
		}
	}
}
