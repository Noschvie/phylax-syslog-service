// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build !unix

package receiver

// ReceiveBufferBytes is not available outside Unix.
func (r *Receiver) ReceiveBufferBytes() float64 {
	return 0
}
