// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build unix

package health

import "syscall"

// wOK is W_OK of access(2).
const wOK = 0x2

// accessWritable checks write permission with access(2), the same call as
// fs.accessSync(dir, fs.constants.W_OK) in Node.js.
func accessWritable(dir string) error {
	return syscall.Access(dir, wOK)
}
