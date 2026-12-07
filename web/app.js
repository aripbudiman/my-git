'use strict';

const $ = (id) => document.getElementById(id);

const state = {
  repo: null,      // respons /api/repo
  cmp: null,       // hasil compare
  range: null,     // {from, to, files} yang sedang ditampilkan
  labels: null,    // {source, target}
};

// Membuat elemen DOM. Semua teks dimasukkan sebagai text node (aman dari HTML injection).
function el(tag, props, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (k === 'class') node.className = v;
    else if (k.startsWith('on')) node.addEventListener(k.slice(2), v);
    else node[k] = v;
  }
  node.append(...children.filter((c) => c !== null && c !== undefined && c !== false));
  return node;
}

const store = {
  get(key, fallback) {
    try { return JSON.parse(localStorage.getItem(key)) ?? fallback; } catch { return fallback; }
  },
  set(key, value) { localStorage.setItem(key, JSON.stringify(value)); },
};

async function api(path, params, options = {}) {
  const res = await fetch(`/api/${path}?${new URLSearchParams(params)}`, {
    ...options, headers: { 'X-Compare-Git': '1' },
  });
  const data = await res.json().catch(() => ({ error: `HTTP ${res.status}` }));
  if (!res.ok) throw new Error(data.error);
  return data;
}

function showMessage(text, isError) {
  const box = $('message');
  box.hidden = !text;
  box.textContent = text || '';
  box.classList.toggle('error', !!isError);
}

async function busy(button, text, fn) {
  button.disabled = true;
  showMessage(text);
  try {
    await fn();
    showMessage('');
  } catch (err) {
    showMessage(err.message, true);
  } finally {
    button.disabled = false;
  }
}

const fmtDate = (iso) => new Date(iso).toLocaleString('id-ID', { dateStyle: 'medium', timeStyle: 'short' });

/* ---------- Repository & branch ---------- */

async function openRepo(path) {
  await busy($('openBtn'), 'Membuka repository…', async () => {
    const repo = await api('repo', { path });
    state.cmp = null;
    $('result').hidden = true;
    applyRepo(repo);

    const recent = [repo.path, ...store.get('recent', []).filter((p) => p !== repo.path)].slice(0, 10);
    store.set('recent', recent);
    renderRecent();
  });
}

function applyRepo(repo) {
  state.repo = repo;
  $('repoPath').value = repo.path;
  $('compareBar').hidden = false;
  $('branches').replaceChildren(...repo.branches.map((b) =>
    el('option', { value: b.name }, `${b.remote ? 'remote' : 'lokal'} · ${b.author} · ${fmtDate(b.date)}`)));

  const saved = store.get(`pair:${repo.path}`, {});
  const names = repo.branches.map((b) => b.name);
  const current = repo.current.replace('refs/heads/', '');
  const main = ['origin/main', 'origin/master', 'origin/develop', 'main', 'master', 'develop']
    .find((n) => names.includes(n));
  $('source').value = names.includes(saved.source) ? saved.source : current;
  $('target').value = names.includes(saved.target) ? saved.target : main || '';
}

function renderRecent() {
  const recent = store.get('recent', []);
  $('recent').replaceChildren(
    el('option', { value: '' }, 'Terakhir dibuka…'),
    ...recent.map((p) => el('option', { value: p, title: p }, p.split(/[/\\]/).pop())));
}

async function browse(path) {
  try {
    const data = await api('browse', { path });
    $('browsePath').textContent = data.path;
    $('upBtn').onclick = () => browse(data.parent);
    $('useDir').disabled = !data.isRepo;
    $('useDir').onclick = () => { $('browser').close(); openRepo(data.path); };
    $('dirList').replaceChildren(...data.dirs.map((d) => el('div', {
      class: 'dir-item',
      onclick: () => {
        if (d.isRepo) { $('browser').close(); openRepo(d.path); } else browse(d.path);
      },
    }, el('span', {}, `📁 ${d.name}`), d.isRepo && el('span', { class: 'ok' }, 'git repo'))));
    if (!$('browser').open) $('browser').showModal();
  } catch (err) {
    alert(err.message);
  }
}

/* ---------- Compare ---------- */

async function runCompare() {
  const source = $('source').value.trim();
  const target = $('target').value.trim();
  if (!source || !target) return showMessage('Pilih branch source dan target dulu.', true);

  await busy($('compareBtn'), 'Membandingkan…', async () => {
    const cmp = await api('compare', { path: state.repo.path, source, target, mode: $('mode').value });
    state.cmp = cmp;
    state.labels = { source, target };
    store.set(`pair:${state.repo.path}`, { source, target });
    $('result').hidden = false;
    renderSummary();
    renderCommits();
    renderNotes();
    showRange(cmp, null);
    switchTab(getNotes().length ? 'overview' : 'files');
  });
}

function svg(tag, attrs, text) {
  const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
  if (text !== undefined) node.textContent = text;
  return node;
}

