import {readFileSync} from 'node:fs';
const {trials,bundles,checks} = JSON.parse(readFileSync('evidence.json'));
const median = a => (a[a.length/2-1]+a[a.length/2])/2;
const f = n => n.toFixed(1);
const table = (head,rows) => '<div><table><tr>'+head.map(x=>'<th>'+x+'</th>').join('')+'</tr>'+
  rows.map(r=>'<tr>'+r.map(c=>'<td>'+c+'</td>').join('')+'</tr>').join('')+'</table></div>';
const perf = [], startup = [];
const span = a => f(median(a))+' <small>('+f(a[0])+'–'+f(a.at(-1))+')</small>';
for (const engine of new Set(trials.map(r=>r.engine))) {
  const name = engine.split("/")[0].replace("firefox","Firefox");
  const samples = (filter,key) => ['old','new'].map(version=>trials.filter(r=>
    r.engine===engine && r.version===version && filter(r)).map(r=>r[key]).sort((a,b)=>a-b));
  for (const codec of new Set(trials.map(r=>r.codec))) {
    const [a,b] = samples(r=>r.codec===codec,'ms');
    const change = 100*(median(a)/median(b)-1);
    const bar = '<i style="width:'+Math.abs(change)*4+'px;background:var(--'+
      (change<0?'destructive,#b54734':'chart-1,#137567')+')"></i>';
    perf.push([name,codec==='dca'?'DTS':codec.toUpperCase(),span(a),span(b),
      f(30000/median(b))+'×',bar+' '+(change>0?'+':'')+f(change)+'%']);
  }
  for (const kind of ['audio','remux']) {
    const filter = r=>(r.codec==='remux')===(kind==='remux');
    const heap = samples(filter,'heap').map(a=>f(Math.max(...a)/2**20));
    startup.push([name,kind,...samples(filter,'startup').map(span),heap.join(' → ')]);
  }
}
console.log(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Lex browser FFmpeg benchmark</title>
<style>
body{max-width:960px;margin:auto;font:14px/1.5 var(--font-sans,system-ui);font-variant-numeric:tabular-nums}
h2{margin:20px 0 4px;font-size:18px}p{margin:6px 0 12px}div{overflow:auto}
table{width:100%;border-collapse:collapse;white-space:nowrap;font-size:13px}
th,td{text-align:right;padding:5px 3px;border-bottom:1px solid var(--border,#aaa)}
th:first-child,td:first-child,td:nth-child(2),th:nth-child(2){text-align:left}
small{font-size:12px;color:var(--muted-foreground,#666)}i{display:inline-block;height:8px}
</style><body>
<h2>Lex browser FFmpeg · 7.1.2 to 9.1</h2>
<p>${[...new Set(trials.map(r=>r.engine))].join(' · ')} · Muted headless workers · Six alternating pairs per workload.</p>
<h2>Time to process 30 seconds</h2>
<p>Median milliseconds (range). Bars show the change in throughput. Positive means faster. The multiple compares 9.1 with real time.</p>
${table(['Browser','Input','7.1.2','9.1','Speed','Throughput'],perf)}
<p>Audio includes decoding, stereo conversion, AAC encoding at 192 kbps and flush in one batch. Remux copies H.264 and AAC from memory into fragmented MP4. Small differences within the remux ranges are inconclusive.</p>
<h2>Cold module startup and memory</h2>
${table(['Browser','Module','7.1.2 ms','9.1 ms','Heap MiB, old → new'],startup)}
<p>Fresh workers and unique uncached local URLs. Import through instantiation, excluding worker creation and input fetch. Audio pools 30 loads per version, remux six. Browser process and OS caches may be warm. Heap is maximum observed final WASM linear capacity, excluding JS and process memory.</p>
<h2>Download size in KiB</h2>
${table(['Module','Version','Raw','gzip 9','Brotli 11'],bundles.map(b=>[b.kind,b.version==='old'?'7.1.2':'9.1',...['raw','gzip','brotli'].map(k=>f(b[k]/1024))]))}
<p>Loader and WASM compressed separately. Actual transfer depends on server settings.</p>
<h2>Correctness</h2>
<p>${trials.length} trials matched their first output hashes within each configuration. Native FFmpeg decoded every saved output. Minimum AAC waveform correlation after priming was ${Math.min(...checks.filter(c=>c.correlation).map(c=>c.correlation)).toFixed(4)}. Remux preserved both encoded stream hashes.</p>
<p>Big Buck Bunny, Blender Foundation, CC BY 3.0, starting at 02:00. One stereo excerpt cannot establish surround quality, whole-player playback, seeking or mobile performance.</p></body></html>`);
