// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package deps

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/host"
)

func TestOlderRelease(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"26.11.1", "26.15.0", true},
		{"26.15.0", "26.15.0", false},
		{"26.16.0", "26.15.0", false},
		{"26.15.0", "26.15.1", true},
		{"26.9.0", "26.15.0", true}, // numbers, not strings
		{"", "26.15.0", false},
		{"26.x.0", "26.15.0", false},
	} {
		if got := olderRelease(c.a, c.b); got != c.want {
			t.Errorf("olderRelease(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// An install made by an older installer has its own Node at an older 26.x.
// Being the right major isn't enough: the point releases carry the
// security fixes, so it is offered again, as a replacement.
func TestAnOlderOwnNodeIsReplaced(t *testing.T) {
	old := host.Facts{Node: host.Node{Present: true, Path: host.OwnPath, Major: NodeMajor, Version: "26.11.1"}}
	needs := For(old, false, true)
	if len(needs) != 1 || needs[0].Name != "node" {
		t.Fatalf("needs = %+v, want node", needs)
	}
	if needs[0].Have != "26.11.1" {
		t.Errorf("Have = %q, want 26.11.1", needs[0].Have)
	}
	if d := Describe(needs); !strings.Contains(d, "node 26.11.1 is older than") {
		t.Errorf("Describe says:\n%s", d)
	}

	current := old
	current.Node.Version = NodePinned()
	if needs := For(current, false, true); len(needs) != 0 {
		t.Errorf("the pinned Node is offered again: %+v", needs)
	}
	newer := old
	newer.Node.Version = "26.99.0"
	if needs := For(newer, false, true); len(needs) != 0 {
		t.Errorf("a newer Node would be taken down to the pin: %+v", needs)
	}
	// Someone else's Node is never ours to judge by release; it is simply
	// not what the webmail runs on.
	system := old
	system.Node.Path = "/usr/bin/node"
	if needs := For(system, false, true); len(needs) != 1 || needs[0].Have != "" {
		t.Errorf("a system Node: %+v", needs)
	}
}

func nodeTarball(t *testing.T, withBinary bool) string {
	t.Helper()
	if _, err := exec.LookPath("xz"); err != nil {
		t.Skip("no xz here")
	}
	src := filepath.Join(t.TempDir(), "node-v0-linux-x64")
	if err := os.MkdirAll(filepath.Join(src, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	name := "README.md"
	if withBinary {
		name = filepath.Join("bin", "node")
	}
	if err := os.WriteFile(filepath.Join(src, name), []byte("new\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tarball := filepath.Join(t.TempDir(), "node.tar.xz")
	if out, err := exec.Command("tar", "-cJf", tarball, "-C", filepath.Dir(src), filepath.Base(src)).CombinedOutput(); err != nil {
		t.Fatalf("tar: %v\n%s", err, out)
	}
	return tarball
}

func oldNode(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "node")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"bin/node", "only-in-the-old-one"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("old\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The new Node replaces the old one whole, and nothing of the old one or of
// the unpacking is left beside it.
func TestSwapInNodeReplacesTheOldOne(t *testing.T) {
	dir := oldNode(t)
	if err := swapInNode(context.Background(), io.Discard, nodeTarball(t, true), dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "bin", "node")); string(b) != "new\n" {
		t.Errorf("bin/node is %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "only-in-the-old-one")); err == nil {
		t.Error("the old Node's files were left behind")
	}
	for _, d := range []string{dir + ".next", dir + ".prev"} {
		if _, err := os.Stat(d); err == nil {
			t.Errorf("%s was left behind", d)
		}
	}
}

// An archive that isn't a Node leaves the old one where it was: a webmail
// restarted afterwards still has something to run on.
func TestSwapInNodeKeepsTheOldOneWhenTheNewOneIsBad(t *testing.T) {
	dir := oldNode(t)
	if err := swapInNode(context.Background(), io.Discard, nodeTarball(t, false), dir); err == nil {
		t.Fatal("an archive without bin/node was swapped in")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "bin", "node")); string(b) != "old\n" {
		t.Errorf("bin/node is %q, want the old one", b)
	}
	if _, err := os.Stat(dir + ".next"); err == nil {
		t.Error("the failed unpack was left behind")
	}
}

// An own Node that isn't root's alone was not run, so its release is not
// known; it is replaced whatever it is, and the offer says why.
func TestAnUntrustedOwnNodeIsReplaced(t *testing.T) {
	why := host.OwnPath + " belongs to user ID 1001, not root"
	f := host.Facts{Node: host.Node{Present: true, Path: host.OwnPath, Untrusted: why}}
	needs := For(f, false, true)
	if len(needs) != 1 || needs[0].Name != "node" || needs[0].Replace != why || needs[0].Have != "" {
		t.Fatalf("needs = %+v, want node to replace", needs)
	}
	if !strings.Contains(needs[0].Actions[len(needs[0].Actions)-1], "which it never runs") {
		t.Errorf("actions = %q", needs[0].Actions)
	}
	if d := Describe(needs); !strings.Contains(d, "node in /opt/inbuxa/node was not run, because "+why) {
		t.Errorf("Describe says:\n%s", d)
	}
	if needs := For(f, false, false); len(needs) != 0 {
		t.Errorf("offered without a host webmail: %+v", needs)
	}
}
