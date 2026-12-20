// TestUISizes supplies a temporary directory. Prepare each variant there
// and return the files a browser would request together, as JSON.
import { execFileSync } from 'node:child_process';
import { cpSync, mkdirSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { prepare } from './build-ui.mjs';

const precompress = resolve('scripts/precompress.sh');
const variants = [];
for (const [name, bundle, minify] of [
  ['source', false, false], ['minify', false, true],
  ['bundle', true, false], ['both', true, true],
]) {
  const work = join(process.argv[2], name), root = join(work, 'web/static');
  mkdirSync(root, { recursive: true });
  cpSync('web/static/index.html', join(root, 'index.html'));
  const groups = prepare(root, { bundle, minify });
  execFileSync('bash', [precompress], { cwd: work, stdio: ['ignore', 'ignore', 'inherit'] });
  variants.push({ name, root, groups });
}
console.log(JSON.stringify(variants));
