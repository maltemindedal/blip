package repocheck

import (
	"encoding/json"
	"go/ast"
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestRequirementLinks checks references, not the strength of the assertions.
// Changing or retiring an ID still needs review of the affected contract.
func TestRequirementLinks(t *testing.T) {
	t.Parallel()
	const file = "docs/requirements.json"
	var entries []struct {
		ID        string   `json:"id"`
		Statement string   `json:"statement"`
		Source    string   `json:"source"`
		Tests     []string `json:"tests"`
	}
	if err := json.Unmarshal([]byte(readFile(t, file)), &entries); err != nil || len(entries) == 0 {
		t.Fatalf("%s: expected a nonempty requirement list: %v", file, err)
	}
	root, err := os.OpenRoot(repoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	tests := map[string]bool{}
	testName := regexp.MustCompile(`^(Test|Fuzz)[A-Z0-9_]`)
	for _, g := range parseGo(t, "internal", "test", ".agents/skills/verify-blip/wsclient") {
		if !isTestFile(g.path) {
			continue
		}
		for _, decl := range g.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if ok && fn.Recv == nil && testName.MatchString(fn.Name.Name) {
				tests[fn.Name.Name] = true
			}
		}
	}
	seen := map[string]bool{}
	id := regexp.MustCompile(`^[A-Z]+-[0-9]{3}$`)
	for _, entry := range entries {
		if !id.MatchString(entry.ID) || seen[entry.ID] || strings.TrimSpace(entry.Statement) == "" || len(entry.Tests) == 0 {
			t.Errorf("%s: %q needs a unique stable ID, statement and tests", file, entry.ID)
		}
		seen[entry.ID] = true
		if info, err := root.Stat(entry.Source); err != nil || !info.Mode().IsRegular() {
			t.Errorf("%s: %s needs a repository file, got %q", file, entry.ID, entry.Source)
		}
		for _, name := range entry.Tests {
			if !tests[name] {
				t.Errorf("%s: %s names missing test %q", file, entry.ID, name)
			}
		}
	}
}