// Gambar percabangan: merge base -> target (atas) dan source (bawah).
function forkGraph() {
  const { cmp, labels } = state;
  const root = svg('svg', { width: 420, height: 100, viewBox: '0 0 420 100' });
  const lane = (y, count, color, name) => {
    root.append(svg('path', { d: `M40 50 C 70 50, 70 ${y}, 100 ${y} L 250 ${y}`, fill: 'none', stroke: color, 'stroke-width': 2 }));
    const dots = Math.min(count, 6);
    for (let i = 0; i < dots; i++) {
      root.append(svg('circle', { cx: 250 - i * 24, cy: y, r: 5, fill: color }));
    }
    const label = name.length > 26 ? `${name.slice(0, 25)}…` : name;
    root.append(svg('text', { x: 262, y: y - 2 }, label));
    root.append(svg('text', { x: 262, y: y + 12 }, `+${count} commit`));
  };
  lane(22, cmp.behind, '#8250df', labels.target);
  lane(76, cmp.ahead, '#1a7f37', labels.source);
  root.append(svg('circle', { cx: 40, cy: 50, r: 6, fill: '#8d96a0' }));
  root.append(svg('text', { x: 4, y: 74 }, cmp.mergeBase ? cmp.mergeBase.slice(0, 8) : 'tanpa base'));
  return root;
}

function renderSummary() {
  const { cmp, labels } = state;
  const added = cmp.files.reduce((s, f) => s + f.added, 0);
  const deleted = cmp.files.reduce((s, f) => s + f.deleted, 0);

  let merge = null;
  if (cmp.conflictChecked) {
    merge = cmp.conflicts.length
      ? el('div', { class: 'bad' }, `⚠ Akan konflik jika di-merge (${cmp.conflicts.length} file): ${cmp.conflicts.join(', ')}`)
      : el('div', { class: 'ok' }, '✓ Bisa di-merge tanpa konflik');
  }

  $('summary').replaceChildren(forkGraph(), el('div', { class: 'info' },
    el('div', {}, el('strong', {}, labels.source), ' → ', el('strong', {}, labels.target)),
    el('div', {}, `${cmp.files.length} file berubah  `,
      el('span', { class: 'plus' }, `+${added}`), '  ',
      el('span', { class: 'minus' }, `−${deleted}`)),
    el('div', { class: 'muted' }, `${cmp.ahead} commit baru, tertinggal ${cmp.behind} commit dari target`),
    merge));
  $('commitCount').textContent = cmp.ahead;
}

function renderCommits() {
  const { cmp, labels } = state;
  const card = (c) => el('div', { class: 'commit', onclick: () => showCommit(c) },
    el('div', {}, el('code', {}, c.short), ' ', el('strong', {}, c.subject), c.merge && el('span', { class: 'muted' }, '  (merge)')),
    el('div', { class: 'muted' }, `${c.author} · ${fmtDate(c.date)}`),
    c.body && el('pre', {}, c.body));
  const group = (title, list, total) => [
    el('h3', {}, `${title} (${total})`),
    ...(list.length ? list.map(card) : [el('div', { class: 'muted' }, 'Tidak ada.')]),
    total > list.length && el('div', { class: 'muted' }, `Hanya ${list.length} commit terbaru yang ditampilkan.`),
  ].filter(Boolean);

  $('tab-commits').replaceChildren(
    ...group(`Ada di ${labels.source}, belum di ${labels.target}`, cmp.commits, cmp.ahead),
    ...group(`Ada di ${labels.target}, belum di ${labels.source}`, cmp.missing, cmp.behind));
}

async function showCommit(commit) {
  try {
    const data = await api('commit', { path: state.repo.path, hash: commit.hash });
    showRange(data, commit);
    switchTab('files');
    window.scrollTo(0, 0);
  } catch (err) {
    showMessage(err.message, true);
  }
}

function switchTab(name) {
  for (const btn of $('tabs').children) btn.classList.toggle('active', btn.dataset.tab === name);
  for (const tab of ['overview', 'files', 'commits']) $(`tab-${tab}`).hidden = tab !== name;
}

/* ---------- File & diff ---------- */

// File yang sudah dilihat diingat per isi diff (from..to), jadi reset jika branch berubah.
const viewedKey = () => `viewed:${state.repo.path}:${state.range.from}:${state.range.to}`;

let observer = null;

function showRange(range, commit) {
  state.range = { ...range, commit };
  $('fileCount').textContent = range.files.length;

  const banner = $('commitBanner');
  banner.hidden = !commit;
  if (commit) {
    banner.replaceChildren('Menampilkan satu commit: ', el('code', {}, commit.short), ` ${commit.subject}  `,
      el('button', { onclick: () => showRange(state.cmp, null) }, 'Kembali ke semua perubahan'));
  }
  renderFiles();
}

