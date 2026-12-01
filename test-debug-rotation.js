#!/usr/bin/env node
import fs from 'fs';
import { startService } from './test/helpers/service.js';

const service = startService({
  env: {
    SYSLOG_FILE_SIZE_LIMIT: '1000',
    SYSLOG_FLUSH_INTERVAL: '100',
  },
});

try {
  await service.waitFor('phylax-syslog-service started');
  console.log('✓ Service started');
  console.log('  Work dir:', service.workDir);

  const longMessage = 'x'.repeat(500);
  for (let i = 0; i < 5; i++) {
    await service.sendSyslog(`<14>Dec  1 12:00:00 rothost app: ${longMessage} ${i}`);
    console.log(`✓ Sent message ${i + 1}`);
  }

  await new Promise((resolve) => setTimeout(resolve, 500));
  console.log('✓ Waited 500ms');

  const files = fs.readdirSync(service.workDir);
  console.log('\nFiles in work dir:');
  files.forEach((f) => console.log(`  - ${f}`));

  const rotatedFiles = files.filter((f) => /rothost\.\d{4}-\d{2}-\d{2}\.\d+\.log/.test(f));
  console.log(`\nRotated files found: ${rotatedFiles.length}`);
  rotatedFiles.forEach((f) => console.log(`  - ${f}`));

  console.log('\nService output:');
  console.log(service.getOutput());

  process.exit(rotatedFiles.length > 0 ? 0 : 1);
} catch (err) {
  console.error('Error:', err);
  process.exit(1);
} finally {
  await service.cleanup();
}
