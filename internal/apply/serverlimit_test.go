// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package apply

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/compose"
	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/state"
)

func renderCompose(t *testing.T, hostServer bool) string {
	t.Helper()
	dir := t.TempDir()
	s := &compose.Stack{
		Version: "test", Project: "inbuxa", Domain: "example.com", Email: "postmaster@example.com",
		MailHost: "mail.example.com", ConsoleHost: "admin.example.com", WebmailHost: "webmail.example.com",
		Server: !hostServer, HostServer: hostServer, Console: true, Webmail: true, Proxy: true,
		ServerImage: "s", ConsoleImage: "c", WebmailImage: "w", CaddyImage: "k",
		ServerBind: "127.0.0.1:8081", ConsoleBind: "127.0.0.1:8082", WebmailBind: "127.0.0.1:8080",
		Subnet: "172.31.253.0/24", MailPorts: []int{25},
		ServerPublicURL: "https://mail.example.com", ConsoleURL: "https://admin.example.com", WebmailURL: "https://webmail.example.com",
	}
	if _, err := compose.Write(dir, s); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// An install from before #122 gets exactly what a new one is written with,
// in the same place.
func TestAddServerLimitMatchesTemplate(t *testing.T) {
	now := renderCompose(t, false)
	if strings.Count(now, serverLimitBlock) != 1 {
		t.Fatalf("the template's server block is not serverLimitBlock:\n%s", now)
	}
	before := strings.Replace(now, serverLimitBlock, "", 1)
	got, added := addServerLimit(before)
	if !added || got != now {
		t.Errorf("added %v; got\n%s\nwant\n%s", added, got, now)
	}
	if _, again := addServerLimit(got); again {
		t.Error("added the limit a second time")
	}
}

func TestAddServerLimitOlderFile(t *testing.T) {
	// No logging line yet, and the server is not the last service.
	old := "name: inbuxa\nservices:\n  server:\n    image: r/inbuxa-server:1\n    restart: unless-stopped\n    ports:\n      - \"127.0.0.1:8081:8080\"\n\n  console:\n    image: r/inbuxa-admin:1\n    restart: unless-stopped\n"
	got, added := addServerLimit(old)
	if !added {
		t.Fatal("nothing added")
	}
	want := "    restart: unless-stopped\n" + serverLimitBlock + "    ports:\n"
	if !strings.Contains(got, want) || strings.Count(got, "ulimits:") != 1 {
		t.Errorf("got\n%s", got)
	}
	if strings.Index(got, "ulimits:") > strings.Index(got, "  console:") {
		t.Error("the limit went to the console")
	}
}

func TestAddServerLimitNothingToDo(t *testing.T) {
	for name, c := range map[string]string{
		"server on the host": renderCompose(t, true),
		"limit of its own":   "services:\n  server:\n    image: r/inbuxa-server:1\n    ulimits:\n      nofile: 4096\n",
		"no image line":      "services:\n  server:\n    build: .\n",
	} {
		if got, added := addServerLimit(c); added || got != c {
			t.Errorf("%s: changed it", name)
		}
	}
}

func TestServerLimitDue(t *testing.T) {
	dir := t.TempDir()
	old := strings.Replace(renderCompose(t, false), serverLimitBlock, "", 1)
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(old), 0o640); err != nil {
		t.Fatal(err)
	}
	st := &state.State{Dir: dir, Shapes: map[string]string{"server": "container"}}
	if !ServerLimitDue(st) {
		t.Fatal("not due for a file without the limit")
	}
	if ServerLimitDue(&state.State{Dir: dir, Shapes: map[string]string{"server": "host"}}) {
		t.Error("due for a server on the host")
	}
	if err := AddServerLimit(dir); err != nil {
		t.Fatal(err)
	}
	if ServerLimitDue(st) {
		t.Error("still due once added")
	}
}
