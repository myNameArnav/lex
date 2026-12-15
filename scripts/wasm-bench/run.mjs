import {createServer} from 'node:http';
import {readFileSync as read, writeFileSync, createWriteStream} from 'node:fs';
import {pipeline} from 'node:stream/promises';
import puppeteer from 'puppeteer-core';

const codecs = ['ac3','eac3','dca','truehd','mlp','remux'];
const rows = [];
const server = createServer(async (req,res) => {
  const path = req.url.slice(1);
  res.setHeader('Cache-Control','no-store');
  if (!path) return res.end('<!doctype html>');
  if (/^save\/(chrome|firefox)-(old|new)-\w+-0$/.test(path) && req.method === 'POST') {
    await pipeline(req,createWriteStream(path.slice(5)));
    return res.end();
  }
  res.setHeader('Content-Type',path.endsWith('.wasm') ? 'application/wasm' : 'text/javascript');
  if (/^(worker.js|input.mkv|\w+\.(bin|json))$/.test(path) && !path.includes('/')) return res.end(read(path));
  const match = /^(old|new)\/([\w-]+)\/(api\.js|(?:audio|remux)\.(?:js|wasm))$/.exec(path);
  if (!match) return res.writeHead(404).end();
  const [,version,id,file] = match;
  const kind = id.includes('remux') ? 'remux' : 'audio';
  if (file === 'api.js') {
    const source = read('../web/static/js/' + (kind === 'audio' ? 'audio-codec' : 'remux-core') + '.js','utf8');
    return res.end(source.replace('../vendor/lex'+kind+'/', './').replace('await createModule();',
      'await createModule(); self.moduleHeap = () => M.HEAPU8.byteLength;'));
  }
  res.end(read((version === 'old' ? './' : '../web/static/vendor/')+'lex'+kind+'/'+file));
});
server.listen(0,'127.0.0.1');
await new Promise(resolve => server.once('listening',resolve));
try {
  for (const [browser,executablePath] of Object.entries({
    chrome:process.env.CHROME || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    firefox:process.env.FIREFOX || '/Applications/Firefox.app/Contents/MacOS/firefox'
  })) {
    const b = await puppeteer.launch({browser,executablePath,headless:true,
      args:browser === 'chrome' ? ['--mute-audio'] : [],extraPrefsFirefox:{'media.volume_scale':'0.0'}});
    try {
      const page = await b.newPage();
      await page.goto('http://127.0.0.1:'+server.address().port);
      const engine = await b.version();
      for (let i=0;i<Number(process.env.TRIALS || 6);i++) for (const codec of codecs) {
        for (const version of i%2 ? ['new','old'] : ['old','new']) {
          const id = [browser,version,codec,i].join('-');
          const result = await page.evaluate(data => new Promise((resolve,reject) => {
            const w = new Worker('/worker.js',{type:'module'});
            w.onmessage = e => { w.terminate(); resolve(e.data); };
            w.onerror = e => reject(Error(e.message));
            w.postMessage(data);
          }),{version,codec,id});
          console.log(id,result.ms ?? result.error);
          rows.push({browser,engine,version,codec,i,...result});
          writeFileSync('trials.json',JSON.stringify(rows,null,2));
        }
      }
    } finally { await b.close(); }
  }
} finally { server.close(); }
if (rows.some(r => r.error)) process.exitCode = 1;
