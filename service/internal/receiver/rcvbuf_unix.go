// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build unix

package receiver

import "syscall"

// ReceiveBufferBytes returns the effective receive buffer of the socket as
// reported by the kernel (SO_RCVBUF; Linux reports twice the granted value),
// or 0 if the socket is not open.
func (r *Receiver) ReceiveBufferBytes() float64 {
	if !r.IsRunning() || r.socket == nil {
		return 0
	}
	raw, err := r.socket.SyscallConn()
	if err != nil {
		return 0
	}
	var size int
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		size, sockErr = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF)
	}); err != nil || sockErr != nil {
		return 0
	}
	return float64(size)
}
