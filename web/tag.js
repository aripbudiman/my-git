'use strict';

/* ---------- Tag: buat dan push tag ---------- */

const tagState = {
  data: null,
  server: {}, // nama tag -> ada/belum/beda, dari "Cek server" atau push terakhir
};

function resetTags() {
  tagState.data = null;
  tagState.server = {};
  $('tagName').value = '';
  $('tagMessage').value = '';
  $('tagHead').textContent = '';
  $('tagWarn').hidden = true;
  $('tagList').replaceChildren();
  updateTagButtons();
}

async function loadTags(check) {
  if (!state.repo) return;
  const { path } = state.repo;
  const data = await api('tags', { path, check: check ? '1' : '0' });
  if (path === state.repo?.path) renderTags(data);
}

const refreshTags = () => loadTags().catch((err) => showMessage(err.message, true));

function renderTags(data) {
  tagState.data = data;
  for (const t of data.tags) if (t.server) tagState.server[t.name] = t.server;

  $('tagHead').textContent = data.head
    ? `Dibuat di commit ${data.head} “${data.subject}” (${data.branch || 'detached HEAD'})`
    : 'Belum ada commit di repository ini.';
  $('tagWarn').hidden = !data.dirty;
  $('tagWarn').textContent = `⚠ ${data.dirty} file belum di-commit dan tidak ikut dalam tag.`;

  const labels = { ada: 'Di server', belum: 'Belum di-push', beda: 'Beda dengan server' };
  const classes = { ada: 'ok', belum: 'warn', beda: 'bad' };
  $('tagList').replaceChildren(...(data.tags.length ? data.tags.map((t) => {
    const where = tagState.server[t.name];
    return el('div', { class: 'review-item cursor-default' },
      el('div', { class: 'info' },
        el('div', {}, el('strong', {}, t.name)),
        el('div', { class: 'muted' }, `${t.commit} · ${t.subject} · ${fmtDate(t.date)}`)),
      where && el('span', { class: classes[where] }, labels[where]),
      el('button', {
        disabled: !data.remote || where === 'ada' || where === 'beda',
        title: data.remote ? `git push ${data.remote} ${t.name}` : 'Repository ini belum punya remote',
        onclick: (e) => runTagSteps(e.currentTarget, t.name, [['push-tag', { tag: t.name }]]),
      }, 'Push'));
  }) : [el('div', { class: 'muted mt-2' }, 'Belum ada tag.')]));
  updateTagButtons();
}

function updateTagButtons() {
  const d = tagState.data;
  $('tagCreateBtn').disabled = !d?.head;
  $('tagCreatePushBtn').disabled = !d?.head || !d.remote;
  $('tagCheckBtn').disabled = !d?.remote;
}

// Menjalankan create-tag dan/atau push-tag untuk satu tag.
async function runTagSteps(button, name, steps) {
  if (work.running) return;
  work.running = true;
  const { path } = state.repo;
  let done = '';
  await busy(button, steps.some(([s]) => s === 'push-tag') ? 'Menjalankan git push…' : 'Membuat tag…', async () => {
    try {
      for (const [step, body] of steps) {
        const data = await api(step, { path }, { method: 'POST', body: JSON.stringify(body) });
        if (path !== state.repo?.path) return;
        if (step === 'create-tag') {
          delete tagState.server[name];
          $('tagName').value = '';
          $('tagMessage').value = '';
          done = `✓ Tag ${name} dibuat. Belum di-push.`;
        } else {
          tagState.server[name] = 'ada';
          done = `✓ Tag ${name} sudah di-push.`;
        }
        renderTags(data);
      }
    } catch (err) {
      await refreshTags(); // tag mungkin sudah dibuat tetapi gagal di-push
      throw err;
    }
  });
  work.running = false;
  updateTagButtons();
  if (done && $('message').hidden) showMessage(done);
}

function submitTag(button, thenPush) {
  const tag = $('tagName').value.trim();
  if (!tag) {
    $('tagName').focus();
    return showMessage('Isi nama tag dulu.', true);
  }
  const steps = [['create-tag', { tag, body: $('tagMessage').value.trim() }]];
  if (thenPush) steps.push(['push-tag', { tag }]);
  runTagSteps(button, tag, steps);
}

$('tagCreateBtn').onclick = (e) => submitTag(e.currentTarget, false);
$('tagCreatePushBtn').onclick = (e) => submitTag(e.currentTarget, true);
$('tagName').onkeydown = (e) => { if (e.key === 'Enter') submitTag($('tagCreateBtn'), false); };
$('tagCheckBtn').onclick = async (e) => {
  await busy(e.currentTarget, 'Mengecek tag di server…', () => loadTags(true));
  updateTagButtons();
};
// Muat ulang saat kembali dari terminal.
window.addEventListener('focus', () => {
  if (!$('tagView').hidden && !work.running) refreshTags();
});
