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
