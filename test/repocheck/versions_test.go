package repocheck

import (
	"regexp"
	"strings"
	"testing"
)

var versionedFiles = []string{"Makefile", "Dockerfile", ".github/workflows/ci.yml"}

func textFiles(t *testing.T, extra ...string) []string {
	t.Helper()
	return append(markdownFiles(t), extra...)
}

var goVersionMention = regexp.MustCompile(`\bGo (1\.\d+(?:\.\d+)?)\b|golang:(1\.\d+(?:\.\d+)?)`)

// TestGoVersionAgreesWithGoMod fails when a doc or the Dockerfile names a Go
// version other than the `go` line in go.mod. The builder image runs with
// GOTOOLCHAIN=local, so a stale Dockerfile tag fails the image build.
//
// It reads "Go 1.x" and "golang:1.x" only; a version written another way, such
// as "go1.26", is not seen.
func TestGoVersionAgreesWithGoMod(t *testing.T) {
	t.Parallel()
	m := regexp.MustCompile(`(?m)^go (\S+)`).FindStringSubmatch(readFile(t, "go.mod"))
	if m == nil {
		t.Fatal("go.mod has no `go` line")
	}
	want := m[1]
	inDockerfile := 0
	for _, f := range textFiles(t, "Dockerfile") {
		eachLine(readFile(t, f), func(n int, line string) {
			for _, mm := range goVersionMention.FindAllStringSubmatch(line, -1) {
				if f == "Dockerfile" {
					inDockerfile++
				}
				if got := mm[1] + mm[2]; got != want {
					t.Errorf("%s:%d says Go %s but go.mod says %s. Edit %s to %s; go.mod is the source.",
						f, n, got, want, f, want)
				}
			}
		})
	}
	if inDockerfile == 0 {
		t.Errorf("Dockerfile names no Go version this check can read. Keep the builder as `FROM golang:%s-alpine`, a literal tag, so a stale version fails here.", want)
	}
}

// TestDockerTargetArgs checks the declarations, not the compiled image.
func TestDockerTargetArgs(t *testing.T) {
	t.Parallel()
	dockerfile := strings.ReplaceAll(readFile(t, "Dockerfile"), "\r\n", "\n")
	for _, arg := range []string{"TARGETOS", "TARGETARCH"} {
		if !strings.Contains(dockerfile, "\nARG "+arg+"\n") {
			t.Errorf("Dockerfile: declare ARG %s without a default so BuildKit supplies the target platform", arg)
		}
	}
}

type tool struct {
	name    string
	inCI    func(ci string) string
	mention *regexp.Regexp
}

var tools = []tool{
	{
		name:    "golangci-lint",
		inCI:    golangciVersionInCI,
		mention: regexp.MustCompile(`golangci-lint(?:/v2/cmd/golangci-lint)?[@ ](v\d+\.\d+\.\d+|latest)`),
	},
	{
		name: "govulncheck",
		inCI: func(ci string) string {
			if m := regexp.MustCompile(`govulncheck@(v\d+\.\d+\.\d+)`).FindStringSubmatch(ci); m != nil {
				return m[1]
			}
			return ""
		},
		mention: regexp.MustCompile(`govulncheck@(v\d+\.\d+\.\d+|latest)`),
	},
}

func golangciVersionInCI(ci string) string {
	inStep := false
	version := regexp.MustCompile(`^\s*version:\s*(v\d+\.\d+\.\d+)`)
	for line := range strings.SplitSeq(ci, "\n") {
		switch {
		case strings.Contains(line, "golangci/golangci-lint-action@"):
			inStep = true
		case inStep && strings.HasPrefix(strings.TrimSpace(line), "- "):
			inStep = false
		case inStep:
			if m := version.FindStringSubmatch(line); m != nil {
				return m[1]
			}
		}
	}
	return ""
}

