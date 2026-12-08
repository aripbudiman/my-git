'use strict';

/* ---------- Sidebar (pohon project) dan daftar Merge Request ---------- */

let projects = [];
// Posisi terakhir (project, tab, MR yang terbuka) supaya kembali sama setelah reload.
const ui = { project: null, tabs: {}, review: {}, preview: {}, expanded: {}, ...store.get('ui', {}) };
const saveUI = () => store.set('ui', ui);

// Isi pohon sidebar per project: daftar MR dan jumlah file yang berubah.
const side = {};
const SIDE_LIMIT = 10;

async function loadProjects() {
  projects = await api('projects', {});
  renderProjects();
  for (const p of projects) {
    if (ui.expanded[p.id] && !p.missing) refreshSide(p);
  }
}

async function refreshSide(project) {
  const data = side[project.id] ||= {};
  const [list, status] = await Promise.allSettled([
    api('reviews', { project: project.id }),
    api('status', { path: project.path }),
  ]);
  if (list.status === 'fulfilled') data.reviews = list.value;
  if (status.status === 'fulfilled') data.changes = changeCount(status.value);
  renderProjects();
}

const FOLDER = {
  closed: 'M3 6.5A1.5 1.5 0 0 1 4.5 5h4.6l2.2 2.5h8.2A1.5 1.5 0 0 1 21 9v9a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 18z',
  open: 'M3 18V6.5A1.5 1.5 0 0 1 4.5 5h4.6l2.2 2.5h6.2A1.5 1.5 0 0 1 19 9v2M3 18l2.6-6.2A1.3 1.3 0 0 1 6.8 11h13.7a1 1 0 0 1 .9 1.4l-2.5 6.200a1.5 1.5 0 0 1-1.4.9H4.500A1.5 1.5 0 0 1 3 18z',
};

function folderIcon(open) {
  const icon = svg('svg', {
    class: 'icon', viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor',
    'stroke-width': 1.6, 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': 'true',
  });
  icon.append(svg('path', { d: open ? FOLDER.open : FOLDER.closed }));
  return icon;
}

function renderProjects() {
  const query = $('projectSearch').value.trim().toLowerCase();
  const shown = projects.filter((p) => p.name.toLowerCase().includes(query));
  $('projectList').replaceChildren(...(shown.length || !query ? shown.map(projectNode)
    : [el('div', { class: 'muted px-3 py-2' }, 'Project tidak ditemukan.')]));
  $('empty').hidden = !!state.project;
  renderHeader();
}

function projectNode(p) {
  const open = !!ui.expanded[p.id];
  const current = p.id === state.project?.id;
  const toggle = () => {
    ui.expanded[p.id] = !open;
    saveUI();
    renderProjects();
    if (!open && !p.missing) refreshSide(p);
  };
  return el('div', {},
    el('div', {
      class: `project${current ? ' current' : ''}${p.missing ? ' missing' : ''}`,
      title: p.missing ? `${p.path} (folder tidak ditemukan)` : p.path,
      onclick: () => (current ? toggle() : navigate(p, ui.tabs[p.id] || 'compare')),
    },
    folderIcon(open),
    el('span', { class: 'name' }, p.name),
    el('button', {
      class: 'remove',
      title: 'Hapus dari sidebar',
      onclick: (e) => { e.stopPropagation(); removeProject(p); },
    }, '✕'),
    el('button', {
      class: 'chevron',
      title: open ? 'Tutup' : 'Buka',
      ariaExpanded: String(open),
      onclick: (e) => { e.stopPropagation(); toggle(); },
    }, open ? '▾' : '▸')),
    open && projectTree(p, current));
}

