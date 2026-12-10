// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package plan

import (
	"strings"
	"testing"

	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/host"
)

func machine() host.Facts {
	return host.Facts{
		Root: true, Systemd: true,
		Runtime: host.Runtime{Kind: "docker", Present: true, Usable: true, Compose: "v2"},
		Glibc:   host.Glibc{Version: "2.41", Major: 2, Minor: 41},
		Node:    host.Node{Present: true, Path: host.OwnPath, Version: "26.15.0", Major: 26},
	}
}

func shapes(server, console, webmail Shape) []Choice {
	return []Choice{{Server, server}, {Console, console}, {Webmail, webmail}}
}

func TestTheConsoleOnTheHostNeedsAWebServer(t *testing.T) {
	t.Setenv("INBUXA_CONSOLE_TARBALL", "/tmp/console.tar.gz")
	f := machine()
	for _, tc := range []struct {
		local bool
		proxy string
		ok    bool
	}{
		{false, "caddy", true}, {false, "snippets", true}, {false, "none", false}, {true, "", false},
	} {
		o := Options{Domain: "example.org", Local: tc.local, Proxy: tc.proxy, Choices: shapes(Container, Host, Container)}
		_, err := Build(f, o)
		if (err == nil) != tc.ok {
			t.Errorf("local=%v proxy=%q: err = %v", tc.local, tc.proxy, err)
		}
		if err != nil && !strings.Contains(err.Error(), "web server") {
			t.Errorf("the refusal does not say why: %v", err)
		}
	}
}

func TestHostFrontEndsComeFromTheirReleases(t *testing.T) {
	f := machine()
	if a := Available(f, Console, Host); !a.OK {
		t.Errorf("console host with a pinned release: %+v", a)
	}
	if a := Available(f, Webmail, Host); !a.OK {
		t.Errorf("webmail host with a pinned release and Node 26: %+v", a)
	}
	f.Node = host.Node{Present: true, Path: "/usr/bin/node", Major: 26}
	if a := Available(f, Webmail, Host); a.OK || !strings.Contains(a.Why, "own Node") {
		t.Errorf("the system's Node was accepted for the webmail: %+v", a)
	}
	// ...and the installer offers to fetch its own
	p, err := Build(f, Options{Domain: "example.org", InstallDeps: true, Choices: shapes(Container, Container, Host)})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Needs) != 1 || p.Needs[0].Name != "node" {
		t.Errorf("needs = %+v", p.Needs)
	}
}

func TestTheSurveyOffersWhatTheInstallerCanAdd(t *testing.T) {
	f := machine()
	f.Node = host.Node{} // only the installer's own Node is missing
	text := SurveyText(f)
	if !strings.Contains(text, "host (with --install-deps: the webmail runs on the installer's own Node") {
		t.Errorf("a webmail on the host is refused rather than offered:\n%s", text)
	}
	if !strings.Contains(text, "node                   not installed (a host webmail runs on inbuxa's own Node 26; --install-deps adds it)") {
		t.Errorf("the node line doesn't make the same offer:\n%s", text)
	}
	f.Node = host.Node{Present: true, Version: "22.14.0", Major: 22, Path: "/usr/bin/node"}
	if text := SurveyText(f); !strings.Contains(text, "22.14.0 at /usr/bin/node (not used:") || strings.Contains(text, "too old") {
		t.Errorf("a system Node is judged rather than reported:\n%s", text)
	}
	f.Systemd = false // and this, nothing installs
	if text := SurveyText(f); !strings.Contains(text, "host (no: a host install needs systemd") {
		t.Errorf("a machine without systemd is offered a host webmail:\n%s", text)
	}
}

func TestTheDomainComesFromTheServerAddress(t *testing.T) {
	for in, want := range map[string]string{
		"https://mail.example.org":          "example.org",
		"https://mail.example.org:8443/x":   "example.org",
		"http://mail.example.org/":          "example.org",
		"mail.example.org":                  "example.org",
		"mail.example.org:443":              "example.org",
		"https://example.org":               "example.org",
		"https://mail":                      "mail",
		"https://203.0.113.5":               "",
		"https://203.0.113.5:443":           "",
		"https://[2001:db8::1]":             "",
		"https://[2001:db8::1]:443":         "",
		"[2001:db8::1]:443":                 "",
		"https://[fe80::1%25eth0]:443/jmap": "",
		"":                                  "",
	} {
		if got := DomainFromServerURL(in); got != want {
			t.Errorf("DomainFromServerURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTheSurveySaysWhenItWouldNotRunTheInstallersNode(t *testing.T) {
	f := machine()
	why := host.OwnPath + " belongs to user ID 1001, not root"
	f.Node = host.Node{Present: true, Path: host.OwnPath, Untrusted: why}
	text := SurveyText(f)
	if !strings.Contains(text, "inbuxa's own at "+host.OwnPath+", not run: "+why+" (--install-deps replaces it)") {
		t.Errorf("the node line:\n%s", text)
	}
	if !strings.Contains(text, "host (with --install-deps: the webmail runs on the installer's own Node, which was not run: "+why) {
		t.Errorf("the webmail's host shape:\n%s", text)
	}
}
