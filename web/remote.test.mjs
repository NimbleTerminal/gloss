import test from 'node:test';
import assert from 'node:assert/strict';
import { fetchDocument, nameFor, addressFrom, FetchProblem } from './remote.mjs';

test('a document is fetched by the browser and named after its address', async () => {
  const send = async () => new Response(new Uint8Array([1, 2, 3]), { headers: { 'content-type': 'image/png' } });
  const [name, bytes] = await fetchDocument('https://files.test/photos/holiday.png?x=1', send);
  assert.equal(name, 'holiday.png');
  assert.deepEqual([...bytes], [1, 2, 3]);
});

test('a name comes from the address, or the content type when the address has none', () => {
  assert.equal(nameFor('https://files.test/a/b/report.pdf', ''), 'report.pdf');
  assert.equal(nameFor('https://files.test/', 'image/png'), 'document.png');
  assert.equal(nameFor('https://files.test/view', 'application/pdf; charset=x'), 'view.pdf');
  assert.equal(nameFor('https://files.test/odd', 'application/octet-stream'), 'odd');
});

test('failures are said plainly: not found, too large, refused', async () => {
  await assert.rejects(fetchDocument('https://files.test/x', async () => new Response('', { status: 404 })), /HTTP 404/);
  const huge = async () => new Response(new Uint8Array(1), { headers: { 'content-length': String(200 * 2 ** 20) } });
  await assert.rejects(fetchDocument('https://files.test/x', huge), /128 MiB/);
  await assert.rejects(fetchDocument('https://files.test/x', async () => { throw new TypeError('Failed to fetch'); }), /reach files\.test/);
  await assert.rejects(fetchDocument('https://files.test/x', async () => new Response('')), /empty/);
});

test('remote requests omit credentials and referrers, use CORS and have a deadline', async () => {
  await fetchDocument('https://files.test/a.png', async (url, options) => {
    assert.equal(options.mode, 'cors');
    assert.equal(options.credentials, 'omit');
    assert.equal(options.referrerPolicy, 'no-referrer');
    assert.ok(options.signal instanceof AbortSignal);
    return new Response('abc');
  });
  for (const url of ['file:///etc/passwd', 'javascript:alert(1)', 'https://user:pass@files.test/a', '/relative']) {
    await assert.rejects(fetchDocument(url, () => { throw new Error('must not request'); }), /http|credentials/);
  }
});

test('a streaming response without a size header is cancelled at the limit', async () => {
  let cancelled = false;
  let chunks = 0;
  const chunk = new Uint8Array(2 ** 20);
  const response = new Response(new ReadableStream({
    pull(controller) { chunks++; controller.enqueue(chunk); },
    cancel() { cancelled = true; },
  }));
  await assert.rejects(fetchDocument('https://files.test/a', async () => response), /128 MiB/);
  assert.equal(cancelled, true);
  assert.ok(chunks <= 130);
});

test('an address may be typed without its scheme, and is trimmed', () => {
  assert.equal(addressFrom('  files.test/a.pdf \n'), 'https://files.test/a.pdf');
  assert.equal(addressFrom('http://files.test/a.pdf'), 'http://files.test/a.pdf');
  assert.equal(addressFrom('HTTPS://files.test/'), 'HTTPS://files.test/');
  assert.equal(addressFrom(''), '');
});

test('a server that is there but does not let pages read it is told apart from one out of reach', async () => {
  const asked = [];
  const blocking = async (url, options) => {
    asked.push(options);
    if (options.mode === 'cors') throw new TypeError('Failed to fetch');
    return new Response(null, { status: 200 }); // an opaque answer: the server is there
  };
  const blocked = await fetchDocument('https://files.test/a.pdf', blocking).catch(e => e);
  assert.ok(blocked instanceof FetchProblem);
  assert.equal(blocked.kind, 'blocked');
  assert.equal(blocked.host, 'files.test');
  assert.match(blocked.message, /files\.test does not let other websites read its files/);
  assert.match(blocked.advice, /drop the file here/);
  const probe = asked[1];
  assert.equal(probe.mode, 'no-cors');
  assert.equal(probe.method, 'HEAD');
  assert.equal(probe.credentials, 'omit');
  assert.equal(probe.referrerPolicy, 'no-referrer');

  const away = await fetchDocument('https://files.test/a.pdf', async () => { throw new TypeError('Failed to fetch'); }).catch(e => e);
  assert.equal(away.kind, 'unreachable');
});

test('an http address from an https page is refused before any request', async () => {
  const problem = await fetchDocument('http://files.test/a.pdf', () => { throw new Error('must not request'); }, { secure: true }).catch(e => e);
  assert.equal(problem.kind, 'insecure');
  assert.match(problem.message, /https/);
  // From an http page it is asked for.
  await fetchDocument('http://files.test/a.pdf', async () => new Response('abc'), { secure: false });
});

test('a server error and a slow server are said as such', async () => {
  const missing = await fetchDocument('https://files.test/x', async () => new Response('', { status: 404, statusText: 'Not Found' })).catch(e => e);
  assert.equal(missing.kind, 'http');
  assert.match(missing.message, /files\.test answered HTTP 404/);
  const slow = async (url, options) => { if (options.mode === 'cors') throw new DOMException('timed out', 'TimeoutError'); return new Response(null); };
  const late = await fetchDocument('https://files.test/x', slow).catch(e => e);
  assert.equal(late.kind, 'timeout');
});

test('progress is told, and a fetch can be cancelled', async () => {
  const seen = [];
  const send = async () => new Response(new Uint8Array(10), { headers: { 'content-length': '10' } });
  await fetchDocument('https://files.test/a', send, { progress: (got, total) => seen.push([got, total]) });
  assert.deepEqual(seen.at(-1), [10, 10]);
  const stop = new AbortController();
  stop.abort();
  const cancelled = await fetchDocument('https://files.test/a', async (url, options) => {
    if (options.signal.aborted) throw new DOMException('aborted', 'AbortError');
    return new Response('abc');
  }, { signal: stop.signal }).catch(e => e);
  assert.equal(cancelled.kind, 'cancelled');
});
