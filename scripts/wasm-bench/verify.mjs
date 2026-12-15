import {readFileSync as read} from 'node:fs';
import {execFileSync} from 'node:child_process';
import {createHash} from 'node:crypto';
import {gzipSync,brotliCompressSync} from 'node:zlib';
import assert from 'node:assert/strict';

const sha = bytes => createHash('sha256').update(bytes).digest('hex');
const ff = (...args) => execFileSync('ffmpeg',['-v','error','-xerror',...args],{maxBuffer:32000000});
const streams = f => ff('-i',f,'-map','0','-c','copy','-f','streamhash','-').toString();
const pcm = (...args) => {
  const b = ff(...args,'-f','f32le','-');
  return new Float32Array(b.buffer,b.byteOffset,b.length/4);
};
const trials = JSON.parse(read('trials.json'));
const bundles = [], checks = [], inputs = {};
for (const version of ['old','new']) for (const kind of ['audio','remux']) {
  const files = ['js','wasm'].map(ext => read((version==='old'?'':'../web/static/vendor/')+'lex'+kind+'/'+kind+'.'+ext));
  const total = fn => files.reduce((sum,b) => sum+fn(b).length,0);
  bundles.push({version,kind,raw:total(b=>b),gzip:total(b=>gzipSync(b,{level:9})),
    brotli:total(b=>brotliCompressSync(b)),sha256:files.map(sha)});
}
for (const codec of ['ac3','eac3','dca','truehd','mlp','remux']) {
  const file = codec==='remux'?'input.mkv':codec+'.bin';
  inputs[file] = sha(read(file));
  const source = codec==='remux'?streams(file):pcm('-f',codec==='dca'?'dts':codec,'-i',file);
  for (const browser of ['chrome','firefox']) for (const version of ['old','new']) {
    const id = [browser,version,codec,0].join('-');
    const hash = sha(read(id));
    const rows = trials.filter(r=>r.browser===browser && r.version===version && r.codec===codec);
    assert.equal(rows.length,6);
    assert(rows.every(r=>r.hash===hash && r.ms>0 && r.startup>0 && r.heap>0),id);
    if (codec==='remux') {
      assert.equal(streams(id),source);
      ff('-i',id,'-f','null','-');
      checks.push({id,streams:source});
    } else {
      const output = pcm('-f','aac','-i',id).subarray(2048); // AAC priming, stereo
      assert(Math.abs(output.length-source.length)<4096);
      let xy=0,xx=0,yy=0;
      for (let i=0;i<Math.min(output.length,source.length);i++) {
        xy+=source[i]*output[i]; xx+=source[i]**2; yy+=output[i]**2;
      }
      const correlation=xy/Math.sqrt(xx*yy);
      assert(correlation>.95,id+' '+correlation);
      checks.push({id,correlation,samplesPerChannel:output.length/2});
    }
  }
}
const rows = trials.map(r => JSON.stringify(r)).join(",\n");
console.log(JSON.stringify({bundles,inputs,checks},null,2).trimEnd().slice(0,-2) + ',"trials":[\n' + rows + "\n]}");
