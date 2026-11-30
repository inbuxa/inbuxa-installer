// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package host

import (
	"os"
	"testing"
)

// A service account's shell is one that exists here, or /bin/false.
func TestNoLoginShell(t *testing.T) {
	got := NoLoginShell()
	if got == "/bin/false" {
		return
	}
	if _, err := os.Stat(got); err != nil {
		t.Fatalf("NoLoginShell() = %q, which doesn't exist: %v", got, err)
	}
}
