'use strict';

/* ---------- Perubahan Lokal: add, commit, push ---------- */

const work = {
  status: null,
  selected: null, // {path, staged}
  running: false, // cegah dua operasi git berjalan bersamaan
};

function resetWork() {
  work.status = null;
  work.selected = null;
  $('commitSummary').value = '';
  $('commitBody').value = '';
  $('unstagedList').replaceChildren();
  $('stagedList').replaceChildren();
  $('workDiff').replaceChildren();
  $('workBranch').textContent = '';
  $('workSync').textContent = '';
  closeBranchMenu();
}

// Draft commit disimpan per project agar tidak hilang saat pindah project atau reload.
const draftKey = (path) => `draft:${path}`;
function saveDraft() {
  if (state.repo) store.set(draftKey(state.repo.path), { summary: $('commitSummary').value, body: $('commitBody').value });
}
function loadDraft() {
  const draft = store.get(draftKey(state.repo.path), {});
  $('commitSummary').value = draft.summary || '';
  $('commitBody').value = draft.body || '';
}

async function loadStatus() {
  if (!state.repo) return;
  const { path } = state.repo;
  try {
    const status = await api('status', { path });
    if (path === state.repo?.path) renderWork(status);
  } catch (err) {
    showMessage(err.message, true);
  }
}

const changeCount = (s) => new Set([...s.staged, ...s.unstaged].map((f) => f.path)).size;

function renderWork(status) {
  work.status = status;
  const data = side[state.project.id] ||= {};
  if (data.changes !== changeCount(status)) {
    data.changes = changeCount(status);
    renderProjects();
  }
  $('workBranch').textContent = status.branch || '(detached HEAD)';
  $('workSync').textContent = status.upstream
    ? `↑${status.ahead} ↓${status.behind} ${status.upstream}`
    : 'belum ada upstream';

  // Pertahankan file terpilih; jika pindah daftar (add/unstage), ikuti.
  const all = [
    ...status.unstaged.map((f) => ({ ...f, staged: false })),
    ...status.staged.map((f) => ({ ...f, staged: true })),
  ];
  const current = all.find((f) => f.path === work.selected?.path && f.staged === work.selected.staged)
    || all.find((f) => f.path === work.selected?.path)
    || all[0];
  work.selected = current ? { path: current.path, staged: current.staged } : null;

  renderWorkList('unstaged', all.filter((f) => !f.staged));
  renderWorkList('staged', all.filter((f) => f.staged));
  updateWorkButtons();
  showWorkDiff(current);
}

function renderWorkList(name, files) {
  $(`${name}Count`).textContent = files.length;
  $(`${name}List`).replaceChildren(...(files.length ? files.map((file) => {
    const selected = work.selected.path === file.path && work.selected.staged === file.staged;
    const label = file.oldPath ? `${file.oldPath} → ${file.path}` : file.path;
    return el('div', {
      class: `file-item${selected ? ' selected' : ''}`,
      title: label,
      onclick: () => {
        work.selected = { path: file.path, staged: file.staged };
        renderWork(work.status);
      },
    },
    el('span', { class: `status ${file.status}` }, file.status),
    el('span', { class: 'name' }, label),
    el('button', {
      class: 'small',
      onclick: (e) => {
        e.stopPropagation();
        if (file.staged) changeIndex(e.currentTarget, 'unstage', [file]);
        else changeIndex(e.currentTarget, 'stage', [file]);
      },
    }, file.staged ? 'Unstage' : 'Add'));
  }) : [el('div', { class: 'muted' }, 'Tidak ada.')]));
}

function updateWorkButtons() {
  const s = work.status;
  if (!s) return;
  const canPush = !!s.branch && (s.upstream ? s.ahead > 0 : !!s.remote);
  $('stageAll').disabled = !s.unstaged.length;
  $('unstageAll').disabled = !s.staged.length;
  $('commitBtn').disabled = !s.staged.length;
  $('commitPushBtn').disabled = !s.staged.length || !s.branch || !(s.upstream || s.remote);
  $('pushBtn').disabled = !canPush;
  $('pushBtn').textContent = s.ahead ? `Push (${s.ahead})` : 'Push';
  $('pushBtn').title = s.upstream ? `git push ke ${s.upstream}` : `git push -u ${s.remote} ${s.branch}`;
  $('branchFrom').textContent = s.branch || 'commit saat ini';
  $('pullBtn').disabled = !s.branch || !s.upstream;
  $('pullBtn').textContent = `↓ Pull ${s.branch || ''}${s.behind ? ` (${s.behind})` : ''}`;
  $('pullBtn').title = s.upstream ? `git pull dari ${s.upstream}` : 'Branch ini belum punya upstream';
}

