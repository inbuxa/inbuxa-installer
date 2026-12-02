// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package apply

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/state"
)

// Each shape has its own directory, and names the other's as the one a
// moved server's tracer is taken from.
func TestLogDirsFollowTheShape(t *testing.T) {
	if dir, other := logDirs(true); dir != "/var/log/inbuxa" || other != containerLogDir {
		t.Errorf("host: %s, %s", dir, other)
	}
	// On the data volume, which the image's user can write to, and in a
	// directory of its own: x:Log reads every file in it.
	if dir, other := logDirs(false); !strings.HasPrefix(dir, containerDataPath) || dir == strings.TrimSuffix(containerDataPath, "/") || other != hostLogDir {
		t.Errorf("container: %s, %s", dir, other)
	}
	// What a move to the host leaves behind, as tar names it in the volume.
	if got := "./data/" + strings.TrimPrefix(containerLogDir, containerDataPath); got != "./data/logs" {
		t.Errorf("excluded %s", got)
	}
}

// The unit has systemd make the host's directory, under the same name.
func TestUnitMakesTheLogDirectory(t *testing.T) {
	u := hostServer{deploy: "/var/lib/inbuxa"}.unit(true)
	for _, want := range []string{"LogsDirectory=" + filepath.Base(hostLogDir) + "\n", "LogsDirectoryMode=0750\n", "User=" + HostServerUser + "\n"} {
		if !strings.Contains(u, want) {
			t.Errorf("unit lacks %q:\n%s", want, u)
		}
	}
}

// Only a server installed here, still installed, and without its log files
// is due them.
func TestLogFilesDue(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		st  state.State
		due bool
	}{
		{state.State{Shapes: map[string]string{"server": "container"}}, true},
		{state.State{Shapes: map[string]string{"server": "host", "webmail": "host"}}, true},
		{state.State{Shapes: map[string]string{"server": "host"}, LogFiles: true}, false},
		{state.State{Shapes: map[string]string{"console": "container", "webmail": "container"}, ServerURL: "https://mail.example.org"}, false},
		{state.State{Shapes: map[string]string{"server": "container"}, RemovedAt: &now}, false},
	} {
		if got := LogFilesDue(&c.st); got != c.due {
			t.Errorf("%+v: due = %v", c.st, got)
		}
	}
}

// Whoever can write /var/log could put a symbolic link where the log
// directory goes. The installer runs as root and must not then give the
// link's target to the server's user, nor change its mode.
func TestHostLogDirRefusesALink(t *testing.T) {
	victim := t.TempDir()
	if err := os.Chmod(victim, 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "inbuxa")
	if err := os.Symlink(victim, dir); err != nil {
		t.Fatal(err)
	}
	var chowned []string
	defer func(f func(context.Context, ...string) error) { chownServer = f }(chownServer)
	chownServer = func(_ context.Context, args ...string) error {
		chowned = append(chowned, strings.Join(args, " "))
		return nil
	}

	if err := hostLogDirFor(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Errorf("a log directory that is a symbolic link should be refused, got %v", err)
	}
	for _, c := range chowned {
		if !strings.HasPrefix(c, "-h ") {
			t.Errorf("chown %s: would reach the link's target", c)
		}
	}
	if fi, err := os.Stat(victim); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("the link's target was changed: %v %v", fi.Mode(), err)
	}
}

// A first install, and a run over a directory already there, make it and
// give it to the server's user, 0750.
func TestHostLogDirMakesIt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "inbuxa")
	var chowned []string
	defer func(f func(context.Context, ...string) error) { chownServer = f }(chownServer)
	chownServer = func(_ context.Context, args ...string) error {
		chowned = append(chowned, strings.Join(args, " "))
		return nil
	}
	for range 2 {
		chowned = nil
		if err := hostLogDirFor(context.Background(), dir); err != nil {
			t.Fatal(err)
		}
		if want := "-h inbuxa:inbuxa " + dir; strings.Join(chowned, "|") != want {
			t.Errorf("chown %v, want %s", chowned, want)
		}
		if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o750 {
			t.Errorf("not a 0750 directory: %v %v", fi, err)
		}
	}
}
