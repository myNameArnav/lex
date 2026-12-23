// Build the static tree that release binaries embed. Run from the repository
// root and supply a new output directory, never the source tree.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { cpSync, existsSync, mkdirSync, readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';

const source = resolve('web/static');
const js = new Bun.Glob('**/*.js');
const css = new Bun.Glob('*.css');
const scan = new Bun.Transpiler({ loader: 'js', target: 'browser' });
const pages = { app: 'app.js', player: 'player.js', admin: 'admin.js', pocket: 'views/pocket.js' };
const entries = [...Object.values(pages), 'tv-remote.js', 'admin/forms.js', 'audio-worker.js', 'remux-worker.js'];
// The offline page needs this as a standalone module, even with an empty HTTP cache.
const offline = 'offline.js';

function build(dir, out, files, flags) {
  execFileSync(process.execPath, ['build', '--target=browser', '--root=.', '--outdir=' + out,
    ...flags, ...files], { cwd: join(source, dir), stdio: ['ignore', 'ignore', 'inherit'] });
}

// Keep the same entry URLs for development and releases. The measurement
// uses the same build with one or both optimizations disabled.
export function prepare(root, { bundle = true, minify = true } = {}) {
  const scripts = join(root, 'js'), styles = join(root, 'css');
  if (bundle) {
    build('js', scripts, entries, ['--splitting', '--external=../vendor/*',
      '--external=./' + offline, ...(minify ? ['--minify'] : [])]);
    if (minify) build('js', scripts, [offline], ['--no-bundle', '--minify']);
    else cpSync(join(source, 'js', offline), join(scripts, offline));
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
  return groups(root);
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
      else assert.ok(existsSync(join(source, next)), 'Missing vendor import ' + next);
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
  assert.equal(scan.scan(readFileSync(join(root, 'js', offline), 'utf8')).imports.length, 0,
    'The offline page must work without fetching other modules');

  const app = graphs.get(pages.app);
  const result = { initial: [...app, 'css/app.css'] };
  for (const [name, entry] of Object.entries(pages)) {
    assert.ok(styles.includes('css/' + name + '.css'), 'Missing stylesheet for ' + name);
    if (name === 'app') continue;
    assert.ok(!app.has('js/' + entry), name + ' must stay lazy');
    result['+' + name] = [...graphs.get(entry)].filter(f => !app.has(f)).concat('css/' + name + '.css');
  }
  return { ...result, JS: scripts, CSS: styles, all: [...scripts, ...styles] };
}

if (import.meta.main) {
  assert.equal(process.argv.length, 3, 'Usage: bun scripts/build-ui.mjs <new output directory>');
  const root = resolve(process.argv[2]);
  assert.ok(root !== source && !root.startsWith(source + '/'), 'Choose a directory outside web/static');
  mkdirSync(dirname(root), { recursive: true });
  mkdirSync(root);
  // Preserve the pages, service worker (stamped by Go), font, icons and
  // vendor libraries. Exclude source modules and any old compressed copies.
  cpSync(source, root, {
    recursive: true,
    filter: p => p !== join(source, 'js') && p !== join(source, 'packed') &&
      !(dirname(p) === join(source, 'css') && p.endsWith('.css')),
  });
  prepare(root);
}
