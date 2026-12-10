// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// node makes dir/node/bin/node, the way a Node tarball lays it out.
func node(t *testing.T) (dir, bin string) {
	t.Helper()
	dir = t.TempDir()
	bin = filepath.Join(dir, "node", "bin", "node")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	// Whatever the umask, and t.TempDir's parent, made them.
	for _, d := range []string{filepath.Dir(dir), dir, filepath.Dir(filepath.Dir(bin)), filepath.Dir(bin)} {
		if err := os.Chmod(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, bin
}

// The test's own user stands in for root, since the tests do not run as
// root; root itself is always trusted, as /, /tmp and the like belong to it.
func TestRootsAloneTrustsItsOwnersTree(t *testing.T) {
	_, bin := node(t)
	if why := rootsAlone(bin, uint32(os.Getuid())); why != "" {
		t.Errorf("a tree only its owner can change: %s", why)
	}
}

// What an older installer left: Node unpacked with the owner its tarball
// records, user ID 1001.
func TestRootsAloneRefusesSomeoneElsesNode(t *testing.T) {
	_, bin := node(t)
	if os.Getuid() == 0 {
		if err := os.Chown(bin, 1001, 1001); err != nil {
			t.Fatal(err)
		}
	}
	why := rootsAlone(bin, 0)
	if !strings.Contains(why, bin) || !strings.Contains(why, "not root") {
		t.Errorf("rootsAlone = %q, want %s named as not root's", why, bin)
	}
	if os.Getuid() == 0 && !strings.Contains(why, "user ID 1001") {
		t.Errorf("rootsAlone = %q, want user ID 1001", why)
	}
}

func TestRootsAloneRefusesAWritableDirectoryAbove(t *testing.T) {
	dir, bin := node(t)
	up := filepath.Join(dir, "node")
	if err := os.Chmod(up, 0o757); err != nil {
		t.Fatal(err)
	}
	if why := rootsAlone(bin, uint32(os.Getuid())); !strings.Contains(why, up+" can be written to") {
		t.Errorf("rootsAlone = %q, want %s named as writable", why, up)
	}
	// Writable by all but sticky, as /tmp is: others can add to it, not
	// move what is there, so it is fine.
	if err := os.Chmod(up, 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	if why := rootsAlone(bin, uint32(os.Getuid())); why != "" {
		t.Errorf("a sticky directory: %s", why)
	}
	// A writable file is not saved by a sticky bit.
	if err := os.Chmod(bin, 0o777); err != nil {
		t.Fatal(err)
	}
	if why := rootsAlone(bin, uint32(os.Getuid())); !strings.Contains(why, bin+" can be written to") {
		t.Errorf("rootsAlone = %q, want %s named as writable", why, bin)
	}
}

// A link is followed: its target is checked as well as the link itself.
func TestRootsAloneFollowsLinks(t *testing.T) {
	dir, bin := node(t)
	me := uint32(os.Getuid())
	link := filepath.Join(dir, "opt")
	if err := os.Symlink(filepath.Join(dir, "node"), link); err != nil {
		t.Fatal(err)
	}
	via := filepath.Join(link, "bin", "node")
	if why := rootsAlone(via, me); why != "" {
		t.Errorf("a link its owner keeps, to a tree its owner keeps: %s", why)
	}
	writable := filepath.Dir(bin)
	if err := os.Chmod(writable, 0o757); err != nil {
		t.Fatal(err)
	}
	// Named by whichever path reaches it first: through the link.
	if why := rootsAlone(via, me); !strings.HasSuffix(why, "/bin can be written to by users other than its owner") {
		t.Errorf("rootsAlone = %q, want the link's target %s named as writable", why, writable)
	}
	if why := rootsAlone(filepath.Join(dir, "missing"), me); why == "" {
		t.Error("a missing file is trusted")
	}
}