function renderFiles() {
  const { files } = state.range;
  const viewed = new Set(store.get(viewedKey(), []));
  const filter = $('fileFilter').value.toLowerCase();
  const visible = files.filter((f) => f.path.toLowerCase().includes(filter))
    .sort((a, b) => a.path.localeCompare(b.path));

  observer?.disconnect();
  observer = new IntersectionObserver((entries) => {
    for (const e of entries) {
      if (e.isIntersecting) {
        observer.unobserve(e.target);
        e.target.load();
      }
    }
  }, { rootMargin: '600px' });

  state.cards = new Map();
  const list = [];
  const diffs = [];
  let lastDir = null;
  for (const file of visible) {
    const slash = file.path.lastIndexOf('/');
    const dir = file.path.slice(0, slash + 1) || './';
    if (dir !== lastDir) list.push(el('div', { class: 'dir' }, dir));
    lastDir = dir;

    const card = fileCard(file, viewed.has(file.path));
    const item = el('div', {
      class: 'file-item',
      title: file.oldPath ? `${file.oldPath} → ${file.path}` : file.path,
      onclick: () => card.node.scrollIntoView(),
    },
    el('span', { class: `status ${file.status}` }, file.status),
    el('span', { class: 'name' }, file.path.slice(slash + 1)),
    el('span', { class: 'stat' }, el('span', { class: 'plus' }, `+${file.added}`), ' ', el('span', { class: 'minus' }, `−${file.deleted}`)));
    item.classList.toggle('viewed', viewed.has(file.path));
    item.classList.toggle('conflict', !state.range.commit && state.cmp.conflicts.includes(file.path));
    card.item = item;
    state.cards.set(file.path, { file, body: card.node.querySelector('.file-body') });
    list.push(item);
    diffs.push(card.node);
  }

  $('fileList').replaceChildren(...list);
  $('diffs').replaceChildren(...(diffs.length ? diffs : [el('div', { class: 'muted' }, 'Tidak ada perubahan.')]));
  for (const node of diffs) observer.observe(node.querySelector('.file-body'));
  updateViewedInfo();
}

function updateViewedInfo() {
  const viewed = new Set(store.get(viewedKey(), []));
  const done = state.range.files.filter((f) => viewed.has(f.path)).length;
  $('viewedInfo').textContent = `${done}/${state.range.files.length} file sudah direview`;
}

function fileCard(file, isViewed) {
  const card = {};
  const body = el('div', { class: 'file-body' }, el('div', { class: 'muted' }, 'Memuat…'));
  body.hidden = isViewed;

  const check = el('input', {
    type: 'checkbox',
    checked: isViewed,
    onchange: () => {
      const viewed = new Set(store.get(viewedKey(), []));
      check.checked ? viewed.add(file.path) : viewed.delete(file.path);
      store.set(viewedKey(), [...viewed]);
      body.hidden = check.checked;
      card.item.classList.toggle('viewed', check.checked);
      updateViewedInfo();
    },
  });

  card.node = el('div', { class: 'file' },
    el('div', { class: 'file-head' },
      el('span', { class: `status ${file.status}` }, file.status),
      el('span', { class: 'path', title: 'Klik untuk buka/tutup', onclick: () => { body.hidden = !body.hidden; } },
        file.oldPath ? `${file.oldPath} → ${file.path}` : file.path),
      el('span', { class: 'stat' }, el('span', { class: 'plus' }, `+${file.added}`), ' ', el('span', { class: 'minus' }, `−${file.deleted}`)),
      el('label', { class: 'check' }, check, ' Sudah dilihat')),
    body);

  body.load = () => loadDiff(file, body, false);
  return card;
}

async function loadDiff(file, body, force) {
  const note = (text) => body.replaceChildren(el('div', { class: 'muted' }, text));
  if (file.binary) return note('File binary, tidak bisa ditampilkan.');

  const size = file.added + file.deleted;
  if (!force && size > 1500) {
    return body.replaceChildren(el('div', { class: 'muted' }, `Diff besar (${size} baris). `,
      el('button', { onclick: () => loadDiff(file, body, true) }, 'Tampilkan')));
  }

  const { from, to } = state.range;
  try {
    const data = await api('diff', {
      path: state.repo.path, from, to, file: file.path, old: file.oldPath || '',
      context: $('context').value, ws: $('ignoreWs').checked ? '1' : '0',
    });
    const hunks = parsePatch(data.patch);
    if (!hunks.length) return note('Tidak ada perubahan isi (rename, mode file, atau hanya spasi).');
    body.replaceChildren(renderTable(file, hunks));
    if (data.truncated) body.append(el('div', { class: 'muted' }, 'Diff dipotong karena terlalu besar.'));
  } catch (err) {
    note(err.message);
  }
}

