// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package logging

import "testing"

func TestLogLevels(t *testing.T) {
	for _, level := range []string{"trace", "debug", "info", "warn", "error", "fatal", "INFO", ""} {
		t.Setenv("LOG_LEVEL", level)
		if _, err := NewLogger(); err != nil {
			t.Errorf("LOG_LEVEL=%q: %v", level, err)
		}
	}
	t.Setenv("LOG_LEVEL", "verbose")
	if _, err := NewLogger(); err == nil {
		t.Error("LOG_LEVEL=verbose must be rejected")
	}
}
