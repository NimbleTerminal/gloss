import { readWithProgress, downloadStatus } from './download.mjs';
import { installDrop } from './drop.mjs';
import { saveFile } from './save.mjs';
import { bootConfig, emptied } from './boot.mjs';
import { openLibrary } from './library.mjs';
import { pickFiles, pickFolder, inputPicker } from './pickers.mjs';
import { fetchDocument, addressFrom } from './remote.mjs';
import { parserWorkers } from './parser-worker.mjs';

const config = bootConfig(document.querySelector('#gloss-boot')?.textContent, location.href);
const $ = selector => document.querySelector(selector);
const status = $('#status');
function message(text) {
  status.replaceChildren(document.createTextNode(text));
  const retry = document.createElement('button');
  retry.textContent = config.mode === 'app' ? 'Restart' : 'Restart demo';
  retry.addEventListener('click', () => location.reload());
  status.append(retry);
  status.hidden = false;
}
const hint = $('#drop');
const invitation = hint.textContent;
let focus = () => {};
function notice(text) {
  hint.textContent = text;
  hint.hidden = false;
  setTimeout(() => { hint.hidden = true; hint.textContent = invitation; }, 4000);
}

// In app mode what is opened is kept in the browser's storage for this
// site, and a later visit finds it again. The demo keeps nothing.
const library = config.mode === 'app' ? await openLibrary() : null;
async function tellLibrary() {
  const line = $('#library');
  if (!line || !library) return;
  const kept = await library.list();
  const size = kept.reduce((sum, f) => sum + f.size, 0);
  line.textContent = kept.length ? `${kept.length} file${kept.length === 1 ? '' : 's'} kept in this browser (${sizeText(size)})` : 'Nothing kept yet';
  $('#forget').hidden = kept.length === 0;
}
function sizeText(bytes) {
  return bytes >= 2 ** 20 ? `${(bytes / 2 ** 20).toFixed(1)} MiB` : `${Math.max(1, Math.round(bytes / 1024))} KiB`;
}
async function open(names, contents, { keep = true, required = false } = {}) {
  if (typeof window.gloss_drop !== 'function') return notice('gloss is still loading.');
  const accepted = [], data = [];
  for (let i = 0; i < names.length; i++) {
    const error = window.gloss_validate(names[i], contents[i]);
    if (error) {
      if (required) throw new Error(`${names[i]}: ${error}`);
      notice(`${names[i]}: ${error}`); continue;
    }
    accepted.push(names[i]); data.push(contents[i]);
  }
  names = accepted; contents = data;
  if (!names.length) return;
  window.gloss_drop(names, contents);
  focus();
  if (keep && library) {
    for (let i = 0; i < names.length; i++) await library.keep(names[i], contents[i]);
    await tellLibrary();
  }
}
let fetching = false;
async function openURL(address) {
  if (fetching) throw new Error('A document is already being fetched.');
  if (typeof window.gloss_validate !== 'function') throw new Error('gloss is still loading.');
  fetching = true;
  try {
    const [name, data] = await fetchDocument(address);
    await open([name], [data], { keep: false, required: true });
  } catch (error) {
    throw error.advice ? new Error(`${error.message} ${error.advice}`) : error;
  } finally { fetching = false; }
}
installDrop(window, hint, open, notice, openURL);

// installURLDialog makes Open URL… ask for an address and open it. The
// dialog stays open on a failure, saying why and what still works: for a
// server that does not let other sites read it, the address in a new tab to
// save and drop, or the command that opens it in a terminal.
function installURLDialog() {
  const dialog = $('#url-dialog');
  if (!dialog) return;
  const input = $('#url-input'), progress = $('#url-progress'), problem = $('#url-problem');
  const openButton = $('#url-open');
  let stop = null;
  const reset = () => {
    problem.hidden = true;
    $('#url-blocked').hidden = true;
    $('#url-https').hidden = true;
    progress.textContent = '';
  };
  const busy = on => { openButton.disabled = on; input.readOnly = on; };
  $('#open-url').addEventListener('click', () => {
    reset();
    busy(false);
    dialog.showModal();
    input.select();
  });
  const close = () => { stop?.abort(); dialog.close(); };
  $('#url-cancel').addEventListener('click', close);
  dialog.addEventListener('close', () => { stop?.abort(); focus(); });
  input.addEventListener('input', reset);
  $('#url-copy').addEventListener('click', async () => {
    try { await navigator.clipboard.writeText($('#url-command').textContent); $('#url-copy').textContent = 'Copied'; } catch { $('#url-copy').textContent = 'Select and copy it'; }
  });
  $('#url-https').addEventListener('click', () => {
    input.value = input.value.trim().replace(/^http:/i, 'https:');
    $('#url-form').requestSubmit();
  });
  $('#url-form').addEventListener('submit', async event => {
    event.preventDefault();
    if (stop) return;
    const address = addressFrom(input.value);
    if (!address) { input.focus(); return; }
    input.value = address;
    reset();
    if (typeof window.gloss_validate !== 'function') { progress.textContent = 'gloss is still loading.'; return; }
    busy(true);
    stop = new AbortController();
    progress.textContent = 'Connecting…';
    try {
      const [name, data] = await fetchDocument(address, fetch, {
        signal: stop.signal,
        progress: (got, total) => { progress.textContent = total ? `Fetching… ${sizeText(got)} of ${sizeText(total)} (${Math.floor(got / total * 100)}%)` : `Fetching… ${sizeText(got)}`; },
      });
      await open([name], [data], { keep: false, required: true });
      dialog.close();
    } catch (error) {
      if (error.kind === 'cancelled') return;
      progress.textContent = '';
      $('#url-problem-text').textContent = error.message || String(error);
      if (error.kind === 'blocked') {
        $('#url-download').href = address;
        $('#url-command').textContent = `gloss '${address.replaceAll("'", "'\\''")}'`;
        $('#url-copy').textContent = 'Copy';
        $('#url-blocked').hidden = false;
      }
      $('#url-https').hidden = error.kind !== 'insecure';
      problem.hidden = false;
    } finally {
      stop = null;
      busy(false);
    }
  });
}
// The landing page forwards an explicit URL drop from beside its iframe.
window.addEventListener('message', event => {
  if (event.origin !== location.origin || event.source !== window.parent || event.data?.type !== 'gloss-url-drop' || typeof event.data.url !== 'string') return;
  openURL(event.data.url).catch(error => notice(error.message));
});
window.gloss_save = (name, bytes) => saveFile(name, bytes);
window.addEventListener('gloss-exit', () => message(config.mode === 'app' ? 'You quit gloss. Restart to open your files again.' : 'You quit gloss. Restart to explore again.'));