function projectTree(p, current) {
  const data = side[p.id] || {};
  const tab = current ? ui.tabs[p.id] || 'compare' : '';
  const openId = tab === 'compare' ? ui.review[p.id] : null;
  const list = data.reviews || [];
  // MR yang sedang dibuka selalu ikut tampil.
  const shown = list.filter((r, i) => i < SIDE_LIMIT || r.id === openId);
  const item = (cls, onclick, ...children) => el('div', { class: `nav-item${cls}`, onclick }, ...children);

  return el('div', { class: 'tree' },
    item(tab === 'compare' && !openId ? ' active' : '', () => navigate(p, 'compare', null),
      el('span', { class: 'name' }, 'Merge Request'),
      el('span', { class: 'badge' }, String(list.filter((r) => r.status === 'open').length || ''))),
    ...shown.map((r) => {
      const title = r.title || `${r.source} → ${r.target}`;
      const node = item(` sub${r.id === openId ? ' active' : ''}`, () => navigate(p, 'compare', r.id),
        el('span', { class: `dot ${r.status}` }),
        el('span', { class: 'name' }, title));
      node.title = `#${r.id} ${title}\n${r.source} → ${r.target} (${r.status === 'done' ? 'selesai' : 'open'})`;
      return node;
    }),
    list.length > shown.length && item(' sub', () => navigate(p, 'compare', null),
      el('span', { class: 'name' }, `Lihat semua (${list.length})…`)),
    item(tab === 'work' ? ' active' : '', () => navigate(p, 'work'),
      el('span', { class: 'name' }, 'Perubahan Lokal'),
      el('span', { class: 'badge' }, String(data.changes || ''))),
    item(tab === 'tag' ? ' active' : '', () => navigate(p, 'tag'),
      el('span', { class: 'name' }, 'Tag')));
}

function renderHeader() {
  if (!state.project) return;
  $('sectionName').textContent = { work: 'Perubahan Lokal', tag: 'Tag' }[ui.tabs[state.project.id]] || 'Merge Request';
}

// Pindah ke satu menu di sidebar. reviewId: angka = buka MR itu, null = daftar MR.
function navigate(project, tab, reviewId) {
  const { id } = project;
  ui.expanded[id] = true;
  ui.tabs[id] = tab;
  const pick = reviewId !== undefined;
  if (pick) {
    delete ui.preview[id];
    if (reviewId) ui.review[id] = reviewId;
    else delete ui.review[id];
  }
  saveUI();
  if (state.project?.id !== id || !state.repo) {
    refreshSide(project);
    return selectProject(project);
  }
  showMessage('');
  if (pick) {
    state.token++;
    leaveReview();
  }
  showTab(tab);
}

function leaveReview() {
  state.review = null;
  state.cmp = null;
  state.range = null;
  state.view = null;
  observer?.disconnect();
  $('result').hidden = true;
  $('reviewPanel').hidden = true;
}

/* ---------- Alamat (route) ---------- */

// Setiap menu dan tab punya alamat sendiri, jadi link bisa langsung dibagikan:
//   /mr/<id>/<overview|perubahan|commit|network>, /mr/<id>/commit/<hash>
//   /project/<id>/<mr|lokal|tag>, /project/<id>/compare/<tab>?source=&target=&mode=
const TAB_SLUG = { overview: 'overview', files: 'perubahan', commits: 'commit', network: 'network' };
const SECTION_SLUG = { work: 'lokal', tag: 'tag' };

// Alamat untuk yang sedang tampil, atau null selama masih memuat.
function currentPath() {
  if (!state.project) return '/';
  if (!state.repo) return null;
  const { id } = state.project;
  const section = SECTION_SLUG[ui.tabs[id]];
  if (section) return `/project/${id}/${section}`;
  const { review, view, range } = state;
  if (!review) return $('reviewPanel').hidden ? null : `/project/${id}/mr`;
  if (!view) return null;
  const tab = view === 'files' && range.commit ? `commit/${range.commit.short}` : TAB_SLUG[view];
  if (review.id) return `/mr/${review.id}/${tab}`;
  const { source, target, mode } = review;
  return `/project/${id}/compare/${tab}?${new URLSearchParams({ source, target, mode })}`;
}

function syncURL() {
  const path = currentPath();
  if (!path || path === location.pathname + location.search) return;
  // "/" dan "/mr/<id>" hanya dilengkapi, bukan halaman baru di riwayat browser.
  const incomplete = /^\/(mr\/\d+\/?)?$/.test(location.pathname);
  history[incomplete ? 'replaceState' : 'pushState'](null, '', path);
}

