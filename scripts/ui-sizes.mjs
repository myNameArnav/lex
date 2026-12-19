// TestUISizes supplies a temporary directory. Prepare each variant there
// and return the files a browser would request together, as JSON.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { cpSync, mkdirSync, readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';

const source = resolve('web/static');
const precompress = resolve('scripts/precompress.sh');
const js = new Bun.Glob('**/*.js');
const css = new Bun.Glob('*.css');
const scan = new Bun.Transpiler({ loader: 'js', target: 'browser' });
const pages = { app: 'app.js', player: 'player.js', admin: 'admin.js', pocket: 'views/pocket.js' };
const entries = [...Object.values(pages), 'audio-worker.js', 'remux-worker.js'];
// The offline page needs these as standalone modules, even with an empty HTTP cache.
const offline = ['offline.js', 'offline-library.js'];

function build(dir, out, files, flags) {
  execFileSync(process.execPath, ['build', '--target=browser', '--root=.', '--outdir=' + out,
    ...flags, ...files], { cwd: join(source, dir), stdio: ['ignore', 'ignore', 'inherit'] });
}

function prepare(root, bundle, minify) {
  const scripts = join(root, 'js'), styles = join(root, 'css');
  if (bundle) {
    build('js', scripts, entries, ['--splitting', '--external=../vendor/*',
      ...offline.map(f => '--external=./' + f), ...(minify ? ['--minify'] : [])]);
    if (minify) build('js', scripts, offline, ['--no-bundle', '--minify']);
    else for (const file of offline) cpSync(join(source, 'js', file), join(scripts, file));
  } else if (minify) {
    build('js', scripts, [...js.scanSync(join(source, 'js'))].sort(), ['--no-bundle', '--minify']);
  } else {
    cpSync(join(source, 'js'), scripts, { recursive: true });
  }
  // Stylesheets already load separately with each feature. Leave the font out.
  if (minify) {
    build('css', styles, [...css.scanSync(join(source, 'css'))].sort(), ['--minify', '--external=*.woff2']);
  } else {
    cpSync(join(source, 'css'), styles, { recursive: true, filter: p => !p.endsWith('.woff2') });
  }
}

// Walk the emitted imports too. Counting just app.js would miss shared chunks.
// Dynamic imports, workers and their stylesheets belong to separate loads.
function graph(root, entry) {
  const files = new Set([join('js', entry)]);
  for (const file of files) {
    const { imports } = scan.scan(readFileSync(join(root, file), 'utf8'));
    for (const spec of imports) {
      if (spec.kind !== 'import-statement') continue;
      const next = join(dirname(file), spec.path);
      if (!next.startsWith('vendor/')) files.add(next);
    }
  }
  return files;
}

function groups(root) {
  const scripts = [...js.scanSync(join(root, 'js'))].map(f => join('js', f));
  const styles = [...css.scanSync(join(root, 'css'))].map(f => join('css', f));
  const graphs = new Map(entries.map(entry => [entry, graph(root, entry)]));
  const reached = new Set([...graphs.values()].flatMap(files => [...files]));
  assert.deepEqual(reached, new Set(scripts), 'Check for missing or unreachable modules');
  for (const file of offline) assert.equal(graph(root, file).size, 1);

  const app = graphs.get(pages.app);
  const result = { initial: [...app, 'css/app.css'] };
  for (const [name, entry] of Object.entries(pages)) {
    if (name === 'app') continue;
    assert.ok(!app.has('js/' + entry), name + ' must stay lazy');
    result['+' + name] = [...graphs.get(entry)].filter(f => !app.has(f)).concat('css/' + name + '.css');
  }
  return { ...result, JS: scripts, CSS: styles, all: [...scripts, ...styles] };
}

const variants = [];
for (const [name, bundle, minify] of [
  ['current', false, false], ['minify', false, true],
  ['bundle', true, false], ['both', true, true],
]) {
  const work = join(process.argv[2], name), root = join(work, 'web/static');
  mkdirSync(work);
  mkdirSync(root, { recursive: true });
  prepare(root, bundle, minify);
  execFileSync('bash', [precompress], { cwd: work, stdio: ['ignore', 'ignore', 'inherit'] });
  variants.push({ name, root, groups: groups(root) });
}
console.log(JSON.stringify(variants));
