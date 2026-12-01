// SPDX-FileCopyrightText: 2026 Coffey Labs LLC
// SPDX-License-Identifier: AGPL-3.0-or-later

package deps

import (
	"os/exec"
	"strings"
	"testing"
)

func TestACommandsLastLineWithoutANewlineIsShown(t *testing.T) {
	var log strings.Builder
	err := pipe(exec.Command("sh", "-c", `printf 'one\r\n\ntwo\nE: it failed' >&2; exit 1`), &log)
	if err == nil {
		t.Fatal("a failing command gave no error")
	}
	if want := "    | one\n    | two\n    | E: it failed\n"; log.String() != want {
		t.Errorf("output:\n%q\nwant:\n%q", log.String(), want)
	}
}