function parseRoute() {
  const [root, number, ...rest] = location.pathname.split('/').filter(Boolean);
  const id = Number(number);
  if (!id) return null;
  const view = ([slug, hash]) => {
    if (slug === 'commit' && hash) return { tab: 'files', commit: hash };
    const tab = Object.keys(TAB_SLUG).find((name) => TAB_SLUG[name] === slug);
    return tab ? { tab } : null;
  };
  if (root === 'mr') return { mr: id, section: 'compare', view: view(rest) };
  if (root !== 'project') return null;
  const [slug, ...tail] = rest;
  const section = Object.keys(SECTION_SLUG).find((name) => SECTION_SLUG[name] === slug) || 'compare';
  const query = new URLSearchParams(location.search);
  const preview = slug === 'compare' && query.get('source') && query.get('target')
    ? { source: query.get('source'), target: query.get('target'), mode: query.get('mode') || 'mr' }
    : null;
  return { project: id, section, preview, view: view(tail) };
}

// Membuka tujuan sesuai alamat, dipakai saat halaman dimuat dan tombol back/forward.
// false: alamat tidak menunjuk ke mana pun.
async function openRoute() {
  const route = parseRoute();
  if (!route) return false;
  const token = ++state.token;
  const id = route.mr ? (await api('review/project', { id: route.mr })).project : route.project;
  if (token !== state.token) return true;
  const project = projects.find((p) => p.id === id);
  if (!project) return false;

  const { review } = state;
  const { preview } = route;
  const loaded = state.project?.id === id && !!state.repo;
  const same = loaded && !!review && !!state.view && (route.mr
    ? review.id === route.mr
    : !!preview && !review.id && ['source', 'target', 'mode'].every((k) => review[k] === preview[k]));

  ui.expanded[id] = true;
  ui.tabs[id] = route.section;
  if (route.section === 'compare') {
    delete ui.review[id];
    delete ui.preview[id];
    if (route.mr) ui.review[id] = route.mr;
    else if (preview) ui.preview[id] = preview;
    state.pending = route.view && { mr: route.mr, ...route.view };
  }
  saveUI();
  showMessage('');

  if (!loaded) {
    refreshSide(project);
    await selectProject(project);
    return true;
  }
  if (route.section === 'compare') {
    if (same) {
      // MR sudah terbuka: cukup pindah tab tanpa memuat ulang.
      const { pending } = state;
      state.pending = null;
      if (pending) await openView(pending);
    } else {
      leaveReview();
    }
  }
  showTab(route.section);
  return true;
}

// Menampilkan satu tab MR; commit diisi untuk tampilan satu commit.
async function openView({ tab, commit }) {
  if (commit) {
    const found = [...state.cmp.commits, ...state.cmp.missing].find((c) => c.hash.startsWith(commit));
    const token = state.token;
    if (found) await showCommit(found);
    if (token !== state.token || (found && state.range.commit?.hash === found.hash)) return;
    switchTab('commits');
    // setTimeout: agar tidak terhapus oleh pesan "Membuka MR…" yang baru dibersihkan setelah ini.
    if (!found) setTimeout(() => showMessage(`Commit ${commit} tidak ada di MR ini.`, true));
    return;
  }
  if (state.range.commit) showRange(state.cmp, null);
  switchTab(tab);
}

async function selectProject(project) {
  const token = ++state.token;
  state.project = project;
  state.repo = null;
  leaveReview();
  resetWork();
  resetTags();
  showMessage('');
  if (project) {
    ui.project = project.id;
    ui.expanded[project.id] ??= true;
  }
  saveUI();
  renderProjects();
  $('projectHead').hidden = !project;
  $('compareView').hidden = true;
  $('work').hidden = true;
  $('tagView').hidden = true;
  document.body.classList.remove('work-mode');
  if (!project) return syncURL();

  if (ui.expanded[project.id] && !project.missing) refreshSide(project);
  $('projectName').textContent = project.name;
  $('projectPath').textContent = project.path;
  try {
    const repo = await api('repo', { path: project.path });
    if (token !== state.token) return;
    applyRepo(repo);
    loadDraft();
    showTab(ui.tabs[project.id] || 'compare');
  } catch (err) {
    if (token === state.token) showMessage(err.message, true);
  }
}

