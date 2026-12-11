import {runDesktop} from '@fpl/desktop-runtime';
import {fileURLToPath} from 'node:url';
await runDesktop({root:fileURLToPath(new URL('../',import.meta.url)),applicationId:'dsh-audio-annotation',title:'录音标注工坊'});