async function showWorkDiff(file) {
  const box = $('workDiff');
  if (!file) {
    box.replaceChildren(el('div', { class: 'muted' }, 'Tidak ada perubahan. Working tree bersih.'));
    return;
  }
  const body = el('div', { class: 'file-body' }, el('div', { class: 'muted' }, 'Memuat…'));
  box.replaceChildren(el('div', { class: 'file' },
    el('div', { class: 'file-head' },
      el('span', { class: `status ${file.status}` }, file.status),
      el('span', { class: 'path' }, file.path),
      el('span', { class: 'muted' }, file.staged ? 'staged' : 'belum di-stage')),
    body));

  const note = (text) => body.replaceChildren(el('div', { class: 'muted' }, text));
  try {
    const data = await api('workdiff', {
      path: state.repo.path, file: file.path, old: file.oldPath || '', staged: file.staged ? '1' : '0',
    });
    if (file.status === 'U') {
      // Diff konflik berformat gabungan, tampilkan apa adanya.
      body.replaceChildren(el('pre', {}, data.patch || 'File konflik.'));
      return;
    }
    const hunks = parsePatch(data.patch);
    if (!hunks.length) return note('Tidak ada isi yang bisa ditampilkan (file binary, kosong, rename, atau mode file).');
    const table = el('table', { class: 'diff snippet' });
    for (const hunk of hunks) {
      pairLines(hunk.lines); // menandai kata yang berubah
      table.append(el('tr', { class: 'hunk' }, el('td', { colSpan: 3 }, hunk.header)),
        ...hunk.lines.map((l) => el('tr', {},
          el('td', { class: `num ${l.type}` }, l.oldNo ? String(l.oldNo) : ''),
          el('td', { class: `num ${l.type}` }, l.newNo ? String(l.newNo) : ''),
          codeCell(l))));
    }
    body.replaceChildren(table);
    if (data.truncated) body.append(el('div', { class: 'muted' }, 'Diff dipotong karena terlalu besar.'));
  } catch (err) {
    note(err.message);
  }
}

// Menjalankan operasi git (POST) lalu menggambar status terbaru.
async function gitAction(button, text, steps) {
  if (work.running) return false;
  work.running = true;
  let ok = false;
  const { path } = state.repo;
  await busy(button, text, async () => {
    try {
      for (const [name, data] of steps) {
        const status = await api(name, { path }, { method: 'POST', body: JSON.stringify(data) });
        const current = path === state.repo?.path;
        if (current) renderWork(status);
        if (name === 'create-commit') {
          store.set(draftKey(path), {});
          if (current) loadDraft();
        }
      }
      ok = true;
    } catch (err) {
      await loadStatus(); // sebagian langkah mungkin sudah berhasil
      throw err;
    }
  });
  work.running = false;
  updateWorkButtons();
  return ok;
}

function changeIndex(button, action, files) {
  const conflicts = action === 'stage' ? files.filter((f) => f.status === 'U') : [];
  if (conflicts.length && !confirm(`Add akan menandai konflik sebagai selesai:\n${conflicts.map((f) => f.path).join('\n')}\n\nSudah diperbaiki?`)) return;
  const paths = files.flatMap((f) => (f.oldPath ? [f.oldPath, f.path] : [f.path]));
  // File lama pada rename yang sudah staged tidak ada lagi di index, jadi jangan ikut di-add.
  gitAction(button, '', [[action, { paths: action === 'stage' ? files.map((f) => f.path) : paths }]]);
}

async function commit(button, thenPush) {
  const summary = $('commitSummary').value.trim();
  if (!summary) {
    $('commitSummary').focus();
    return showMessage('Isi judul commit dulu.', true);
  }
  const steps = [['create-commit', { summary, body: $('commitBody').value.trim() }]];
  if (thenPush) steps.push(['push', {}]);
  if (await gitAction(button, thenPush ? 'Commit dan push…' : 'Menyimpan commit…', steps)) {
    showMessage(thenPush ? '✓ Commit sudah di-push.' : '✓ Commit tersimpan. Belum di-push.');
  }
}

/* ---------- Menu branch: pull, checkout, branch baru ---------- */