if (config.mode === 'app') {
  const chosen = async ([names, contents, skipped]) => {
    if (skipped.length) notice(`Skipped ${skipped.join(', ')}`);
    if (names.length) await open(names, contents);
  };
  const input = inputPicker(document);
  $('#open-files')?.addEventListener('click', () => pickFiles(window, input).then(chosen, error => notice(error.message)));
  $('#open-folder')?.addEventListener('click', () => pickFolder(window, input).then(chosen, error => notice(error.message)));
  // Forgetting is of everything: gloss holds what it was given in its own
  // memory, so the page starts again, with nothing to open.
  $('#forget')?.addEventListener('click', async () => { await library.forget(); location.replace(emptied(location.href)); });
  installURLDialog();
  await tellLibrary();
  if (config.src && $('#notice')) {
    // The bar takes its room before the terminal measures what is left.
    $('#notice').textContent = `Fetching ${config.src}…`;
    $('#notice').hidden = false;
  }
}

try {
  const { BoobaTerminal, parseRendererFromURL } = await import('./booba/booba.js');
  await import('./ntshim/pdfium/pdfium-shim.js');
  // PDF initialization is asynchronous; its Go bridge waits for readiness.
  window.ntshim.pdfium.ready.catch(error => console.error('PDF renderer:', error));
  const go = new Go();
  go.argv = config.argv;
  status.textContent = 'Connecting to download gloss…';
  // The build records the decoded size, which a compressed response hides.
  const sizeText = fetch('app.wasm.size').then(r => (r.ok ? r.text() : ''), () => '');
  const response = await fetch('app.wasm');
  if (!response.ok) throw new Error(`Download failed: HTTP ${response.status}`);
  const bytes = await readWithProgress(response, (loaded, total) => {
    status.textContent = downloadStatus(loaded, total);
  }, Number(await sizeText));
  status.textContent = 'Download complete. Compiling WebAssembly…';
  const module = await WebAssembly.compile(bytes);
  window.glossParseWorker = parserWorkers(module);
  const instance = await WebAssembly.instantiate(module, go.importObject);
  status.textContent = 'Starting the terminal…';
  const terminal = new BoobaTerminal('terminal', { renderer: parseRendererFromURL() });
  await terminal.init();
  // Videos play in the browser's own <video>, laid over the cells gloss gives
  // them: register the terminal as ntvideo's host before gloss starts.
  const { registerBoobaHost } = await import('./ntvideo/surface.js');
  registerBoobaHost('terminal', terminal);
  go.run(instance).catch(error => message(`Unable to run gloss: ${error.message || error}`));
  terminal.connectWasm();
  status.hidden = true;
  focus = () => terminal.focus();
  focus();
  if (config.mode === 'app') {
    // What was kept comes back first; then what the link asks for.
    const [names, contents] = await library.load();
    if (names.length) await open(names, contents, { keep: false });
    if (config.src) {
      const where = $('#notice');
      try {
        const [name, data] = await fetchDocument(config.src);
        // Shown, and not kept: a link must not be able to fill the visitor's library,
        // pushing out the files they chose to keep.
        await open([name], [data], { keep: false, required: true });
        if (where) { where.textContent = `Opened ${name} from ${new URL(config.src).host}: fetched by your browser at this link's request, and not kept. Nothing else was fetched, and nothing was uploaded.`; where.hidden = false; }
      } catch (error) {
        if (where) { where.textContent = `${error.message}${error.advice ? ` ${error.advice}` : ''} (${config.src})`; where.hidden = false; }
      }
    }
  }
} catch (error) {
  console.error(error);
  message(`Unable to start gloss: ${error.message || error}`);
}
