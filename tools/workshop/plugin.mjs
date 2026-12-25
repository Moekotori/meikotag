import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { dirname } from 'node:path';

const editor = fileURLToPath(new URL('./MeikoTag.exe', import.meta.url));

export function activate({ workspace }) {
    workspace.register('open', { mode: 'action', title: '打开 MeikoTag' }, () => {
        if (process.platform !== 'win32') return 'MeikoTag 需要 Windows x64。';
        return new Promise(resolve => {
            const child = spawn(editor, [], {
                cwd: dirname(editor), stdio: 'ignore', detached: true, shell: false,
            });
            child.once('error', () => resolve('无法打开 MeikoTag，请检查工坊文件是否下载完整。'));
            child.once('spawn', () => {
                child.unref();
                resolve('正在打开 MeikoTag');
            });
        });
    });
}
