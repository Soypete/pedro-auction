import fs from 'node:fs';
import {worklet,read} from './worklet.mjs';

const {Detector,wav} = worklet(fs.readFileSync(new URL('../../web/static/mic.js', import.meta.url), 'utf8'));
const dir = new URL('wav/', import.meta.url);
for (const file of fs.readdirSync(dir).sort()) {
  if (!file.endsWith('.wav')) continue;
  const [voice, kind, name] = file.slice(0,-4).split('-');
  if (process.argv.includes('-dev') && ['Karen','Junior'].includes(voice)) continue;
  const x = read(new URL(file,dir));
  const active = x.filter(s => Math.abs(s) > .01);
  const rms = Math.sqrt(active.reduce((sum,s) => sum+s*s,0)/active.length);
  const counts = [], clips = [];
  for (const level of [-20,-30,-38,-44,-50]) {
    const d = new Detector();
    d.port.onmessage({data:{enabled:true,generation:1}});
    const gain = 10**(level/20)/rms;
    const y = new Float32Array(x.length+32000);
    let seed = 17;
    for (let k=0; k<y.length; k++) {
      seed = (Math.imul(1664525,seed)+1013904223)>>>0;
      y[k] = (seed/2**32-.5)*.0011 + (k>=8000 && k-8000<x.length ? x[k-8000]*gain : 0);
    }
    for (let k=0; k+128<=y.length; k+=128) d.process([[y.subarray(k,k+128)]]);
    counts.push(d.clips.length);
    if (level === -30) for (const clip of d.clips) clips.push(Buffer.from(wav(clip)).toString('base64'));
  }
  console.log(JSON.stringify({voice,kind,name,counts,clips}));
}
