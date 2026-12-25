// Exercise the shipped worklet and WAV encoder, including browser block sizes.
import fs from 'node:fs';
import vm from 'node:vm';

export function worklet(source) {
  let Detector;
  const page = {
    AudioWorkletProcessor: class {
      port = {postMessage: msg => this.clips.push(msg.samples)};
      clips = [];
    },
    registerProcessor: (_, cls) => { Detector = cls; }
  };
  vm.runInNewContext(source,page);
  return {Detector, wav:page.wav};
}

export function read(file) {
  const b = fs.readFileSync(file);
  for (let i = 12; i + 8 <= b.length;) {
    const size = b.readUInt32LE(i+4);
    if (b.toString('latin1',i,i+4) === 'data') {
      const x = new Float32Array(size/2);
      for (let k=0; k<x.length; k++) x[k] = b.readInt16LE(i+8+2*k)/32768;
      return x;
    }
    i += 8 + size + size%2;
  }
  throw Error('Missing WAV data');
}
