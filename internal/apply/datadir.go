// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package apply

// Where the server keeps its configuration and mail when it runs in a
// container (#120).
//
// Installs before this kept them in the runtime's named volumes,
// inbuxa_inbuxa-etc and inbuxa_inbuxa-data, which Docker puts under
// /var/lib/docker/volumes and Podman under /var/lib/containers whatever
// --dir says. A new install keeps them under <dir>/volumes instead, as two
// directories bind-mounted in the volumes' place, so --dir holds the data as
// it does for a server on the host.
//
// An install from before keeps its volumes until it is run with
// --data-in-dir. Moving them copies the whole store with the server stopped,
// which for a large store is a long outage and needs room for a second copy,
// so it is asked for, never done on an upgrade. The volumes are left as they
// were, for `docker volume rm` once the operator is sure.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/docker"
	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/plan"
	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/state"
)

const (
	volumesDirName = "volumes"
	// The image's inbuxa user, as containerUser says.
	containerUID, containerGID = 2000, 2000
)

// serverSources is what the server's two mounts come from: the named
// volumes, or their directories under <dir>/volumes.
type serverSources struct {
	etc, data string
}

func sourcesFor(dir string, inDir bool) serverSources {
	if inDir {
		v := VolumesDir(dir)
		return serverSources{etc: filepath.Join(v, "inbuxa-etc"), data: filepath.Join(v, "inbuxa-data")}
	}
	return serverSources{etc: "inbuxa_inbuxa-etc", data: "inbuxa_inbuxa-data"}
}

// VolumesDir is where a container install keeps the server's data.
func VolumesDir(dir string) string { return filepath.Join(dir, volumesDirName) }

func (s serverSources) inDir() bool { return filepath.IsAbs(s.etc) }

// installedSources reads from the state file which of the two this install
// uses.
func installedSources(dir string) serverSources {
	st, err := state.Load()
	return sourcesFor(dir, err == nil && st.DataInDir)
}

// mount is a -v argument for one of the installer's helper containers. A
// directory gets :z, the shared SELinux label, so the server and the helpers
// can all use it; :Z would give it to whichever container came last.
func mount(src, dst string, readOnly bool) string {
	var opts []string
	if readOnly {
		opts = append(opts, "ro")
	}
	if filepath.IsAbs(src) {
		opts = append(opts, "z")
	}
	if len(opts) == 0 {
		return src + ":" + dst
	}
	return src + ":" + dst + ":" + strings.Join(opts, ",")
}

// mounts is the two -v arguments for the server's configuration and data,
// at <at>/etc and <at>/data.
func (s serverSources) mounts(at string, readOnly bool) []string {
	return []string{
		"-v", mount(s.etc, at+"/etc", readOnly),
		"-v", mount(s.data, at+"/data", readOnly),
	}
}

// prepare makes the two directories, owned by the image's user, before
// anything mounts them. Nothing to do for named volumes, which the runtime
// makes.
func (s serverSources) prepare() error {
	if !s.inDir() {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.etc), 0o750); err != nil {
		return err
	}
	for _, p := range []string{s.etc, s.data} {
		if err := os.MkdirAll(p, 0o750); err != nil {
			return err
		}
		if err := os.Chown(p, containerUID, containerGID); err != nil {
			return err
		}
	}
	return nil
}

// serverImage is the image the server's container was made from, which is
// already here and has a shell; the pinned one when there is no container.
func serverImage(ctx context.Context, cmp docker.Compose) string {
	id, err := cmp.Output(ctx, "--project-directory", cmp.Dir, "-f", cmp.Dir+"/compose.yaml", "ps", "-a", "-q", "server")
	if err != nil || strings.TrimSpace(id) == "" {
		return DefaultServerImage
	}
	image, err := docker.Output(ctx, "inspect", "--format", "{{.Config.Image}}", strings.Fields(id)[0])
	if err != nil || strings.TrimSpace(image) == "" {
		return DefaultServerImage
	}
	return strings.TrimSpace(image)
}

// serverOnNamedVolumes says whether the server's container, as it is now,
// has its data on the named volumes: what moveVolumesToDir moves from.
func serverOnNamedVolumes(ctx context.Context, cmp docker.Compose) (bool, error) {
	id, err := cmp.Output(ctx, "--project-directory", cmp.Dir, "-f", cmp.Dir+"/compose.yaml", "ps", "-a", "-q", "server")
	if err != nil || strings.TrimSpace(id) == "" {
		return false, err
	}
	raw, err := docker.Output(ctx, "inspect", "--format", "{{json .Mounts}}", strings.Fields(id)[0])
	if err != nil {
		return false, err
	}
	var mounts []struct{ Type, Destination string }
	if err := json.Unmarshal([]byte(raw), &mounts); err != nil {
		return false, fmt.Errorf("reading the server's mounts: %w", err)
	}
	for _, m := range mounts {
		if m.Destination == containerDataPath[:len(containerDataPath)-1] {
			return m.Type == "volume", nil
		}
	}
	return false, nil
}

// enoughRoom says whether free bytes cover needed with a tenth to spare.
func enoughRoom(needed, free uint64) bool {
	return free >= needed+needed/10
}