function parsePatch(patch) {
  const hunks = [];
  let hunk = null;
  let oldNo = 0;
  let newNo = 0;
  const lines = patch.split('\n');
  if (lines.at(-1) === '') lines.pop();
  for (const line of lines) {
    const head = line.match(/^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/);
    if (head) {
      oldNo = Number(head[1]);
      newNo = Number(head[2]);
      hunk = { header: line, lines: [] };
      hunks.push(hunk);
    } else if (line.startsWith('diff --git ')) {
      hunk = null; // perubahan tipe file menghasilkan lebih dari satu bagian
    } else if (hunk) {
      const text = line.slice(1);
      if (line[0] === '+') hunk.lines.push({ type: 'add', newNo: newNo++, text });
      else if (line[0] === '-') hunk.lines.push({ type: 'del', oldNo: oldNo++, text });
      else if (line[0] === ' ') hunk.lines.push({ type: 'ctx', oldNo: oldNo++, newNo: newNo++, text });
    }
  }
  return hunks;
}

// Pasangkan baris dihapus dengan baris ditambah untuk tampilan split & highlight kata.
function pairLines(lines) {
  const rows = [];
  let dels = [];
  let adds = [];
  const flush = () => {
    for (let i = 0; i < Math.max(dels.length, adds.length); i++) {
      const [a, b] = [dels[i], adds[i]];
      if (a && b) markDifference(a, b);
      rows.push([a, b]);
    }
    dels = [];
    adds = [];
  };
  for (const line of lines) {
    if (line.type === 'del') dels.push(line);
    else if (line.type === 'add') adds.push(line);
    else { flush(); rows.push([line, line]); }
  }
  flush();
  return rows;
}

function markDifference(a, b) {
  let start = 0;
  while (start < a.text.length && a.text[start] === b.text[start]) start++;
  let end = 0;
  while (end < a.text.length - start && end < b.text.length - start
    && a.text[a.text.length - 1 - end] === b.text[b.text.length - 1 - end]) end++;
  if (start + end === 0) return; // baris beda total, tidak perlu highlight
  a.mark = [start, a.text.length - end];
  b.mark = [start, b.text.length - end];
}

function codeCell(line, extra) {
  if (!line) return el('td', { class: 'code empty' });
  const sign = { add: '+', del: '-', ctx: ' ' }[line.type];
  const td = el('td', { ...extra, class: `code ${line.type}` }, sign);
  if (line.mark && line.mark[1] > line.mark[0]) {
    const [s, e] = line.mark;
    td.append(line.text.slice(0, s), el('mark', {}, line.text.slice(s, e)), line.text.slice(e));
  } else {
    td.append(line.text);
  }
  return td;
}

function renderTable(file, hunks) {
  const split = $('view').value === 'split';
  const table = el('table', { class: `diff ${split ? 'split' : 'unified'}` });
  const columns = split ? 4 : 3;
  table.dataset.file = file.path;

  // key menentukan sisi mana yang dipilih: 'old'/'new' (split) atau 'any' (unified).
  const numCell = (line, side, key) => {
    const no = line && (side === 'old' ? line.oldNo : line.newNo);
    return el('td', {
      class: `num ${line ? line.type : 'empty'}`,
      title: no ? 'Klik atau geser untuk memberi komentar, Shift+klik untuk memperpanjang' : '',
      onmousedown: no ? (e) => startSelection(e, table, e.currentTarget.parentElement, key, file.path) : null,
    }, no ? String(no) : '');
  };

  const addRow = (cells, oldLine, newLine, picks) => {
    const tr = el('tr', {}, ...cells);
    tr.dataset.anchors = [oldLine?.oldNo && `old:${oldLine.oldNo}`, newLine?.newNo && `new:${newLine.newNo}`]
      .filter(Boolean).join(' ');
    tr.picks = picks;
    tr.lines = { old: oldLine?.oldNo ? oldLine : null, new: newLine?.newNo ? newLine : null };
    table.append(tr);
  };
  const pick = (line, side) => line && {
    side, line: side === 'old' ? line.oldNo : line.newNo, type: line.type, text: line.text,
  };

  for (const hunk of hunks) {
    table.append(el('tr', { class: 'hunk' }, el('td', { colSpan: columns }, hunk.header)));
    const rows = pairLines(hunk.lines);
    if (split) {
      for (const [a, b] of rows) {
        addRow([numCell(a, 'old', 'old'), codeCell(a), numCell(b, 'new', 'new'), codeCell(b)], a, b,
          { old: pick(a, 'old'), new: pick(b, 'new') });
      }
    } else {
      for (const line of hunk.lines) {
        addRow([numCell(line, 'old', 'any'), numCell(line, 'new', 'any'), codeCell(line)], line, line,
          { any: pick(line, line.type === 'del' ? 'old' : 'new') });
      }
    }
  }
  paintNotes(table, file.path, columns);
  return table;
}

/* ---------- Seleksi rentang baris ---------- */

let drag = null;      // seleksi yang sedang digeser
let lastStart = null; // titik awal terakhir, dipakai oleh Shift+klik

const diffRows = (table) => [...table.rows].filter((r) => r.dataset.anchors !== undefined);

function rowsBetween(table, a, b) {
  const rows = diffRows(table);
  const [i, j] = [rows.indexOf(a), rows.indexOf(b)].sort((x, y) => x - y);
  return rows.slice(i, j + 1);
}

