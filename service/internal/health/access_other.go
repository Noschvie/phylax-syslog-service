// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build !unix

package health

import "os"

// accessWritable checks write permission by creating and removing a
// temporary file (no access(2) outside Unix, e.g. for development on Windows).
func accessWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".phylax-health-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}