// moveVolumesToDir copies the server's named volumes into <dir>/volumes, with
// the server stopped. It never overwrites: a directory that already holds
// something stops it, as adoptServerVolumes does, since guessing which copy
// is the real one could lose mail. The volumes are kept, so the move can be
// undone. On any failure the server is started again as it was.
func moveVolumesToDir(ctx context.Context, cmp docker.Compose, dir string, log Log) error {
	from, to := sourcesFor(dir, false), sourcesFor(dir, true)
	image := serverImage(ctx, cmp)
	helper := func(args ...string) (string, error) {
		base := []string{"run", "--rm", "--user", "0", "--entrypoint", "sh"}
		return docker.Output(ctx, append(base, args...)...)
	}

	for _, p := range []string{to.etc, to.data} {
		if entries, err := os.ReadDir(p); err == nil && len(entries) > 0 {
			return fmt.Errorf("%s already holds something; not overwriting it. Nothing was moved, "+
				"and the server keeps its volumes", p)
		}
	}

	// How much there is, against what is free where it is going. Measured
	// from the volumes' own directories: the image has no du.
	var needed uint64
	for _, v := range []string{from.etc, from.data} {
		at, err := docker.Output(ctx, "volume", "inspect", "--format", "{{.Mountpoint}}", v)
		if err != nil {
			return fmt.Errorf("finding the volume %s: %w", v, err)
		}
		n, err := treeSize(strings.TrimSpace(at))
		if err != nil {
			return fmt.Errorf("measuring the volume %s: %w", v, err)
		}
		needed += n
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	var fs syscall.Statfs_t
	if err := syscall.Statfs(dir, &fs); err != nil {
		return err
	}
	free := fs.Bavail * uint64(fs.Bsize)
	if !enoughRoom(needed, free) {
		return fmt.Errorf("the server's data is %s and %s has %s free; moving it needs room for a second copy "+
			"(the volumes are kept). Nothing was moved", size(needed), dir, size(free))
	}

	log.Step("moving the mail server's configuration and mail into %s (%s)", VolumesDir(dir), size(needed))
	if err := cmp.Run(ctx, "stop", "server"); err != nil {
		return err
	}
	// `start`, not `up`: the stopped container still has its old mounts,
	// and up would recreate it from the new file.
	restart := func(why error) error {
		if err := cmp.Run(ctx, "start", "server"); err != nil {
			return fmt.Errorf("%w (and starting the server again failed: %v)", why, err)
		}
		return fmt.Errorf("%w; the server runs on its volumes as it did", why)
	}
	if err := to.prepare(); err != nil {
		return restart(err)
	}
	args := append(from.mounts("/from", true), to.mounts("/to", false)...)
	// tar, which the image has, keeping owners and modes.
	args = append(args, image, "-c", "tar -cf - -C /from/etc . | tar -xpf - -C /to/etc && tar -cf - -C /from/data . | tar -xpf - -C /to/data")
	if _, err := helper(args...); err != nil {
		// What was copied is not used; cleared so a later try starts empty.
		for _, p := range []string{to.etc, to.data} {
			clearDir(p)
		}
		return restart(fmt.Errorf("copying the server's volumes into %s: %w", VolumesDir(dir), err))
	}
	log.Info("%s and %s -> %s (the volumes are kept)", from.etc, from.data, VolumesDir(dir))
	return nil
}

// treeSize is the bytes the regular files under root take.
func treeSize(root string) (uint64, error) {
	var n uint64
	err := filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			n += uint64(info.Size())
		}
		return nil
	})
	return n, err
}

// clearDir empties p and leaves p itself.
func clearDir(p string) {
	entries, _ := os.ReadDir(p)
	for _, e := range entries {
		os.RemoveAll(filepath.Join(p, e.Name()))
	}
}

func size(b uint64) string {
	const gib, mib = 1 << 30, 1 << 20
	switch {
	case b >= gib:
		return fmt.Sprintf("%.1f GiB", float64(b)/gib)
	default:
		return fmt.Sprintf("%.0f MiB", float64(b)/mib)
	}
}

// namedVolumeHoldsData says whether the server's named data volume is here
// with something in it.
func namedVolumeHoldsData(ctx context.Context) bool {
	if _, err := docker.Output(ctx, "volume", "inspect", "inbuxa_inbuxa-data"); err != nil {
		return false
	}
	out, err := docker.Output(ctx, "run", "--rm", "--user", "0", "--entrypoint", "sh",
		"-v", "inbuxa_inbuxa-data:/d:ro", DefaultServerImage, "-c", "ls -A /d | head -n 1")
	return err == nil && strings.TrimSpace(out) != ""
}

// DataInDirNote is what install prints, before it asks, about where the
// server's data is and what --data-in-dir would do with it.
func DataInDirNote(st *state.State, o plan.Options) string {
	if !st.Installed() || st.Shapes["server"] != string(plan.Container) || o.Shape(plan.Server) != plan.Container {
		return ""
	}
	switch {
	case st.DataInDir:
		return ""
	case o.DataInDir:
		return "The server's configuration and mail move from its named volumes, inbuxa_inbuxa-etc and\n" +
			"inbuxa_inbuxa-data, into " + VolumesDir(o.Dir) + ". The server is stopped while they are\n" +
			"copied, which for a large store takes a while; the volumes are kept, for\n" +
			"`docker volume rm` once you are sure.\n"
	default:
		return "The server keeps its configuration and mail in its named volumes; --data-in-dir moves\n" +
			"them into " + VolumesDir(o.Dir) + ".\n"
	}
}
