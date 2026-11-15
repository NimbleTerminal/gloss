import { maxBytes, maxLabel } from './drop.mjs';

const extensions = { 'image/png': '.png', 'image/jpeg': '.jpg', 'image/gif': '.gif', 'image/webp': '.webp', 'image/svg+xml': '.svg', 'application/pdf': '.pdf', 'text/markdown': '.md', 'text/html': '.html', 'text/plain': '.txt', 'text/csv': '.csv', 'application/json': '.json', 'model/stl': '.stl', 'model/3mf': '.3mf' };

// nameFor names a fetched document after the last part of its address,
// with an extension from its content type where the address gives none.
export function nameFor(address, contentType) {
  let name = '';
  try { name = decodeURIComponent(new URL(address).pathname.split('/').filter(Boolean).pop() ?? ''); } catch { /* no name */ }
  name = name.split(/[\\/]/).pop() || 'document';
  const type = (contentType || '').split(';')[0].trim().toLowerCase();
  if (!/\.[a-z0-9]{1,6}$/i.test(name) && extensions[type]) name += extensions[type];
  return name;
}

// FetchProblem is why a document could not be fetched, as kind: 'address'
// (not an http or https URL), 'insecure' (http from an https page),
// 'blocked' (the server is there but does not let other sites read it:
// CORS), 'unreachable', 'timeout', 'cancelled', 'http' (an error status),
// 'large' or 'empty'. host names the server, when there is one.
// advice is what to do instead, for a place with room for one line only.
export class FetchProblem extends Error {
  constructor(kind, message, host = '', advice = '') {
    super(message);
    this.name = 'FetchProblem';
    this.kind = kind;
    this.host = host;
    this.advice = advice;
  }
}

// addressFrom is what was typed or pasted as an address: trimmed, and
// https:// when it names no scheme.
export function addressFrom(text) {
  const address = String(text ?? '').trim();
  if (!address || /^[a-z][a-z0-9+.-]*:/i.test(address)) return address;
  return `https://${address}`;
}

const timeoutMs = 60000;

// requestFailed works out why the browser gave no response. The browser does
// not say whether CORS refused it, so a second, opaque request asks only
// whether the server answers at all: if it does, its policy is what refused.
async function requestFailed(error, address, host, send, signal) {
  if (error?.name === 'AbortError') return new FetchProblem('cancelled', 'Cancelled.', host);
  if (error?.name === 'TimeoutError') return new FetchProblem('timeout', `${host} did not answer within a minute.`, host);
  try {
    await send(address, { method: 'HEAD', mode: 'no-cors', credentials: 'omit', redirect: 'follow', referrerPolicy: 'no-referrer', signal: AbortSignal.any([AbortSignal.timeout(10000), ...(signal ? [signal] : [])]) });
  } catch (probe) {
    if (probe?.name === 'AbortError') return new FetchProblem('cancelled', 'Cancelled.', host);
    return new FetchProblem('unreachable', `Could not reach ${host}. Check the address, or your connection.`, host);
  }
  return new FetchProblem('blocked', `${host} does not let other websites read its files, so your browser will not hand this one to gloss.`, host, 'Download it and drop the file here instead.');
}

// fetchDocument fetches the address, in the browser, and gives its name
// and bytes. The address's server must allow it (CORS); the size limit is
// gloss's own. A failure is a FetchProblem. Options: progress(got, total)
// as it arrives (total null when unknown), a signal to cancel it, and
// secure, when the page is https, which no browser fetches http from.
export async function fetchDocument(address, send = fetch, { progress = null, signal = null, secure = globalThis.location?.protocol === 'https:' } = {}) {
  let url;
  try { url = new URL(address); } catch { throw new FetchProblem('address', 'Give an http or https URL.'); }
  if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password) throw new FetchProblem('address', 'Only http and https URLs without credentials are allowed.', url.host);
  const host = url.host;
  if (secure && url.protocol === 'http:') throw new FetchProblem('insecure', 'This page is https, so your browser will not fetch an http:// address from it. Try its https:// address.', host);
  let response;
  try {
    response = await send(address, { mode: 'cors', credentials: 'omit', redirect: 'follow', referrerPolicy: 'no-referrer', signal: AbortSignal.any([AbortSignal.timeout(timeoutMs), ...(signal ? [signal] : [])]) });
  } catch (error) {
    throw await requestFailed(error, address, host, send, signal);
  }
  if (!response.ok) throw new FetchProblem('http', `${host} answered HTTP ${response.status}${response.statusText ? ` ${response.statusText}` : ''}.`, host);
  const length = Number(response.headers.get('content-length'));
  const encoding = response.headers.get('content-encoding');
  const total = (!encoding || encoding === 'identity') && length > 0 ? length : null;
  if (length > maxBytes) {
    await response.body?.cancel();
    throw new FetchProblem('large', `The document is over ${maxLabel}.`, host);
  }
  const reader = response.body?.getReader();
  if (!reader) throw new FetchProblem('empty', 'The document is empty.', host);
  const chunks = [];
  let size = 0;
  progress?.(0, total);
  try {
    while (true) {
      let part;
      try { part = await reader.read(); } catch (error) { throw await requestFailed(error, address, host, send, signal); }
      const { done, value } = part;
      if (done) break;
      size += value.length;
      if (size > maxBytes) {
        await reader.cancel();
        throw new FetchProblem('large', `The document is over ${maxLabel}.`, host);
      }
      chunks.push(value);
      progress?.(size, total);
    }
  } finally { reader.releaseLock(); }
  const bytes = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) { bytes.set(chunk, offset); offset += chunk.length; }
  if (bytes.length === 0) throw new FetchProblem('empty', 'The document is empty.', host);
  return [nameFor(response.url || address, response.headers.get('content-type')), bytes];
}
