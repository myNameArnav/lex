onmessage = async ({data: {version, codec, id}}) => {
  try {
    const audio = codec !== 'remux';
    const input = new Uint8Array(await (await fetch(audio ? '/' + codec + '.bin' : '/input.mkv')).arrayBuffer());
    let request;
    if (audio) {
      const {packets} = await (await fetch('/' + codec + '.json')).json();
      let clock = 0;
      request = {op:'decode', data:input, sizes:packets.map(p => +p.size), pts:packets.map(p => {
        const time = clock;
        clock += Math.round(p.duration_time * 48000);
        return time;
      })};
      if (request.sizes.reduce((a,b) => a+b,0) !== input.length) throw Error('packet boundaries');
    }
    const start = performance.now();
    const api = await import('/' + version + '/' + id + '/api.js');
    const run = audio ? await api.loadCodec() : await api.loadRemuxer((a,b) =>
      ({bytes:input.slice(a,b+1), size:input.length}));
    const ready = performance.now();
    const chunks = [];
    let frames;
    if (audio) {
      run({op:'open',codec:codec === 'dca' ? 'dts' : codec,timescale:48000,channels:2,bitrate:192});
      const result = run(request);
      frames = result.frames.concat(run({op:'flush'}).frames);
      if (result.config.rate !== 48000 || result.config.channels !== 2) throw Error('AAC format');
    } else {
      run({op:'open',audio:1,fragMs:1000});
      run({op:'start'});
      for (;;) {
        const {data,done} = run({op:'pump'});
        chunks.push(data);
        if (done) break;
      }
    }
    const ms = performance.now() - ready;
    if (audio) {
      if (Math.abs(frames.length * 1024 / 48000 - 30) > .1) throw Error('AAC duration');
      for (const [i,{pts,data}] of frames.entries()) {
        if (!Number.isFinite(pts) || (i && pts <= frames[i-1].pts)) throw Error('AAC timestamp');
        // ADTS for independent native decoding of the returned AAC-LC frames.
        const n = data.length + 7;
        chunks.push(Uint8Array.of(255,241,76,128 | n >> 11,n >> 3,(n & 7) << 5 | 31,252),data);
      }
    }
    const blob = new Blob(chunks);
    const hash = Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',await blob.arrayBuffer())),
      b => b.toString(16).padStart(2,'0')).join('');
    if (id.endsWith('-0')) await fetch('/save/' + id,{method:'POST',body:blob});
    postMessage({startup:ready-start,ms,heap:self.moduleHeap(),bytes:blob.size,hash});
  } catch(e) { postMessage({error:String(e) + ' ' + e.stack}); }
};