async function removeProject(project) {
  if (!confirm(`Hapus "${project.name}" dari sidebar?\nFolder dan riwayat MR tetap aman; tambahkan lagi untuk memunculkannya.`)) return;
  try {
    await post('projects/remove', { id: project.id });
    await loadProjects();
    if (state.project?.id === project.id) await selectProject(projects[0] || null);
  } catch (err) {
    showMessage(err.message, true);
  }
}

function applyRepo(repo) {
  state.repo = repo;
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

function showTab(name) {
  ui.tabs[state.project.id] = name;
  saveUI();
  renderProjects();
  $('compareView').hidden = name !== 'compare';
  $('work').hidden = name !== 'work';
  $('tagView').hidden = name !== 'tag';
  document.body.classList.toggle('work-mode', name === 'work');
  syncURL();
  loadStatus(); // juga mengisi angka di menu Perubahan Lokal
  if (name === 'tag') loadTags();

  if (name !== 'compare' || state.review) return;
  const saved = ui.review[state.project.id];
  const preview = ui.preview[state.project.id];
  if (saved) openReview(saved);
  else if (preview) {
    $('source').value = preview.source;
    $('target').value = preview.target;
    $('mode').value = preview.mode;
    $('reviewPanel').hidden = true;
    runCompare();
  } else showReviewList();
}

/* ---------- Daftar MR ---------- */

let reviews = [];

async function showReviewList() {
  const token = ++state.token;
  leaveReview();
  delete ui.review[state.project.id];
  delete ui.preview[state.project.id];
  state.pending = null;
  saveUI();
  renderProjects();
  $('reviewPanel').hidden = false;
  syncURL();
  $('reviewList').replaceChildren(el('div', { class: 'muted' }, 'Memuat…'));
  try {
    const list = await api('reviews', { project: state.project.id });
    if (token !== state.token) return;
    reviews = list;
    (side[state.project.id] ||= {}).reviews = list;
    renderProjects();
    renderReviewList();
  } catch (err) {
    showMessage(err.message, true);
  }
}

function renderReviewList() {
  const filter = $('reviewFilter').value;
  const shown = reviews.filter((r) => filter === 'all' || r.status === filter);
  $('reviewList').replaceChildren(...(shown.length ? shown.map((r) => el('div', {
    class: 'review-item',
    onclick: () => openReview(r.id),
  },
  el('span', { class: `pill ${r.status}` }, r.status === 'done' ? 'Selesai' : 'Open'),
  el('div', { class: 'info' },
    el('div', {}, el('strong', {}, r.title || `${r.source} → ${r.target}`)),
    el('div', { class: 'muted' }, `#${r.id} · ${r.source} → ${r.target} · ${r.commits} commit · ${r.files} file · diperbarui ${fmtDate(r.updatedAt)}`)),
  el('span', { class: r.openNotes ? 'warn' : 'muted' },
    r.notes ? `💬 ${r.openNotes} belum selesai / ${r.notes}` : 'tanpa komentar'),
  el('button', {
    onclick: async (e) => {
      e.stopPropagation();
      if (!confirm(`Hapus MR #${r.id} beserta komentarnya? Tidak bisa dibatalkan.`)) return;
      try {
        await post('review/delete', { id: r.id });
        showReviewList();
      } catch (err) {
        showMessage(err.message, true);
      }
    },
  }, 'Hapus'))) : [el('div', { class: 'muted' },
    reviews.length ? 'Tidak ada MR pada filter ini.' : 'Belum ada MR. Bandingkan dua branch, lalu simpan dengan judul.')]));
}

/* ---------- Satu MR ---------- */

function showReview(review) {
  // Memuat ulang MR yang sama (Fetch, Merge) tetap di tab semula.
  const old = state.review;
  const keep = state.view && old.id === review.id && old.source === review.source && old.target === review.target
    ? { tab: state.view, commit: state.view === 'files' ? state.range.commit?.hash : undefined }
    : null;
  const { pending } = state;
  const wanted = pending && (!pending.mr || pending.mr === review.id) ? pending : keep;
  state.pending = null;
  state.view = null;
  state.review = review;
  state.cmp = review.snapshot;
  state.labels = { source: review.source, target: review.target };
  if (review.id) {
    ui.review[state.project.id] = review.id;
    delete ui.preview[state.project.id];
  } else {
    delete ui.review[state.project.id];
    ui.preview[state.project.id] = { source: review.source, target: review.target, mode: review.mode };
  }
  saveUI();
  renderProjects();
  refreshSide(state.project);
  $('source').value = review.source;
  $('target').value = review.target;
  $('mode').value = review.mode;
  $('reviewPanel').hidden = true;
  $('result').hidden = false;
  renderReviewBar();
  renderSummary();
  renderCommits();
  $('fileFilter').value = '';
  renderNotes();
  showRange(state.cmp, null);
  openView(wanted || { tab: getNotes().length ? 'overview' : 'files' });
}

function renderReviewBar() {
  const { id, title, status } = state.review;
  const done = status === 'done';
  $('reviewTitle').textContent = id ? `#${id} ${title}` : '';
  $('reviewStatus').textContent = !id ? 'Pratinjau, belum disimpan' : done ? 'Selesai' : 'Open';
  $('reviewStatus').className = `pill ${id ? status : 'preview'}`;
  $('titleInput').hidden = $('saveMrBtn').hidden = !!id;
  for (const name of ['copyLinkBtn', 'copyMrBtn', 'renameBtn', 'doneBtn']) $(name).hidden = !id;
  $('doneBtn').textContent = done ? 'Buka lagi' : 'Tandai selesai';
  $('mergeBtn').hidden = !id || done || !state.cmp.ahead;
}

// Menjalankan permintaan yang menghasilkan review, lalu menampilkannya.
async function loadReview(button, text, request) {
  const token = ++state.token;
  let notice = '';
  await busy(button, text, async () => {
    const review = await request();
    if (token !== state.token) return; // sudah pindah project
    notice = review.notice;
    showReview(review);
  });
  if (notice && token === state.token) showMessage(notice);
}

async function openReview(id) {
  await loadReview($('compareBtn'), 'Membuka MR…', () => post('review/open', { id }));
  // MR sudah tidak ada (misalnya dihapus): kembali ke daftar.
  if (!state.review && ui.review[state.project?.id] === id) {
    const error = $('message').textContent;
    history.replaceState(null, '', '/');
    await showReviewList();
    showMessage(error, true);
  }
}

function runCompare() {
  const source = $('source').value.trim();
  const target = $('target').value.trim();
  if (!source || !target) return showMessage('Pilih branch source dan target dulu.', true);
  store.set(`pair:${state.repo.path}`, { source, target });
  // Judul yang sudah diketik hanya berlaku untuk pasangan branch yang sama.
  if (state.review?.source !== source || state.review?.target !== target) $('titleInput').value = '';
  return loadReview($('compareBtn'), 'Membandingkan…',
    () => post('review/compare', { project: state.project.id, source, target, mode: $('mode').value }));
}

async function saveAsMR() {
  const title = $('titleInput').value.trim();
  if (!title) {
    $('titleInput').focus();
    return showMessage('Isi judul MR dulu.', true);
  }
  const { source, target, mode, viewed } = state.review;
  const project = state.project.id;
  await loadReview($('saveMrBtn'), 'Menyimpan MR…', async () => {
    const review = await post('review/compare', { project, source, target, mode, title });
    // Tanda "sudah dilihat" selama pratinjau ikut disimpan.
    if (Object.keys(viewed).length) await post('review/save', { id: review.id, viewed });
    return { ...review, viewed: { ...review.viewed, ...viewed } };
  });
}

async function renameReview() {
  const { review } = state;
  const title = prompt('Judul MR:', review.title || `${review.source} → ${review.target}`)?.trim();
  if (!title) return;
  try {
    await post('review/save', { id: review.id, title });
    review.title = title;
    if (state.review === review) renderReviewBar();
    refreshSide(state.project);
  } catch (err) {
    showMessage(err.message, true);
  }
}

/* ---------- Tambah project ---------- */

async function addProject(path) {
  const project = await post('projects/add', { path });
  await loadProjects();
  return projects.find((p) => p.id === project.id);
}

// Dialog tetap terbuka supaya beberapa folder bisa ditambahkan sekaligus.
async function browse(path) {
  try {
    const data = await api('browse', { path });
    $('browsePath').value = data.path;
    $('upBtn').onclick = () => browse(data.parent);
    const added = (dir) => projects.some((p) => p.path === dir);
    const add = async (dir) => {
      try {
        await selectProject(await addProject(dir));
        browse(data.path);
      } catch (err) {
        alert(err.message);
      }
    };
    $('useDir').disabled = !data.isRepo || added(data.path);
    $('useDir').onclick = () => add(data.path);
    $('dirList').replaceChildren(...data.dirs.map((d) => el('div', {
      class: 'dir-item',
      onclick: () => browse(d.path),
    },
    el('span', {}, `📁 ${d.name}`),
    d.isRepo && (added(d.path)
      ? el('span', { class: 'ok' }, '✓ ditambahkan')
      : el('button', { onclick: (e) => { e.stopPropagation(); add(d.path); } }, '+ Tambah')))));
    if (!$('browser').open) $('browser').showModal();
  } catch (err) {
    alert(err.message);
  }
}

/* ---------- Pindahkan data lama dari localStorage ---------- */

async function importOldData() {
  if (store.get('migrated', false)) return;
  const keys = Object.keys(localStorage);
  let failed = 0;
  for (const path of store.get('recent', [])) {
    await post('projects/add', { path }).catch(() => {}); // folder lama mungkin sudah dihapus
  }
  for (const key of keys.filter((k) => k.startsWith('notes:'))) {
    const notes = store.get(key, []);
    // notes:<path>:<source>:<target>; nama branch tidak mungkin berisi ':'
    const parts = key.slice('notes:'.length).split(':');
    const target = parts.pop();
    const source = parts.pop();
    const path = parts.join(':');
    if (!notes.length) continue;
    const viewed = {};
    const prefix = `viewed:${path}:`;
    for (const k of keys.filter((v) => v.startsWith(prefix))) viewed[k.slice(prefix.length)] = store.get(k, []);
    await post('import', { path, source, target, notes, viewed }).catch(() => { failed++; });
  }
  store.set('migrated', true); // data lama di browser tidak dihapus
  if (failed) showMessage(`${failed} catatan lama tidak bisa dipindahkan (folder repository tidak ditemukan).`, true);
}

/* ---------- Event ---------- */

$('projectSearch').oninput = renderProjects;
$('addProjectBtn').onclick = () => browse(state.project ? state.project.path.replace(/[/\\][^/\\]*$/, '') : '');
$('closeBrowser').onclick = () => $('browser').close();
$('browsePath').onkeydown = (e) => { if (e.key === 'Enter') browse(e.target.value.trim()); };

$('compareBtn').onclick = runCompare;
$('swapBtn').onclick = () => {
  [$('source').value, $('target').value] = [$('target').value, $('source').value];
  if (state.review) runCompare();
};
$('mode').onchange = () => { if (state.review) runCompare(); };
for (const id of ['source', 'target']) {
  const input = $(id);
  // Kosongkan saat diklik agar datalist menampilkan semua branch.
  input.onfocus = () => { input.dataset.prev = input.value; input.value = ''; };
  input.onblur = () => { if (!input.value) input.value = input.dataset.prev || ''; };
  input.onkeydown = (e) => { if (e.key === 'Enter') runCompare(); };
}

$('fetchBtn').onclick = async () => {
  const token = state.token;
  let fetched = false;
  await busy($('fetchBtn'), 'Menjalankan git fetch…', async () => {
    const [source, target] = [$('source').value, $('target').value];
    const repo = await api('fetch', { path: state.repo.path }, { method: 'POST' });
    if (token !== state.token) return;
    applyRepo(repo);
    $('source').value = source;
    $('target').value = target;
    fetched = true;
  });
  if (!fetched || !state.review) return;
  if (state.review.id) openReview(state.review.id);
  else runCompare();
};

// Link tab yang sedang dibuka. Browser mendapat halamannya, curl mendapat Markdown.
const shareURL = () => location.origin + currentPath();

async function copyText(text, done) {
  try {
    await navigator.clipboard.writeText(await text);
    showMessage(done);
  } catch (err) {
    showMessage(`Tidak bisa menyalin: ${err.message}`, true);
  }
}

$('copyLinkBtn').onclick = () => copyText(shareURL(), `✓ Link disalin: ${shareURL()}`);
$('copyMrBtn').onclick = () => copyText(fetch(`/mr/${state.review.id}.md`).then(async (res) => {
  const body = await res.text();
  if (!res.ok) throw new Error(body);
  return body;
}), '✓ Isi MR disalin. Tempel ke chat AI.');

/* ---------- Merge ---------- */

function mergeHint() {
  $('mergeHint').textContent = $('mergePush').checked
    ? 'Hasil merge langsung terkirim ke server.'
    : 'Hanya di komputer ini. Server belum berubah sampai branch target di-push.';
}

$('mergeBtn').onclick = () => {
  const { source, target } = state.review;
  const { branches } = state.repo;
  $('mergeSource').textContent = source;
  $('mergeTarget').textContent = target;
  const hasRemote = branches.some((b) => b.remote);
  $('mergePush').disabled = !hasRemote;
  // Target seperti origin/master berarti yang ingin diubah adalah server.
  $('mergePush').checked = branches.some((b) => b.remote && b.name === target);
  mergeHint();
  $('mergeDialog').showModal();
};
$('mergePush').onchange = mergeHint;
$('mergeCancel').onclick = () => $('mergeDialog').close();
$('mergeConfirm').onclick = async () => {
  const { id, target } = state.review;
  const data = { id, expect: state.cmp.to, push: $('mergePush').checked };
  $('mergeDialog').close();
  let merged = false;
  await busy($('mergeBtn'), 'Menjalankan merge…', async () => {
    await post('review/merge', data);
    merged = true;
  });
  if (!merged) return;
  await reloadRepo();
  refreshSide(state.project);
  if (state.review?.id !== id) return;
  await openReview(id);
  showMessage(data.push ? `✓ Sudah di-merge ke ${target} dan di-push.` : `✓ Sudah di-merge di komputer ini. Branch target belum di-push.`);
};

$('saveMrBtn').onclick = saveAsMR;
$('titleInput').onkeydown = (e) => { if (e.key === 'Enter') saveAsMR(); };
$('renameBtn').onclick = renameReview;
$('backBtn').onclick = () => { showMessage(''); showReviewList(); };
$('reviewFilter').onchange = renderReviewList;
$('doneBtn').onclick = async () => {
  const { review } = state;
  const status = review.status === 'done' ? 'open' : 'done';
  try {
    await post('review/save', { id: review.id, status });
    review.status = status;
    if (state.review === review) renderReviewBar();
    refreshSide(state.project);
  } catch (err) {
    showMessage(err.message, true);
  }
};

/* ---------- Start ---------- */

async function start() {
  try {
    await importOldData();
    await loadProjects();
    // mygit <folder> menambahkan dan membuka folder tersebut.
    const fromCLI = new URLSearchParams(location.hash.slice(1)).get('repo');
    let initial = projects.find((p) => p.id === ui.project) || projects[0];
    if (fromCLI) {
      history.replaceState(null, '', location.pathname);
      initial = await addProject(fromCLI);
    } else if (await openRoute()) {
      return;
    }
    history.replaceState(null, '', '/');
    await selectProject(initial || null);
  } catch (err) {
    // Alamat menunjuk MR yang sudah tidak ada: buka posisi terakhir.
    history.replaceState(null, '', '/');
    await selectProject(projects.find((p) => p.id === ui.project) || projects[0] || null);
    showMessage(err.message, true);
  }
}
window.onpopstate = () => openRoute().catch((err) => showMessage(err.message, true));
start();
