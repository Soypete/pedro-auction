import { build, check, finish } from './harness.mjs';

const parts = { A: 'voice', B: 'party', C: 'failure', D: 'pedro' };
const requested = process.argv.slice(2);
const timeout = setTimeout(() => {
  check('Under three minutes', () => { throw Error('timeout'); }).catch(finish);
}, 173000);

await check('Build and launch Chrome', build).catch(finish);
const selected = new Set(requested.length ? requested : Object.keys(parts));
for (const id of selected) {
  if (!Object.hasOwn(parts, id)) {
    await check('Unknown scenario', () => { throw Error('Expected A, B, C or D'); }).catch(finish);
  }
}

function run(id) {
  if (!selected.has(id)) return Promise.resolve();
  return check(id + ' ' + parts[id], async () => {
    const mod = await import('./' + parts[id] + '.mjs');
    await mod[parts[id]]();
  });
}
// A and D share the real recognizer. C uses its own failed endpoint.
await Promise.allSettled([run('A').finally(() => run('D')), run('B'), run('C')]);

clearTimeout(timeout);
await finish();
