import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import { root, tmp, assert, sleep } from './harness.mjs';

export const mic = 'body > button[aria-pressed]';
export const stt = process.env.STT_URL || 'http://127.0.0.1:9931';
export function voices() {
  fs.cpSync(process.env.VOICE_DIR || root + '/cache/voice', tmp + '/voices', { recursive: true });
  return tmp + '/voices';
}
export function command(phrase) {
  const file = tmp + '/' + encodeURIComponent(phrase) + '.wav';
  execFileSync(
    'say',
    ['-v', 'Samantha', '-o', file, '--file-format=WAVE', '--data-format=LEI16@16000', phrase],
    { timeout: 10000 }
  );
  assert.ok(fs.statSync(file).size > 4096, 'empty say recording');
  return file;
}
export async function speak(tv, clips, at = 0) {
  const files = clips.map(c =>
    fs.readFileSync(c.endsWith('.wav') ? c : root + '/evals/mic/wav/' + c + '.wav', 'base64')
  );
  if (!at) {
    await sleep(500);
    await tv.wait(
      '!window.auctionSpeaking && !window.auctionCapturing && !document.querySelector("body > button[aria-pressed]").textContent.match(/talking|checking/)',
      18000
    );
    await sleep(160);
  }
  await tv.evaluate('say(' + JSON.stringify(files) + ',Math.max(0,' + at + '-Date.now()))');
}
