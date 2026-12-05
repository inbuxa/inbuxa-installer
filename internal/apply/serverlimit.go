// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package apply

// A server in a container written before #122 runs with the container
// runtime's default open-file limit, 1024 on Docker, not the 65536 that
// inbuxa-server.service gives a server on the host. The store keeps its files
// open and every client connection takes one more, so a busy or long-running
// server runs out.
//
// Upgrading only moves image tags, so it would never reach the compose file
// those installs have. This adds the limit to the server's service, the same
// block the installer writes today, and recreates the container with it.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/docker"
	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/host"
	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/plan"
	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/state"
)

// serverLimitBlock is what templates/compose.yaml.tmpl puts in the server's
// service; TestAddServerLimitMatchesTemplate keeps the two the same.
const serverLimitBlock = `    # The store keeps its files open and every client connection takes one
    # too; the default of 1024 runs out on a busy or long-running server.
    # The same limit as inbuxa-server.service.
    ulimits:
      nofile:
        soft: 65536
        hard: 65536
`

// ServerLimitNote is how upgrade describes the change.
const ServerLimitNote = "the server container is given 65536 open files, as a server on the host has"

// addServerLimit returns compose with the limit added to the server's
// service, and whether it added it. It adds nothing when there is no server
// service or the service already sets its limits.
//
// The block goes where the installer writes it today: after the service's
// logging line, or its restart or image line in a file from before those.
func addServerLimit(compose string) (string, bool) {
	lines := strings.SplitAfter(compose, "\n")
	start := -1
	for i, l := range lines {
		if strings.TrimRight(l, "\r\n") == "  server:" {
			start = i
			break
		}
	}
	if start < 0 {
		return compose, false
	}
	// The service runs until the next line indented two spaces or less.
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		l := strings.TrimRight(lines[i], "\r\n")
		if l == "" || strings.HasPrefix(l, "   ") {
			continue
		}
		end = i
		break
	}
	for i := start + 1; i < end; i++ {
		if strings.HasPrefix(lines[i], "    ulimits:") {
			return compose, false
		}
	}
	after := -1
	for _, key := range []string{"logging:", "restart:", "image:"} {
		for i := start + 1; i < end && after < 0; i++ {
			if strings.HasPrefix(lines[i], "    "+key) {
				after = i
			}
		}
		if after >= 0 {
			break
		}
	}
	if after < 0 {
		return compose, false
	}
	var b strings.Builder
	for i, l := range lines {
		b.WriteString(l)
		if i == after {
			if !strings.HasSuffix(l, "\n") {
				b.WriteString("\n")
			}
			b.WriteString(serverLimitBlock)
		}
	}
	return b.String(), true
}

// ServerLimitDue is whether the server installed here runs in a container
// whose compose file does not give it its open-file limit.
func ServerLimitDue(st *state.State) bool {
	if plan.Shape(st.Shapes[string(plan.Server)]) != plan.Container {
		return false
	}
	b, err := os.ReadFile(filepath.Join(st.Dir, "compose.yaml"))
	if err != nil {
		return false
	}
	_, due := addServerLimit(string(b))
	return due
}

// AddServerLimit writes the limit into the compose file and nothing else:
// for an upgrade that recreates the server container anyway, with its new
// release.
func AddServerLimit(dir string) error {
	path := filepath.Join(dir, "compose.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, due := addServerLimit(string(b))
	if !due {
		return nil
	}
	return os.WriteFile(path, []byte(out), 0o640)
}

// ServerLimit writes the limit into the compose file and recreates the server
// container with it, its image unchanged, and puts the file back if the
// server then doesn't answer.
func ServerLimit(ctx context.Context, st *state.State, f host.Facts, log Log) error {
	docker.UseRuntime(f.Runtime)
	cmp := docker.Compose{Dir: st.Dir, Runtime: f.Runtime}
	path := filepath.Join(st.Dir, "compose.yaml")
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, due := addServerLimit(string(old))
	if !due {
		return nil
	}
	log.Step("server: open-file limit")
	if err := os.WriteFile(path, []byte(out), 0o640); err != nil {
		return err
	}
	back := func(why error) error {
		log.Info("putting the server's compose file back as it was")
		os.WriteFile(path, old, 0o640)
		cmp.Run(ctx, "up", "-d", service(plan.Server))
		return fmt.Errorf("%w; its compose file was put back", why)
	}
	if err := cmp.Run(ctx, "up", "-d", service(plan.Server)); err != nil {
		return back(err)
	}
	if err := waitFor(ctx, log, "server", 120*time.Second, func(ctx context.Context) error {
		return live(ctx, "http://127.0.0.1:8081")
	}); err != nil {
		return back(withLogs(ctx, err, cmp, service(plan.Server)))
	}
	log.Info("%s", ServerLimitNote)
	return nil
}
