// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package apply

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Some of a store compresses well and some (attachments) hardly at all.
func mixed(n int) []byte {
	r := rand.New(rand.NewSource(1))
	b := make([]byte, n)
	for i := 0; i < n; i += 64 << 10 {
		end := min(i+64<<10, n)
		if (i/(64<<10))%2 == 0 {
			r.Read(b[i:end])
		} else {
			copy(b[i:end], bytes.Repeat([]byte("Subject: hello\r\n"), (end-i)/16+1))
		}
	}
	return b
}

func TestParallelGzipReadsBackWhole(t *testing.T) {
	for _, n := range []int{1, gzipBlock - 1, gzipBlock, gzipBlock + 1, 3*gzipBlock + 12345} {
		in := mixed(n)
		var out bytes.Buffer
		if err := parallelGzip(context.Background(), &out, bytes.NewReader(in), 4); err != nil {
			t.Fatalf("%d bytes: %v", n, err)
		}
		zr, err := gzip.NewReader(bytes.NewReader(out.Bytes()))
		if err != nil {
			t.Fatalf("%d bytes: %v", n, err)
		}
		got, err := io.ReadAll(zr)
		if err != nil {
			t.Fatalf("%d bytes: %v", n, err)
		}
		if !bytes.Equal(got, in) {
			t.Fatalf("%d bytes: read back %d bytes, not the same", n, len(got))
		}
		// And gzip itself, which is what tar -z runs, takes all the members.
		if _, err := exec.LookPath("gzip"); err == nil {
			cmd := exec.Command("gzip", "-dc")
			cmd.Stdin = bytes.NewReader(out.Bytes())
			got, err := cmd.Output()
			if err != nil || !bytes.Equal(got, in) {
				t.Fatalf("%d bytes: gzip -dc: %v, %d bytes back", n, err, len(got))
			}
		}
	}
}

func TestParallelGzipOfNothingIsAnEmptyGzip(t *testing.T) {
	var out bytes.Buffer
	if err := parallelGzip(context.Background(), &out, strings.NewReader(""), 4); err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(&out)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(zr); err != nil || len(got) != 0 {
		t.Fatalf("got %d bytes, %v", len(got), err)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestParallelGzipStopsOnAWriteError(t *testing.T) {
	err := parallelGzip(context.Background(), failingWriter{}, bytes.NewReader(mixed(5*gzipBlock)), 2)
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("err = %v", err)
	}
}

func TestTarGzWritesAnArchiveTarReads(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("no tar here")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "server", "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server", "data", "blob"), mixed(gzipBlock+99), 0o600); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), "server.tar.gz")
	ctx := context.Background()
	if err := tarGz(ctx, name, exec.CommandContext(ctx, "tar", "-cf", "-", "-C", dir, "server")); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(name); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("stat: %v %v", fi, err)
	}
	if err := verifyArchive(ctx, name); err != nil {
		t.Fatalf("verifyArchive: %v", err)
	}
	out, err := exec.Command("tar", "-tzf", name).Output()
	if err != nil || !strings.Contains(string(out), "server/data/blob") {
		t.Fatalf("tar -tzf: %v\n%s", err, out)
	}
}

// A tar that fails leaves no archive behind to be mistaken for a backup.
func TestTarGzRemovesTheArchiveWhenTarFails(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("no tar here")
	}
	name := filepath.Join(t.TempDir(), "server.tar.gz")
	ctx := context.Background()
	err := tarGz(ctx, name, exec.CommandContext(ctx, "tar", "-cf", "-", "-C", t.TempDir(), "no-such-dir"))
	if err == nil {
		t.Fatal("no error")
	}
	if _, serr := os.Stat(name); serr == nil {
		t.Fatal("the archive was left behind")
	}
}

// An archive is never written over one that is there.
func TestTarGzWontOverwrite(t *testing.T) {
	name := filepath.Join(t.TempDir(), "server.tar.gz")
	if err := os.WriteFile(name, []byte("an earlier backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := tarGz(ctx, name, exec.CommandContext(ctx, "true")); err == nil {
		t.Fatal("no error")
	}
	if b, _ := os.ReadFile(name); string(b) != "an earlier backup" {
		t.Fatalf("it was overwritten: %q", b)
	}
}
