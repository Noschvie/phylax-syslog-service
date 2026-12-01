// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command create-fixture-db writes the contract fixture database: a message
// store written by the real database writer with a fixed set of messages.
// The Phylax Syslog Viewer tests read it, so a schema change that breaks the
// viewer fails CI.
//
// Usage (in service/): go run ./cmd/create-fixture-db [output.db]
// Default output: ../build/fixture/syslog.db
//
// The content is deterministic (fixed times, fixed order, UTC). Keep
// fixture.Summary in sync when changing the messages; tests check it.
package main

import (
	"fmt"
	"os"

	"github.com/noschvie/phylax-syslog-service/internal/fixture"
)

func main() {
	output := "../build/fixture/syslog.db"
	if len(os.Args) > 1 {
		output = os.Args[1]
	}
	if err := fixture.Create(output); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Fixture database written to", output)
}