function closeBranchMenu() {
  $('branchPanel').hidden = true;
  $('branchBtn').ariaExpanded = 'false';
}

// Daftar branch dibaca ulang tiap dibuka, karena bisa berubah dari terminal.
async function openBranchMenu() {
  if (!state.repo) return;
  $('branchPanel').hidden = false;
  $('branchBtn').ariaExpanded = 'true';
  $('branchSearch').value = '';
  $('newBranchName').value = '';
  renderBranchList();
  await reloadRepo();
  renderBranchList();
}

async function reloadRepo() {
  const { path } = state.repo;
  try {
    const repo = await api('repo', { path });
    if (path !== state.repo?.path) return;
    const [source, target] = [$('source').value, $('target').value];
    applyRepo(repo);
    $('source').value = source;
    $('target').value = target;
  } catch (err) {
    showMessage(err.message, true);
  }
}

function renderBranchList() {
  if (!state.repo) return;
  const query = $('branchSearch').value.trim().toLowerCase();
  const current = work.status?.branch;
  const shown = state.repo.branches.filter((b) => b.name.toLowerCase().includes(query));
  const group = (title, list) => (list.length ? [el('div', { class: 'menu-label' }, title), ...list.map((b) => {
    const active = !b.remote && b.name === current;
    return el('button', {
      class: `branch-item w-full${active ? ' current' : ''}`,
      title: `${b.name}\n${b.subject}\n${b.author} · ${fmtDate(b.date)}`,
      disabled: active,
      onclick: () => switchBranch('checkout', { branch: b.name, remote: b.remote }),
    },
    el('span', { class: 'w-3 shrink-0' }, active ? '✓' : ''),
    el('span', { class: 'name' }, b.name));
  })] : []);
  $('branchList').replaceChildren(...(shown.length ? [
    ...group('Lokal', shown.filter((b) => !b.remote)),
    ...group('Remote', shown.filter((b) => b.remote)),
  ] : [el('div', { class: 'muted px-2 py-1' }, 'Branch tidak ditemukan.')]));
}

// Operasi yang memindahkan atau memajukan branch.
async function switchBranch(name, data, done) {
  closeBranchMenu();
  const ok = await gitAction($('branchBtn'), `Menjalankan git ${name === 'pull' ? 'pull' : 'checkout'}…`, [[name, data]]);
  await reloadRepo();
  leaveReview(); // MR yang terbuka dibandingkan ulang saat dibuka lagi
  if (!ok) return;
  // Remote yang sudah punya branch lokal bernama sama pindah ke branch lokal itu.
  showMessage(name === 'checkout' ? `✓ Sekarang di branch ${work.status.branch}.` : done);
}

function createBranch() {
  const branch = $('newBranchName').value.trim();
  if (!branch) return $('newBranchName').focus();
  switchBranch('branch', { branch }, `✓ Branch ${branch} dibuat dan aktif.`);
}

$('branchBtn').onclick = () => ($('branchPanel').hidden ? openBranchMenu() : closeBranchMenu());
$('pullBtn').onclick = () => switchBranch('pull', {}, '✓ Pull berhasil.');
$('newBranchBtn').onclick = createBranch;
$('newBranchName').onkeydown = (e) => { if (e.key === 'Enter') createBranch(); };
$('branchSearch').oninput = renderBranchList;
document.addEventListener('pointerdown', (e) => { if (!$('branchMenu').contains(e.target)) closeBranchMenu(); });
document.addEventListener('keydown', (e) => { if (e.key === 'Escape') closeBranchMenu(); });

$('commitSummary').oninput = saveDraft;
$('commitBody').oninput = saveDraft;
$('refreshBtn').onclick = loadStatus;
$('stageAll').onclick = (e) => changeIndex(e.currentTarget, 'stage', work.status.unstaged);
$('unstageAll').onclick = (e) => changeIndex(e.currentTarget, 'unstage', work.status.staged);
$('commitBtn').onclick = (e) => commit(e.currentTarget, false);
$('commitPushBtn').onclick = (e) => commit(e.currentTarget, true);
$('pushBtn').onclick = async (e) => {
  if (await gitAction(e.currentTarget, 'Menjalankan git push…', [['push', {}]])) showMessage('✓ Push berhasil.');
};
// Muat ulang saat kembali dari editor.
window.addEventListener('focus', () => {
  if (!$('work').hidden && !work.running) loadStatus();
});