// Pada tampilan split hanya kolom sisi yang dipilih yang disorot.
function cellsOf(row, key) {
  const cells = [...row.cells];
  if (cells.length === 4 && key === 'old') return cells.slice(0, 2);
  if (cells.length === 4 && key === 'new') return cells.slice(2);
  return cells;
}

function highlight(rows, key, className) {
  const cells = rows.flatMap((r) => cellsOf(r, key));
  cells.forEach((c) => c.classList.add(className));
  return () => cells.forEach((c) => c.classList.remove(className));
}

function startSelection(event, table, row, key, file) {
  if (event.button !== 0) return;
  event.preventDefault(); // jangan menyorot teks saat digeser
  const extend = event.shiftKey && lastStart?.table === table && lastStart.key === key;
  const start = extend ? lastStart.row : row;
  lastStart = { table, row: start, key };
  drag = { table, key, file, start, end: row, extend, clear: highlight(rowsBetween(table, start, row), key, 'selecting') };
}

document.addEventListener('mouseover', (e) => {
  if (!drag) return;
  const row = e.target.closest('tr');
  if (!row || row.closest('table') !== drag.table || !row.picks?.[drag.key]) return;
  drag.clear();
  drag.end = row;
  drag.clear = highlight(rowsBetween(drag.table, drag.start, row), drag.key, 'selecting');
});

document.addEventListener('mouseup', () => {
  if (!drag) return;
  const { table, key, file, start, end, extend, clear } = drag;
  drag = null;
  clear();
  const rows = rowsBetween(table, start, end).filter((r) => r.picks[key]);
  const first = rows[0].picks[key];
  const last = rows.at(-1).picks[key];
  openEditor(rows, key, extend, {
    file,
    side: last.side, line: last.line, type: last.type,
    startSide: first.side, startLine: first.line, startType: first.type,
    snippet: takeSnippet(rows, key),
    code: rows.map((r) => `${SIGN[r.picks[key].type] || ' '}${r.picks[key].text}`).join('\n'),
  });
});

// Salinan baris yang dikomentari + beberapa baris di atasnya, untuk ditampilkan di Overview.
function takeSnippet(rows, key) {
  const lineOf = (row) => (key === 'any' ? row.lines.new || row.lines.old : row.lines[key]);
  const before = [];
  for (let r = rows[0].previousElementSibling; r && before.length < 4; r = r.previousElementSibling) {
    if (r.classList.contains('hunk')) break;
    if (r.lines && lineOf(r)) before.unshift(r);
  }
  const copy = (hl) => (row) => {
    const l = lineOf(row);
    return { o: l.oldNo, n: l.newNo, t: l.type, s: l.text, hl };
  };
  return [...before.map(copy(false)), ...rows.map(copy(true))];
}

/* ---------- Catatan review ---------- */

const notesKey = () => `notes:${state.repo.path}:${state.labels.source}:${state.labels.target}`;
const getNotes = () => store.get(notesKey(), []);

// Nomor baris pada tampilan per-commit berbeda, jadi catatan diikat ke commit-nya.
const currentScope = () => state.range.commit?.short || '';

function paintNotes(table, path, columns) {
  table.querySelectorAll('tr.note-row:not(.editor)').forEach((r) => r.remove());
  table.querySelectorAll('td.commented').forEach((c) => c.classList.remove('commented'));
  const rows = diffRows(table);
  const find = (side, line) => rows.find((r) => r.dataset.anchors.split(' ').includes(`${side}:${line}`));

  for (const note of getNotes()) {
    if (note.file !== path || (note.commit || '') !== currentScope()) continue;
    const found = locate(table, rows, find, note);
    if (!found) continue; // baris sudah berubah; thread tetap ada di Overview
    const [start, end] = found;
    const key = !note.startSide || note.startSide === note.side ? note.side : 'any';
    const range = rowsBetween(table, start, end);
    highlight(range, key, 'commented');
    // Sisipkan setelah baris terbawah (urutan bisa berbeda antara unified dan split).
    const row = el('tr', {
      class: 'note-row',
      onmouseenter: (e) => { e.currentTarget.unmark = highlight(range, key, 'selected'); },
      onmouseleave: (e) => e.currentTarget.unmark?.(),
    }, el('td', { colSpan: columns }, el('div', { class: 'thread' },
      el('div', { class: 'range' }, `Komentar untuk ${noteRange(note)}`),
      ...threadBody(note))));
    row.dataset.note = note.id;
    range.at(-1).after(row);
  }
}

// Cocokkan isi baris, supaya komentar tidak menempel di baris yang salah setelah ada commit baru.
function locate(table, rows, find, note) {
  const end = find(note.side, note.line);
  const start = (note.startLine && find(note.startSide, note.startLine)) || end;
  const marked = note.snippet?.filter((l) => l.hl);
  if (!marked) return end && [start, end]; // catatan versi lama

  const startSide = note.startSide || note.side;
  const matches = (row, side, line) => row?.lines[side]?.text === line.s;
  if (matches(end, note.side, marked.at(-1)) && matches(start, startSide, marked[0])) return [start, end];

  const candidates = [];
  rows.forEach((row, i) => {
    if (!matches(row, note.side, marked.at(-1))) return;
    const first = rows.slice(Math.max(0, i - marked.length + 1), i + 1).find((r) => matches(r, startSide, marked[0]));
    if (first) candidates.push([first, row]);
  });
  return candidates.length === 1 ? candidates[0] : null;
}

