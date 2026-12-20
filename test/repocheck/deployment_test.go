package repocheck

import (
	"strings"
	"testing"
)

// TestHostProxyExamples checks the routing and admission directives in the
// guide. Syntax and runtime behavior still need the actual proxy binaries.
func TestHostProxyExamples(t *testing.T) {
	t.Parallel()
	const guide = "docs/guides/deploying-to-production.md"
	doc := strings.ReplaceAll(readFile(t, guide), "\r\n", "\n")
	for language, directives := range map[string][]string{
		"nginx": {
			"limit_conn_zone $binary_remote_addr zone=blip_ip:",
			"limit_conn_zone $server_name zone=blip_server:",
			"limit_conn blip_ip ", "limit_conn blip_server ", "limit_conn_status 429;",
			"location = /ws {", "location = / {", "location / { return 404; }",
		},
		"caddy": {"@relay path / /ws", "handle @relay {", "respond 404"},
	} {
		_, rest, found := strings.Cut(doc, "```"+language+"\n")
		example, _, closed := strings.Cut(rest, "\n```")
		if !found || !closed {
			t.Errorf("%s: missing %s example", guide, language)
			continue
		}
		for _, directive := range directives {
			if !strings.Contains(example, directive) {
				t.Errorf("%s: %s example needs %q", guide, language, directive)
			}
		}
	}
}

// TestServiceInstall checks the shipped unit and the documented installation
// commands. It cannot verify the permissions or drop-ins on an operator's host.
func TestServiceInstall(t *testing.T) {
	t.Parallel()
	const guide = "docs/guides/deploying-to-production.md"
	install := readFile(t, guide)
	if strings.Contains(install, "chown -R blip:blip /opt/blip") {
		t.Errorf("%s: the service account must not own the installation", guide)
	}
	for _, line := range []string{
		"install -d -o root -g root -m 0755 /opt/blip /opt/blip/bin",
		"install -o root -g root -m 0755 bin/linux/blip-amd64 /opt/blip/bin/blip",
	} {
		if !strings.Contains(install, line) {
			t.Errorf("%s: missing root-owned install step %q", guide, line)
		}
	}
	const file = "deploy/blip.service"
	unit := strings.ReplaceAll(readFile(t, file), "\r\n", "\n")
	for _, line := range []string{"User=blip", "Group=blip", "ExecStart=/opt/blip/bin/blip", "ProtectSystem=strict", "NoNewPrivileges=true"} {
		if !strings.Contains(unit, "\n"+line+"\n") {
			t.Errorf("%s: missing %s", file, line)
		}
	}
	if strings.Contains(unit, "ReadWritePaths=") || strings.Contains(unit, "ReadWriteDirectories=") {
		t.Errorf("%s: Blip needs no writable installation paths", file)
	}
}
