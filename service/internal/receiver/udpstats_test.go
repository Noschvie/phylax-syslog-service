// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package receiver

import "testing"

const sample = `   sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
  123: 00000000:0202 00000000:0000 07 00000000:00000340 00:00000000 00000000  1000        0 12345 2 0000000000000000 17
  124: 0100007F:0202 00000000:0000 07 00000000:00000010 00:00000000 00000000  1000        0 12346 2 0000000000000000 3
  125: 00000000:0035 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 12347 2 0000000000000000 99
`

func TestParseProcNetUDP(t *testing.T) {
	stats, ok := ParseProcNetUDP(sample, 514)
	if !ok || stats.Drops != 20 || stats.QueuedBytes != 0x340+0x10 {
		t.Fatalf("got %+v ok=%v", stats, ok)
	}
	if _, ok := ParseProcNetUDP(sample, 5514); ok {
		t.Fatal("port without a socket must not match")
	}
	if _, ok := ParseProcNetUDP("header only\n", 514); ok {
		t.Fatal("empty table must not match")
	}
}
