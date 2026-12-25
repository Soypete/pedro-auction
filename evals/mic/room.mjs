// Seeded trials. Never use microphone input for the benchmark.
import fs from 'node:fs';
import {worklet, read} from './worklet.mjs';

const detector = worklet(fs.readFileSync('web/static/mic.js','utf8'));
const rate = 16000, lead = 11200;
const rms = a => Math.sqrt(a.reduce((s,v) => s+v*v,0)/a.length);
const load = file => read(new URL('wav/'+file,import.meta.url));
const dev = process.argv.includes('-dev');
const voices = dev ? ['Daniel','Samantha'] : ['Daniel','Samantha','Karen','Junior'];
const names = ['Ben','Penelope','Clara','Jasper','Nora','Tessa','Ivy','Victor','Oscar','Ingrid','Silas','Winnie'];
const babblers = names.map((n,i) => load((i%2 ? 'Daniel-twenty-' : 'Samantha-its-')+n+'.wav'));

function scene(file, kind, snr, seed) {
  const x = load(file);
  // Remove only trailing fixture silence when defining the reference end.
  let end = x.length;
  const active = rms(x.filter(v=>Math.abs(v)>.01));
  while (end>320 && rms(x.subarray(end-320,end)) < active*.025) end-=320;
  const noise = new Float32Array(lead+x.length+rate*3);
  for (let k=0;k<noise.length;k++) {
    seed = (Math.imul(seed,1664525)+1013904223)>>>0;
    noise[k] = seed/2**32-.5;
    if (kind==='babble') {
      for (let j=0;j<babblers.length;j++) {
        const b=babblers[j];
        noise[k]+=4*b[(k+7919*j)%b.length];
      }
    }
  }
  const gain = 10**(-30/20);
  const bg = gain * 10**(-snr/20) / rms(noise);
  for (let k=0;k<noise.length;k++) {
    const t=k-lead;
    const rise = kind==='gain' ? 9*Math.min(1,Math.max(0,(t-end)/(rate*.32))) : 0;
    noise[k]=noise[k]*bg*10**(rise/20)+(x[t]||0)*gain/active;
  }
  return {audio:noise,end:lead+end};
}

function measure({Detector,wav}, {audio,end}) {
  const d = new Detector();
  d.port.onmessage({data:{enabled:true,generation:1}});
  // Inspect the worklet at emission, before tail trimming or reset.
  d.port.postMessage = ({samples}) => d.clips.push({samples,frames:d.frames.length});
  const clips=[];
  let delay=null, caps=0;
  for (let k=0;k+128<=audio.length;k+=128) {
    d.process([[audio.subarray(k,k+128)]]);
    for (const {samples,frames} of d.clips.splice(0)) {
      const sent=k+128;
      // Exclude detections entirely outside the name. A second overlapping
      // clip is a split, even if its transcription is empty.
      if (sent<=lead || sent-frames*320>=end) continue;
      delay ??= Math.round((sent-end)/16);
      if (frames===150) caps++;
      clips.push(Buffer.from(wav(samples)).toString('base64'));
    }
  }
  return {delay,caps,clips};
}

for (const kind of ['steady','babble','gain']) {
  for (const snr of [9,15,21]) {
    for (const [v,voice] of voices.entries()) {
      for(let i=0;i<2;i++) {
        const name=names[(v*2+i+snr-9+['steady','babble','gain'].indexOf(kind)*4)%names.length];
        const input=scene(voice+'-bare-'+name+'.wav',kind,snr,17+v*2+i);
        console.log(JSON.stringify({voice,kind,snr,name,...measure(detector,input)}));
      }
    }
  }
}