// TestToolPinsAgreeWithCI fails when a file pins golangci-lint or govulncheck
// to a version other than the one .github/workflows/ci.yml pins, or leaves
// either on @latest. CI is the source because it is the gate; the @latest rule
// is separate because a file that says @latest never disagrees with a file
// that also says @latest.
//
// It covers only these two tools. TestDocsServerRecipe checks pkgsite.
// A pin written in a form the patterns above do not match is not seen.
func TestToolPinsAgreeWithCI(t *testing.T) {
	t.Parallel()
	ci := readFile(t, ".github/workflows/ci.yml")
	files := textFiles(t, versionedFiles...)
	for _, tl := range tools {
		want := tl.inCI(ci)
		if want == "" {
			t.Fatalf(".github/workflows/ci.yml pins no %s version the check can read; restore the pin (golangci-lint: `version: vX.Y.Z` under golangci-lint-action; govulncheck: `govulncheck@vX.Y.Z` in the run line)", tl.name)
		}
		for _, f := range files {
			eachLine(readFile(t, f), func(n int, line string) {
				for _, m := range tl.mention.FindAllStringSubmatch(line, -1) {
					switch got := m[1]; {
					case got == "latest":
						t.Errorf("%s:%d installs %s@latest. Pin it to %s, the version in .github/workflows/ci.yml.", f, n, tl.name, want)
					case got != want:
						t.Errorf("%s:%d pins %s %s but .github/workflows/ci.yml pins %s. Edit %s to %s; ci.yml is the source.", f, n, tl.name, got, want, f, want)
					}
				}
			})
		}
	}
}

func TestDocsServerRecipe(t *testing.T) {
	t.Parallel()
	recipe := regexp.MustCompile(`(?m)^\s*@?go run golang\.org/x/pkgsite/cmd/pkgsite@v\d+\.\d+\.\d+ -http=localhost:6060 -list=false \.\s*$`)
	if !recipe.MatchString(readFile(t, "Makefile")) {
		t.Error("Makefile: run a pinned pkgsite for the local module on localhost:6060")
	}
}

func TestDistributionInputs(t *testing.T) {
	t.Parallel()
	makefile := readFile(t, "Makefile")
	if strings.Count(makefile, "sh scripts/checksums.sh") != 3 {
		t.Error("Makefile: generate checksums from explicit release files for Linux, macOS and Windows")
	}
	for _, fragment := range []string{"--build-arg VERSION=$(VERSION)", "--build-arg COMMIT=$(COMMIT)", "git show -s --format=%cI HEAD", "sh scripts/notices.sh"} {
		if !strings.Contains(makefile, fragment) {
			t.Errorf("Makefile: missing %q in distribution recipes", fragment)
		}
	}
	dockerfile := readFile(t, "Dockerfile")
	for line := range strings.SplitSeq(dockerfile, "\n") {
		if strings.HasPrefix(line, "FROM ") && !regexp.MustCompile(`@sha256:[0-9a-f]{64}( |$)`).MatchString(line) {
			t.Errorf("Dockerfile: pin the manifest index for %q", line)
		}
	}
	// A digest pin can lag behind security updates in the stable repository.
	// Trivy checks the actual packages in the candidate image.
	_, runtime, _ := strings.Cut(dockerfile, "FROM alpine:")
	tag, _, ok := strings.Cut(runtime, "@")
	if !ok || tag == "" {
		t.Fatal("Dockerfile: expected a digest-pinned Alpine runtime tag")
	}
	for _, guide := range []string{"docs/guides/running-with-docker.md", "docs/guides/building-and-releasing.md"} {
		if !strings.Contains(readFile(t, guide), "`alpine:"+tag+"`") {
			t.Errorf("%s: document alpine:%s to match the Dockerfile runtime", guide, tag)
		}
	}
	rootSteps, _, _ := strings.Cut(runtime, "\nUSER ")
	if !strings.Contains(rootSteps, "\nRUN apk upgrade --no-cache") {
		t.Error("Dockerfile: upgrade Alpine runtime packages before switching users")
	}
}

// TestCIActionPins checks literal action references in the CI workflow.
// It cannot verify the referenced commit or transitive actions.
func TestCIActionPins(t *testing.T) {
	t.Parallel()
	const workflow = ".github/workflows/ci.yml"
	action := regexp.MustCompile(`^\s*(?:-\s+)?uses:\s+(\S+)`)
	pin := regexp.MustCompile(`@[a-f0-9]{40}$`)
	seen := 0
	eachLine(readFile(t, workflow), func(n int, line string) {
		if ref := action.FindStringSubmatch(line); ref != nil {
			seen++
			if !pin.MatchString(ref[1]) {
				t.Errorf("%s:%d: pin %s to a verified commit", workflow, n, ref[1])
			}
		}
	})
	if seen == 0 {
		t.Fatal("no actions found in .github/workflows/ci.yml")
	}
}
