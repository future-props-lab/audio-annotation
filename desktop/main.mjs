import { runDesktop } from '@fpl/desktop-runtime';
import { fileURLToPath } from 'node:url';
import { resolve } from 'node:path';
const root = fileURLToPath(new URL('../', import.meta.url));
void runDesktop({
  title: '录音标注工坊', applicationId: 'dsh-audio-annotation', port: 9365,
  python: resolve(root, '.runtime/venv/bin/python'), cwd: root,
  args: ['-m', 'fpl_annotation.cli', 'desktop'], path: '/apps/audio-annotation',
  env: {PYTHONPATH: [resolve(root, 'python'), resolve(root, '.runtime/core-source/python')].join(':')},
});