function openEditor(rows, key, extend, target) {
  const table = rows[0].closest('table');
  const columns = table.classList.contains('split') ? 4 : 3;

  // Editor kosong diganti; saat Shift+klik, teks yang sudah diketik ikut dipindah.
  let draft = '';
  for (const old of table.querySelectorAll('tr.editor')) {
    const text = old.querySelector('textarea').value;
    if (extend) draft = draft || text;
    if (extend || !text.trim()) old.close();
  }

  const area = el('textarea', { placeholder: 'Tulis catatan review… (Ctrl+Enter untuk simpan)', value: draft });
  const editor = el('tr', { class: 'note-row editor' });
  const unmark = highlight(rows, key, 'selected');
  editor.close = () => {
    unmark();
    editor.remove();
    // Sorotan milik editor lain yang masih terbuka dipasang kembali.
    table.querySelectorAll('tr.editor').forEach((other) => other.mark());
  };
  editor.mark = () => highlight(rows, key, 'selected');
  const save = () => {
    const text = area.value.trim();
    if (!text) return;
    const note = {
      ...target, text, author: userName(), commit: currentScope(), head: state.range.to, id: Date.now(),
    };
    store.set(notesKey(), [...getNotes(), note]);
    editor.close();
    refreshThreads();
  };
  area.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) save();
    if (e.key === 'Escape') editor.close();
  });
  editor.append(el('td', { colSpan: columns },
    el('div', { class: 'range' }, `Komentar untuk ${noteRange(target)}`),
    area,
    el('button', { class: 'primary', onclick: save }, 'Simpan'), ' ',
    el('button', { onclick: () => editor.close() }, 'Batal')));
  rows.at(-1).after(editor);
  area.focus();
}

/* ---------- Thread ---------- */

const userName = () => state.repo.user || 'Reviewer';
const drafts = new Map(); // balasan yang belum dikirim, agar tidak hilang saat digambar ulang

function refreshThreads() {
  renderNotes();
  for (const table of document.querySelectorAll('#diffs table.diff')) {
    paintNotes(table, table.dataset.file, table.classList.contains('split') ? 4 : 3);
  }
}

function updateNote(id, change) {
  store.set(notesKey(), getNotes().map((n) => (n.id === id ? { ...n, ...change(n) } : n)));
  refreshThreads();
}

function removeNote(id) {
  store.set(notesKey(), getNotes().filter((n) => n.id !== id));
  refreshThreads();
}

function message(author, time, text) {
  const name = author || 'Reviewer';
  return el('div', { class: 'message' },
    el('span', { class: 'avatar' }, name.slice(0, 1).toUpperCase()),
    el('div', {},
      el('div', {}, el('strong', {}, name), el('span', { class: 'muted' }, `  ${fmtDate(time)}`)),
      el('div', { class: 'text' }, text)));
}

// Komentar, balasan, dan tombol aksi. Dipakai di Overview dan di dalam diff.
function threadBody(note) {
  const replies = note.replies || [];
  const input = el('textarea', {
    class: 'reply', rows: 1, value: drafts.get(note.id) || '',
    placeholder: 'Balas… (Ctrl+Enter untuk kirim)',
    oninput: () => drafts.set(note.id, input.value),
    onkeydown: (e) => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) send(); },
  });
  const send = () => {
    const text = input.value.trim();
    if (!text) return;
    drafts.delete(note.id);
    updateNote(note.id, (n) => ({ replies: [...(n.replies || []), { author: userName(), text, id: Date.now() }] }));
  };

  const content = [
    message(note.author, note.id, note.text),
    ...replies.map((r) => message(r.author, r.id, r.text)),
    el('div', { class: 'actions' },
      input,
      el('button', { onclick: send }, 'Kirim'),
      el('button', {
        onclick: () => updateNote(note.id, (n) => ({ resolved: !n.resolved, resolvedBy: userName() })),
      }, note.resolved ? 'Reopen' : 'Resolve'),
      el('button', {
        onclick: () => {
          if (!replies.length || confirm('Hapus komentar beserta semua balasannya?')) removeNote(note.id);
        },
      }, 'Hapus')),
  ];
  if (!note.resolved) return content;
  return [el('details', {},
    el('summary', { class: 'ok' }, `✓ Selesai (resolved oleh ${note.resolvedBy || 'Reviewer'}): ${note.text.slice(0, 80)}`),
    ...content)];
}

/* ---------- Overview ---------- */

