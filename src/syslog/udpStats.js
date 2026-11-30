// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';

/**
 * Kernel statistics of the UDP receive socket (Linux only).
 *
 * /proc/net/udp lists every UDP socket of the network namespace, i.e. of the
 * container. Columns used here (whitespace separated):
 *   1 local_address  "0100007F:0202" (IPv4 hex : port hex)
 *   4 tx_queue:rx_queue  bytes queued, hex
 *  12 drops          datagrams dropped because the receive buffer was full
 */

const PROC_NET_UDP = '/proc/net/udp';
const PROC_RMEM_MAX = '/proc/sys/net/core/rmem_max';

/**
 * Sum the statistics of all sockets bound to the given local port
 * @param {string} text - content of /proc/net/udp
 * @param {number} port
 * @returns {{ drops: number, queuedBytes: number } | null} null if no socket matches
 */
export function parseProcNetUdp(text, port) {
  const portHex = port.toString(16).toUpperCase().padStart(4, '0');
  let found = false;
  let drops = 0;
  let queuedBytes = 0;

  for (const line of text.split('\n').slice(1)) {
    const fields = line.trim().split(/\s+/);
    if (fields.length < 13) continue;
    const [, localAddress, , , queues] = fields;
    if (!localAddress.toUpperCase().endsWith(`:${portHex}`)) continue;

    found = true;
    drops += Number.parseInt(fields[12], 10) || 0;
    const rxQueue = queues.split(':')[1];
    queuedBytes += Number.parseInt(rxQueue, 16) || 0;
  }

  return found ? { drops, queuedBytes } : null;
}

/**
 * @returns {{ drops: number, queuedBytes: number } | null} null if unavailable (not Linux)
 */
export function readUdpSocketStats(port, procPath = PROC_NET_UDP) {
  try {
    return parseProcNetUdp(fs.readFileSync(procPath, 'utf-8'), port);
  } catch {
    return null;
  }
}

/**
 * Maximum receive buffer a process may request (net.core.rmem_max), or null
 */
export function readRmemMax(procPath = PROC_RMEM_MAX) {
  try {
    const value = Number.parseInt(fs.readFileSync(procPath, 'utf-8').trim(), 10);
    return Number.isFinite(value) ? value : null;
  } catch {
    return null;
  }
}
