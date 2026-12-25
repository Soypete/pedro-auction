// Two computer voices at once, mixed at fixed offsets and gains. All output stays in memory. No playback or live mic.
import fs from 'node:fs';
import {execFileSync} from 'node:child_process';
import {read, worklet} from './worklet.mjs';

const {Detector, wav} = worklet(fs.readFileSync('web/static/mic.js','utf8'));
const pairs = [
  ['Ben','Penelope'], ['Daphne','Quentin'], ['Ivy','Oscar'], ['Ophelia','Bruno'],
  ['Winnie','Silas'], ['Tessa','Marcus'], ['Victor','Clara'], ['Stella','Leopold'],
  ['Ingrid','Gus'], ['Nora','Desmond']
];
const dir = 'evals/mic/';
const call = (voice,name) => dir + 'wav/' + voice + '-bare-' + name + '.wav';
const voices = ['a','b'].map(i => dir + 'chatter/' + i + '.wav');
const rate = 16000;
function mix(inputs, graph) {
  const pcm = execFileSync('ffmpeg', ['-nostdin','-v','error',...inputs.flatMap(f=>['-i',f]),
    '-filter_complex',graph + 'amix=inputs=2:normalize=0,alimiter=limit=0.9',
    '-ar','16000','-ac','1','-f','s16le','pipe:1']);
  return Float32Array.from(new Int16Array(pcm.buffer,pcm.byteOffset,pcm.length/2), v=>v/32768);
}

function activeRMS(x) {
  const active = x.filter(s => Math.abs(s) > .01);
  return Math.sqrt(active.reduce((sum,s) => sum+s*s,0)/active.length);
}

function replay(kind, names, x) {
  const detector = new Detector();
  detector.port.onmessage({data:{enabled:true,generation:1}});
  const gain = 10**(-30/20)/activeRMS(x);
  const y = new Float32Array(x.length + 40000);
  let seed = 17;
  for (let k=0;k<y.length;k++) {
    seed = (Math.imul(1664525,seed)+1013904223)>>>0;
    y[k] = (seed/2**32-.5)*.0011 + (x[k-8000] || 0)*gain;
  }
  for (let k=0;k+128<=y.length;k+=128) detector.process([[y.subarray(k,k+128)]]);
  const clips = detector.clips.map(s => Buffer.from(wav(s)).toString('base64'));
  console.log(JSON.stringify({kind,names,clips}));
}

// Insert level-matched names into both speakers' sentences. Use a
// different name each time, with independent loop lengths and no shout.
function conversation() {
  const x = new Float32Array(60*rate);
  function track(index, voice) {
    const speech = read(voices[index]);
    const [before, after] = ['before','after'].map(part => read(voices[index].replace('.wav','-' + part + '.wav')));
    let k = 0;
    function append(samples, gain = 1) {
      for (const v of samples) {
        if (k === x.length) break;
        x[k++] += v * gain;
      }
    }
    for (let i = 0; k < x.length; i++) {
      const word = read(call(voice,pairs[i % pairs.length][index]));
      append(before);
      append(word,activeRMS(speech)/activeRMS(word));
      append(after);
    }
  }
  track(0, 'Samantha'); // No, [name], you had it last time.
  track(1, 'Daniel');   // Did you see what [name] got?
  return x;
}
replay('conversation',[],conversation());
for (const [first,second] of pairs) {
  const a = call('Samantha',first), b = call('Daniel',second);
  for (const gain of [15,8]) {
    replay('chatter-'+gain,[first],mix([...voices,a],
      `[0][1]amix=inputs=2:normalize=0,volume=-${gain}dB[c];[2]adelay=1500[n];[c][n]`));
  }
  for (const [kind,delay,gain] of [['same',0,0],['louder',0,-10],['gap300',300,0],['gap900',900,0]]) {
    replay(kind,[first,second],mix([a,b],`[1]adelay=${delay},volume=${gain}dB[b];[0][b]`));
  }
}