function snippetTable(lines) {
  return el('table', { class: 'diff snippet' }, ...lines.map((l) => {
    const hl = l.hl ? ' hl' : '';
    return el('tr', {},
      el('td', { class: `num ${l.t}` }, l.o ? String(l.o) : ''),
      el('td', { class: `num ${l.t}` }, l.n ? String(l.n) : ''),
      el('td', { class: `code ${l.t}${hl}` }, `${SIGN[l.t] || ' '}${l.s}`));
  }));
}

// Seperti "changed this line in version 2": apakah baris yang dikomentari diubah oleh commit setelahnya?
async function checkChanged(note, slot) {
  const numbers = (note.snippet || []).filter((l) => l.hl && l.n).map((l) => l.n);
  const { to } = state.cmp;
  if (!note.head || note.head === to || !numbers.length) return;
  const [first, last] = [Math.min(...numbers), Math.max(...numbers)];
  const params = { path: state.repo.path, from: note.head, to, file: note.file, old: '', ws: '0' };

  try {
    const { patch } = await api('diff', { ...params, context: '0' });
    const touched = [...patch.matchAll(/^@@ -(\d+)(?:,(\d+))? /gm)].some(([, start, count = '1']) => {
      const from = Number(start);
      // count 0 berarti baris disisipkan setelah baris "from"
      return Number(count) === 0 ? from >= first && from < last : from <= last && from + Number(count) - 1 >= first;
    });
    if (!touched) return;

    const diff = el('div', { class: 'file-body' });
    diff.hidden = true;
    const toggle = el('button', {
      onclick: async () => {
        diff.hidden = !diff.hidden;
        if (diff.hidden || diff.childElementCount) return;
        const data = await api('diff', { ...params, context: '3' });
        // Hanya hunk yang menyentuh baris yang dikomentari.
        const hunks = parsePatch(data.patch).filter((h) => h.lines.some((l) => l.oldNo >= first && l.oldNo <= last));
        const lines = (hunks.length ? hunks : parsePatch(data.patch)).flatMap((h) => h.lines);
        diff.append(snippetTable(lines.map((l) => ({ o: l.oldNo, n: l.newNo, t: l.type, s: l.text }))));
      },
    }, 'Bandingkan perubahan');
    slot.replaceChildren(el('div', { class: 'changed' }, '● Baris ini sudah diubah sejak dikomentari ', toggle), diff);
  } catch (err) {
    slot.replaceChildren(el('div', { class: 'muted changed' }, `Tidak bisa mengecek perubahan: ${err.message}`));
  }
}

async function goToNote(note) {
  showMessage('');
  switchTab('files');
  if ((note.commit || '') !== currentScope()) {
    if (!note.commit) {
      showRange(state.cmp, null);
    } else {
      const commit = [...state.cmp.commits, ...state.cmp.missing].find((c) => c.short === note.commit);
      if (commit) await showCommit(commit);
    }
  }
  $('fileFilter').value = '';
  renderFiles();
  const entry = state.cards.get(note.file);
  if (!entry) return showMessage(`${note.file} tidak ada lagi di daftar perubahan.`, true);
  observer.unobserve(entry.body);
  entry.body.hidden = false;
  await loadDiff(entry.file, entry.body, true);
  const row = entry.body.querySelector(`tr[data-note="${note.id}"]`);
  const details = row?.querySelector('details');
  if (details) details.open = true;
  if (!row) showMessage('Baris yang dikomentari sudah berubah. Potongan kode aslinya ada di Overview.');
  (row || entry.body.parentElement).scrollIntoView({ block: row ? 'center' : 'start' });
}

function threadCard(note) {
  const changed = el('div', {});
  checkChanged(note, changed);
  const code = el('div', { class: 'file-body' },
    note.snippet ? snippetTable(note.snippet) : el('pre', {}, note.code));
  const talk = threadBody(note);
  // Thread yang selesai dilipat, potongan kodenya ikut terbuka saat diklik.
  if (note.resolved) {
    code.hidden = true;
    talk[0].addEventListener('toggle', () => { code.hidden = !talk[0].open; });
  }
  return el('div', { class: 'thread-card' },
    el('div', { class: 'thread-head' },
      el('code', {}, note.file),
      el('button', { title: 'Salin path', onclick: () => navigator.clipboard.writeText(note.file) }, '⧉'),
      el('span', { class: 'muted' }, `${noteRange(note)}${note.commit ? ` @ ${note.commit}` : ''}`),
      el('span', { class: 'spacer' }),
      el('button', { onclick: () => goToNote(note) }, 'Lihat di diff')),
    code,
    el('div', { class: 'thread' }, changed, ...talk));
}

const SIGN = { add: '+', del: '-', ctx: '' };

// Contoh: "baris +3", "baris -3 sampai +5", "baris 10 (lama) sampai 12 (lama)".
function noteRange(n) {
  const label = (side, line, type) => {
    // Catatan versi lama belum menyimpan type.
    const sign = type ? SIGN[type] : '';
    return `${sign}${line}${side === 'old' && !sign ? ' (lama)' : ''}`;
  };
  const end = label(n.side, n.line, n.type);
  if (!n.startLine || (n.startLine === n.line && n.startSide === n.side)) return `baris ${end}`;
  return `baris ${label(n.startSide, n.startLine, n.startType)} sampai ${end}`;
}

