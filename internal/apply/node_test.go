// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package apply

import (
	"testing"

	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/deps"
	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/host"
	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/state"
)

func TestNodeDueOnlyForAHostWebmailOnAnOlderOwnNode(t *testing.T) {
	old := host.Node{Present: true, Path: host.OwnPath, Major: deps.NodeMajor, Version: "26.11.1"}
	current := old
	current.Version = deps.NodePinned()
	hostWebmail := &state.State{Shapes: map[string]string{"webmail": "host"}}
	containerWebmail := &state.State{Shapes: map[string]string{"webmail": "container"}}
	if !NodeDue(hostWebmail, old) {
		t.Error("a host webmail on Node 26.11.1 isn't due")
	}
	if NodeDue(hostWebmail, current) {
		t.Error("a host webmail on the pinned Node is due")
	}
	if NodeDue(containerWebmail, old) {
		t.Error("a webmail in a container is due: its image brings its own Node")
	}
}

func TestNodeDueForAnUntrustedOwnNode(t *testing.T) {
	n := host.Node{Present: true, Path: host.OwnPath, Untrusted: host.OwnPath + " belongs to user ID 1001, not root"}
	if !NodeDue(&state.State{Shapes: map[string]string{"webmail": "host"}}, n) {
		t.Error("a host webmail on a Node that isn't root's isn't due")
	}
	if NodeDue(&state.State{Shapes: map[string]string{"webmail": "container"}}, n) {
		t.Error("a webmail in a container is due")
	}
	if got := NodeFrom(n); got != "not run ("+n.Untrusted+")" {
		t.Errorf("NodeFrom = %q", got)
	}
	if got := NodeFrom(host.Node{Version: "26.11.1"}); got != "26.11.1" {
		t.Errorf("NodeFrom = %q", got)
	}
}
