// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import os from 'os';
import path from 'path';
import { parseProcNetUdp, readRmemMax, readUdpSocketStats } from '../src/syslog/udpStats.js';
import SyslogService from '../src/syslog/syslogService.js';

const PROC_NET_UDP = `   sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
  123: 00000000:0202 00000000:0000 07 00000000:00000A00 00:00000000 00000000  1000        0 41234 2 0000000000000000 17
  124: 0100007F:0202 00000000:0000 07 00000000:00000100 00:00000000 00000000  1000        0 41235 2 0000000000000000 3
  125: 00000000:2D0A 00000000:0000 07 00000000:00000000 00:00000000 00000000  1000        0 41236 2 0000000000000000 99
`;

describe('UDP socket statistics', () => {
  test('sums drops and queued bytes of all sockets on the port', () => {
    expect(parseProcNetUdp(PROC_NET_UDP, 514)).toEqual({ drops: 20, queuedBytes: 0xa00 + 0x100 });
    expect(parseProcNetUdp(PROC_NET_UDP, 11530)).toEqual({ drops: 99, queuedBytes: 0 });
  });

  test('returns null when no socket is bound to the port or the file is missing', () => {
    expect(parseProcNetUdp(PROC_NET_UDP, 5514)).toBeNull();
    expect(parseProcNetUdp('', 514)).toBeNull();
    expect(readUdpSocketStats(514, '/nonexistent/proc/net/udp')).toBeNull();
  });

  test('reads net.core.rmem_max', () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-udp-'));
    const file = path.join(dir, 'rmem_max');
    fs.writeFileSync(file, '212992\n');
    try {
      expect(readRmemMax(file)).toBe(212992);
      expect(readRmemMax(path.join(dir, 'missing'))).toBeNull();
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  const describeLinux = process.platform === 'linux' ? describe : describe.skip;

  describeLinux('on Linux', () => {
    let service;

    afterEach(async () => {
      await service?.stop();
    });

    const startService = async (bufferSize) => {
      service = new SyslogService(
        { syslogPort: 20000 + Math.floor(Math.random() * 20000), syslogUdpBufferSize: bufferSize },
        () => {},
      );
      await service.start();
      return service;
    };

    test('finds its own socket in /proc/net/udp', async () => {
      await startService(65536);

      expect(readUdpSocketStats(service.config.syslogPort)).toEqual({
        drops: expect.any(Number),
        queuedBytes: expect.any(Number),
      });
    });

    test('reports a receive buffer request above net.core.rmem_max as capped', async () => {
      const rmemMax = readRmemMax();
      await startService(1024);
      const result = service._configureBufferSizes();
      expect(result).toMatchObject({ requested: 1024, capped: false });

      service.config.syslogUdpBufferSize = rmemMax * 4;
      const capped = service._configureBufferSizes();
      expect(capped.capped).toBe(true);
      expect(capped.actual).toBeLessThanOrEqual(rmemMax * 2);
    });
  });
});