const noteLocation = (n) => `${n.file} (${noteRange(n)})${n.commit ? ` @ ${n.commit}` : ''}`;

function renderNotes() {
  const notes = getNotes();
  const resolved = notes.filter((n) => n.resolved).length;
  const filter = $('noteFilter').value;
  const shown = notes.filter((n) => filter === 'all' || (filter === 'resolved') === !!n.resolved);

  $('noteCount').textContent = notes.length;
  $('noteSummary').textContent = `${notes.length - resolved} belum selesai, ${resolved} selesai`;
  $('notesList').replaceChildren(...(shown.length ? shown.map(threadCard) : [el('p', { class: 'muted' },
    notes.length ? 'Tidak ada komentar pada filter ini.' : 'Belum ada komentar. Klik atau geser di nomor baris pada tab Perubahan.')]));
}

function notesMarkdown() {
  const { source, target } = state.labels;
  const items = getNotes()
    .sort((a, b) => a.file.localeCompare(b.file) || (a.startLine || a.line) - (b.startLine || b.line))
    .map((n) => {
      const talk = [n, ...(n.replies || [])].map((m) => `**${m.author || 'Reviewer'}:** ${m.text}`).join('\n\n');
      return `## ${n.resolved ? '✓ ' : ''}\`${noteLocation(n)}\`\n\n\`\`\`diff\n${n.code}\n\`\`\`\n\n${talk}\n`;
    });
  return `# Review ${source} → ${target}\n\n${items.join('\n') || '_Tidak ada catatan._\n'}`;
}

/* ---------- Event ---------- */

$('openBtn').onclick = () => openRepo($('repoPath').value.trim());
$('repoPath').onkeydown = (e) => { if (e.key === 'Enter') $('openBtn').click(); };
$('browseBtn').onclick = () => browse(state.repo ? state.repo.path.replace(/[/\\][^/\\]*$/, '') : '');
$('closeBrowser').onclick = () => $('browser').close();
$('recent').onchange = (e) => { if (e.target.value) openRepo(e.target.value); e.target.value = ''; };

$('compareBtn').onclick = runCompare;
$('swapBtn').onclick = () => {
  [$('source').value, $('target').value] = [$('target').value, $('source').value];
  if (state.cmp) runCompare();
};
$('mode').onchange = () => { if (state.cmp) runCompare(); };
for (const id of ['source', 'target']) {
  const input = $(id);
  // Kosongkan saat diklik agar datalist menampilkan semua branch.
  input.onfocus = () => { input.dataset.prev = input.value; input.value = ''; };
  input.onblur = () => { if (!input.value) input.value = input.dataset.prev || ''; };
  input.onkeydown = (e) => { if (e.key === 'Enter') runCompare(); };
}

$('fetchBtn').onclick = () => busy($('fetchBtn'), 'Menjalankan git fetch…', async () => {
  const { source, target } = { source: $('source').value, target: $('target').value };
  applyRepo(await api('fetch', { path: state.repo.path }, { method: 'POST' }));
  $('source').value = source;
  $('target').value = target;
  if (state.cmp) await runCompare();
});

for (const btn of $('tabs').children) btn.onclick = () => switchTab(btn.dataset.tab);
$('fileFilter').oninput = renderFiles;
$('noteFilter').onchange = renderNotes;
for (const id of ['view', 'context', 'ignoreWs']) {
  $(id).onchange = () => {
    store.set(`opt:${id}`, id === 'ignoreWs' ? $(id).checked : $(id).value);
    if (state.range) renderFiles();
  };
}

$('copyNotes').onclick = async () => {
  await navigator.clipboard.writeText(notesMarkdown());
  $('copyNotes').textContent = 'Tersalin ✓';
  setTimeout(() => { $('copyNotes').textContent = 'Salin sebagai Markdown'; }, 1500);
};
$('downloadNotes').onclick = () => {
  const url = URL.createObjectURL(new Blob([notesMarkdown()], { type: 'text/markdown' }));
  el('a', { href: url, download: `review-${state.labels.source.replace(/\W+/g, '-')}.md` }).click();
  URL.revokeObjectURL(url);
};

function setTheme(theme) {
  document.documentElement.dataset.theme = theme;
  store.set('theme', theme);
}
$('themeBtn').onclick = () => setTheme(document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark');

/* ---------- Start ---------- */

setTheme(store.get('theme', matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'));
$('view').value = store.get('opt:view', 'unified');
$('context').value = store.get('opt:context', '3');
$('ignoreWs').checked = store.get('opt:ignoreWs', false);
renderRecent();
const initial = new URLSearchParams(location.hash.slice(1)).get('repo') || store.get('recent', [])[0];
if (initial) openRepo(initial);
