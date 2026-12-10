// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package apply

import (
	"context"

	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/deps"
	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/host"
	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/plan"
	"git.coffeylabs.org/inbuxa/inbuxa-installer/internal/state"
)

// NodeDue is whether a webmail on the host runs on an older Node than the
// one this installer pins, or on one that isn't root's alone. The webmail's
// own release can stay where it is while Node moves: a Node point release is
// often a security release.
func NodeDue(st *state.State, n host.Node) bool {
	return plan.Shape(st.Shapes[string(plan.Webmail)]) == plan.Host && (deps.NodeBehind(n) || n.Untrusted != "")
}

// NodeFrom is how the upgrade names the Node it replaces.
func NodeFrom(n host.Node) string {
	if n.Untrusted != "" {
		return "not run (" + n.Untrusted + ")"
	}
	return n.Version
}

// UpgradeNode puts the pinned Node in place of the installer's own older
// one. restart says whether to restart the webmail on it here; an upgrade
// that also moves the webmail's release restarts it then instead.
func UpgradeNode(ctx context.Context, st *state.State, f host.Facts, restart bool, log Log) error {
	log.Step("node: %s -> %s (host)", NodeFrom(f.Node), deps.NodePinned())
	if err := deps.Resolve(ctx, log.Out(), deps.For(f, false, true)); err != nil {
		return err
	}
	if !restart {
		return nil
	}
	log.Info("restarting the webmail on it")
	return hostWebmail{deploy: st.Dir, log: log}.Start(ctx)
}
