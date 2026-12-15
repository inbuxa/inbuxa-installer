// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package apply

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/plan"
	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/state"
)

func TestServerSourcesMounts(t *testing.T) {
	named := sourcesFor("/var/lib/inbuxa", false)
	if got := strings.Join(named.mounts("/from", true), " "); got != "-v inbuxa_inbuxa-etc:/from/etc:ro -v inbuxa_inbuxa-data:/from/data:ro" {
		t.Errorf("named, read-only: %s", got)
	}
	if named.inDir() {
		t.Error("named volumes said to be in the directory")
	}
	inDir := sourcesFor("/var/lib/inbuxa", true)
	if got := strings.Join(inDir.mounts("/to", false), " "); got != "-v /var/lib/inbuxa/volumes/inbuxa-etc:/to/etc:z -v /var/lib/inbuxa/volumes/inbuxa-data:/to/data:z" {
		t.Errorf("in the directory: %s", got)
	}
	if got := inDir.mounts("/a", true)[1]; got != "/var/lib/inbuxa/volumes/inbuxa-etc:/a/etc:ro,z" {
		t.Errorf("in the directory, read-only: %s", got)
	}
}

func TestEnoughRoomForASecondCopy(t *testing.T) {
	for _, c := range []struct {
		needed, free uint64
		ok           bool
	}{
		{100, 110, true},
		{100, 109, false},
		{0, 0, true},
		{10 << 30, 5 << 30, false},
	} {
		if got := enoughRoom(c.needed, c.free); got != c.ok {
			t.Errorf("enoughRoom(%d, %d) = %v", c.needed, c.free, got)
		}
	}
}

func TestDataInDirNote(t *testing.T) {
	o := plan.Options{Dir: "/var/lib/inbuxa", Choices: []plan.Choice{{Component: plan.Server, Shape: plan.Container}}}
	old := &state.State{Shapes: map[string]string{"server": "container"}}

	if n := DataInDirNote(old, o); !strings.Contains(n, "--data-in-dir moves") {
		t.Errorf("an install on named volumes is not told of --data-in-dir: %q", n)
	}
	o.DataInDir = true
	if n := DataInDirNote(old, o); !strings.Contains(n, "stopped while they are") || !strings.Contains(n, "/var/lib/inbuxa/volumes") {
		t.Errorf("--data-in-dir does not say what it does: %q", n)
	}
	if n := DataInDirNote(&state.State{Shapes: map[string]string{"server": "container"}, DataInDir: true}, o); n != "" {
		t.Errorf("an install already in the directory: %q", n)
	}
	if n := DataInDirNote(&state.State{}, o); n != "" {
		t.Errorf("a new install: %q", n)
	}
	if n := DataInDirNote(&state.State{Shapes: map[string]string{"server": "host"}}, o); n != "" {
		t.Errorf("a server on the host: %q", n)
	}
}

func TestTreeSize(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755)
	os.WriteFile(filepath.Join(dir, "x"), make([]byte, 100), 0o644)
	os.WriteFile(filepath.Join(dir, "a", "b", "y"), make([]byte, 23), 0o644)
	os.Symlink("x", filepath.Join(dir, "link"))
	if n, err := treeSize(dir); err != nil || n != 123 {
		t.Errorf("treeSize = %d, %v; want 123", n, err)
	}
}
