/**
 * FileVault Frontend
 * Authors: dyelubay, bsandykb
 */

const API_BASE = '/api';
const TOKEN_KEY = 'filevault_token';
const USER_KEY = 'filevault_user';
const MAX_UPLOAD_BYTES = 64 * 1024 * 1024; // 64 MiB — matches gRPC limit

let selectedFile = null;
let cachedFiles = [];
let confirmResolver = null;

const getToken = () => localStorage.getItem(TOKEN_KEY);
const getUser = () => JSON.parse(localStorage.getItem(USER_KEY) || 'null');

const escapeHtml = (value) => {
  const div = document.createElement('div');
  div.textContent = value ?? '';
  return div.innerHTML;
};

const setSession = (token, user) => {
  localStorage.setItem(TOKEN_KEY, token);
  localStorage.setItem(USER_KEY, JSON.stringify(user));
};

const clearSession = () => {
  localStorage.removeItem(TOKEN_KEY);
  localStorage.removeItem(USER_KEY);
};

const setLoading = (visible) => {
  const overlay = document.getElementById('loading-overlay');
  overlay.classList.toggle('hidden', !visible);
  overlay.classList.toggle('flex', visible);
};

const showToast = (message, isError = false) => {
  const toast = document.getElementById('toast');
  const inner = document.getElementById('toast-inner');
  const icon = document.getElementById('toast-icon');
  const text = document.getElementById('toast-message');

  text.textContent = message;
  icon.textContent = isError ? '✕' : '✓';
  inner.className = `flex items-start gap-3 rounded-xl border px-4 py-3 shadow-card ${
    isError ? 'border-red-500/30 bg-red-950/90' : 'border-emerald-500/30 bg-vault-850'
  }`;
  icon.className = `mt-0.5 text-lg ${isError ? 'text-red-400' : 'text-emerald-400'}`;

  toast.classList.remove('hidden');
  requestAnimationFrame(() => {
    toast.classList.remove('translate-y-2', 'opacity-0');
    toast.classList.add('translate-y-0', 'opacity-100');
  });

  setTimeout(() => {
    toast.classList.add('translate-y-2', 'opacity-0');
    setTimeout(() => toast.classList.add('hidden'), 300);
  }, 4000);
};

const showConfirm = (title, message) => new Promise((resolve) => {
  const modal = document.getElementById('confirm-modal');
  document.getElementById('confirm-title').textContent = title;
  document.getElementById('confirm-message').textContent = message;
  modal.classList.remove('hidden');
  modal.classList.add('flex');
  confirmResolver = resolve;
});

const handleConfirmOk = () => {
  document.getElementById('confirm-modal').classList.add('hidden');
  document.getElementById('confirm-modal').classList.remove('flex');
  if (confirmResolver) confirmResolver(true);
  confirmResolver = null;
};

const handleConfirmCancel = () => {
  document.getElementById('confirm-modal').classList.add('hidden');
  document.getElementById('confirm-modal').classList.remove('flex');
  if (confirmResolver) confirmResolver(false);
  confirmResolver = null;
};

const apiFetch = async (path, options = {}) => {
  const headers = { ...(options.headers || {}) };
  const token = getToken();
  if (token) headers.Authorization = `Bearer ${token}`;

  const response = await fetch(`${API_BASE}${path}`, { ...options, headers });
  const contentType = response.headers.get('content-type') || '';
  if (!response.ok) {
    let message = 'Ошибка запроса';
    if (contentType.includes('application/json')) {
      const data = await response.json();
      message = data.error || message;
    }
    if (message.includes('message larger than max')) {
      message = 'Файл слишком большой для загрузки (лимит 64 МБ)';
    }
    throw new Error(message);
  }
  if (contentType.includes('application/json')) return response.json();
  return response;
};

const formatBytes = (bytes) => {
  if (bytes < 1024) return `${bytes} Б`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} КБ`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} МБ`;
};

const formatDate = (timestamp) => new Date(timestamp * 1000).toLocaleString('ru-RU', {
  day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit',
});

const permissionLabel = (level) => {
  const map = {
    1: 'Чтение', 2: 'Редактирование', 3: 'Администратор',
    PERMISSION_LEVEL_READ: 'Чтение', PERMISSION_LEVEL_EDIT: 'Редактирование', PERMISSION_LEVEL_ADMIN: 'Администратор',
  };
  return map[level] || 'Чтение';
};

const fileIcon = () => `
  <svg class="h-5 w-5 shrink-0 text-accent" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.75">
    <path stroke-linecap="round" stroke-linejoin="round" d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z"/>
  </svg>`;

const emptyState = (text) => `
  <li class="flex flex-col items-center rounded-xl border border-dashed border-vault-600 bg-vault-950/40 px-4 py-8 text-center">
    <p class="text-sm text-slate-500">${escapeHtml(text)}</p>
  </li>`;

const updateAuthUI = () => {
  const user = getUser();
  const authSection = document.getElementById('auth-section');
  const appSection = document.getElementById('app-section');
  const authStatus = document.getElementById('auth-status');

  if (user && getToken()) {
    authSection.classList.add('hidden');
    appSection.classList.remove('hidden');
    authStatus.innerHTML = `
      <span class="inline-flex items-center gap-2 rounded-full border border-vault-600 bg-vault-850 px-3 py-1.5">
        <span class="flex h-6 w-6 items-center justify-center rounded-full bg-accent/20 text-xs font-bold text-accent">${escapeHtml(user.username.charAt(0).toUpperCase())}</span>
        <span class="text-slate-300">${escapeHtml(user.username)}</span>
      </span>`;
    return;
  }

  authSection.classList.remove('hidden');
  appSection.classList.add('hidden');
  authStatus.textContent = '';
};

const handleAuthTabClick = (event) => {
  const tab = event.currentTarget;
  const isLogin = tab.id === 'tab-login';

  document.querySelectorAll('.auth-tab').forEach((el) => {
    const active = el === tab;
    el.setAttribute('aria-selected', String(active));
    el.classList.toggle('text-white', active);
    el.classList.toggle('text-slate-400', !active);
    el.classList.toggle('border-accent', active);
    el.classList.toggle('bg-accent/5', active);
    el.classList.toggle('border-transparent', !active);
  });

  document.getElementById('panel-login').classList.toggle('hidden', !isLogin);
  document.getElementById('panel-register').classList.toggle('hidden', isLogin);
};

const handleAppTabClick = (event) => {
  const tab = event.currentTarget;
  const panelId = tab.dataset.panel;

  document.querySelectorAll('.app-tab').forEach((el) => {
    const active = el === tab;
    el.setAttribute('aria-selected', String(active));
    el.classList.toggle('text-white', active);
    el.classList.toggle('text-slate-400', !active);
    el.classList.toggle('bg-accent/20', active);
    el.classList.toggle('ring-1', active);
    el.classList.toggle('ring-accent/30', active);
  });

  document.querySelectorAll('.app-panel').forEach((panel) => {
    panel.classList.toggle('hidden', panel.id !== `panel-${panelId}`);
  });
};

const renderStats = (files, teams, logs) => {
  document.getElementById('stats-row').innerHTML = [
    { label: 'Файлов', value: files.length, color: 'text-accent' },
    { label: 'Команд', value: teams.length, color: 'text-purple-400' },
    { label: 'Событий', value: logs.length, color: 'text-emerald-400' },
  ].map((stat) => `
    <div class="rounded-xl border border-white/5 bg-vault-900/60 px-4 py-2.5">
      <p class="text-xs text-slate-500">${stat.label}</p>
      <p class="text-xl font-bold ${stat.color}">${stat.value}</p>
    </div>`).join('');
};

const renderFiles = (files) => {
  const list = document.getElementById('files-list');
  const search = document.getElementById('files-search').value.trim().toLowerCase();
  const filtered = search ? files.filter((f) => f.name.toLowerCase().includes(search)) : files;

  document.getElementById('files-count').textContent = String(files.length);
  list.innerHTML = '';

  if (!filtered.length) {
    list.innerHTML = emptyState(files.length ? 'Ничего не найдено' : 'Загрузите первый файл');
    return;
  }

  filtered.forEach((file) => {
    const isSelected = selectedFile?.id === file.id;
    const item = document.createElement('li');
    item.innerHTML = `
      <button type="button" data-action="select" data-id="${escapeHtml(file.id)}"
        class="group flex w-full items-center gap-3 rounded-xl border px-3 py-3 text-left transition ${
          isSelected
            ? 'border-accent/50 bg-accent/10 ring-1 ring-accent/20'
            : 'border-vault-700 bg-vault-950/50 hover:border-vault-600 hover:bg-vault-800/50'
        }"
        aria-label="Выбрать ${escapeHtml(file.name)}" tabindex="0">
        ${fileIcon()}
        <div class="min-w-0 flex-1">
          <p class="truncate font-medium text-white">${escapeHtml(file.name)}</p>
          <p class="text-xs text-slate-500">v${file.current_version} · ${formatBytes(file.size)}</p>
        </div>
        <svg class="h-4 w-4 shrink-0 text-slate-600 transition group-hover:text-accent ${isSelected ? 'text-accent' : ''}" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M9 5l7 7-7 7"/></svg>
      </button>`;
    list.appendChild(item);
  });
};

const updateFileDetail = () => {
  const empty = document.getElementById('file-detail-empty');
  const detail = document.getElementById('file-detail');
  const shareHint = document.getElementById('share-hint');
  const shareEmail = document.getElementById('share-email');
  const shareLevel = document.getElementById('share-level');
  const shareSubmit = document.querySelector('#share-form button[type="submit"]');
  const uploadFileId = document.getElementById('upload-file-id');

  if (!selectedFile) {
    empty.classList.remove('hidden');
    detail.classList.add('hidden');
    shareHint.textContent = 'Сначала выберите файл во вкладке «Файлы»';
    shareEmail.disabled = true;
    shareLevel.disabled = true;
    shareSubmit.disabled = true;
    uploadFileId.value = '';
    return;
  }

  empty.classList.add('hidden');
  detail.classList.remove('hidden');
  document.getElementById('selected-file-name').textContent = selectedFile.name;
  document.getElementById('selected-file-meta').textContent =
    `v${selectedFile.current_version} · ${formatBytes(selectedFile.size)} · ${selectedFile.id.slice(0, 8)}…`;

  shareHint.textContent = `Доступ к файлу «${selectedFile.name}»`;
  shareEmail.disabled = false;
  shareLevel.disabled = false;
  shareSubmit.disabled = false;
  uploadFileId.value = selectedFile.id;
};

const renderHistory = (versions) => {
  const list = document.getElementById('history-list');
  list.innerHTML = '';

  if (!versions.length) {
    list.innerHTML = emptyState('Нет версий');
    return;
  }

  versions.forEach((version, index) => {
    const isLatest = index === 0;
    const item = document.createElement('li');
    item.className = `relative pl-8 pb-6 ${index < versions.length - 1 ? 'timeline-line' : ''}`;
    item.innerHTML = `
      <span class="absolute left-0 top-1 flex h-6 w-6 items-center justify-center rounded-full ${
        isLatest ? 'bg-accent text-white ring-4 ring-accent/20' : 'bg-vault-700 text-slate-400'
      } text-xs font-bold">${version.version_number}</span>
      <div class="rounded-xl border border-vault-700 bg-vault-950/60 p-3">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <p class="font-medium text-white">Версия ${version.version_number}${isLatest ? ' <span class="text-xs font-normal text-accent">(текущая)</span>' : ''}</p>
            <p class="mt-0.5 text-xs text-slate-500">${escapeHtml(version.comment || 'Без комментария')}</p>
            <p class="mt-1 text-xs text-slate-600">${formatDate(version.created_at)}</p>
          </div>
          ${!isLatest ? `<button type="button" data-version="${version.version_number}" class="revert-btn rounded-lg bg-amber-600/20 px-3 py-1 text-xs font-medium text-amber-300 ring-1 ring-amber-600/30 transition hover:bg-amber-600/30" aria-label="Откатить к версии ${version.version_number}" tabindex="0">Откатить</button>` : ''}
        </div>
      </div>`;
    list.appendChild(item);
  });
};

const renderPermissions = (permissions) => {
  const list = document.getElementById('permissions-list');
  list.innerHTML = '';
  if (!permissions.length) {
    list.innerHTML = emptyState('Нет общего доступа');
    return;
  }
  permissions.forEach((perm) => {
    const item = document.createElement('li');
    item.className = 'flex items-center justify-between rounded-xl border border-vault-700 bg-vault-950/50 px-4 py-2.5';
    item.innerHTML = `
      <span class="font-medium text-slate-200">${escapeHtml(perm.username)}</span>
      <span class="rounded-full bg-vault-800 px-2.5 py-0.5 text-xs text-slate-400">${permissionLabel(perm.level)}</span>`;
    list.appendChild(item);
  });
};

const renderTeams = (teams) => {
  const list = document.getElementById('teams-list');
  list.innerHTML = '';
  if (!teams.length) {
    list.innerHTML = '<li class="sm:col-span-2 lg:col-span-3">' + emptyState('Создайте первую команду') + '</li>';
    return;
  }
  teams.forEach((team) => {
    const item = document.createElement('li');
    item.className = 'rounded-xl border border-vault-700 bg-vault-950/50 p-4 transition hover:border-purple-500/30';
    item.innerHTML = `
      <div class="flex items-center gap-3">
        <span class="flex h-9 w-9 items-center justify-center rounded-lg bg-purple-600/20 text-sm font-bold text-purple-300">${escapeHtml(team.name.charAt(0).toUpperCase())}</span>
        <div>
          <p class="font-medium text-white">${escapeHtml(team.name)}</p>
          <p class="text-xs text-slate-500">${formatDate(team.created_at)}</p>
        </div>
      </div>`;
    list.appendChild(item);
  });
};

const renderAudit = (logs) => {
  const list = document.getElementById('audit-list');
  list.innerHTML = '';
  if (!logs.length) {
    list.innerHTML = emptyState('Журнал пуст');
    return;
  }
  logs.forEach((log) => {
    const item = document.createElement('li');
    item.className = 'flex gap-3 rounded-xl border border-vault-700/50 bg-vault-950/40 px-4 py-3';
    item.innerHTML = `
      <span class="mt-0.5 text-slate-600" aria-hidden="true">●</span>
      <div class="min-w-0 flex-1">
        <p class="text-slate-200"><span class="font-medium text-white">${escapeHtml(log.username)}</span> — ${escapeHtml(log.details)}</p>
        <p class="mt-0.5 text-xs text-slate-600">${formatDate(log.created_at)}</p>
      </div>`;
    list.appendChild(item);
  });
};

const selectFile = async (fileId) => {
  selectedFile = cachedFiles.find((f) => f.id === fileId) || null;
  updateFileDetail();
  renderFiles(cachedFiles);
  if (selectedFile) {
    await Promise.all([loadHistory(fileId), loadPermissions(fileId)]);
  }
};

const loadFiles = async () => {
  const data = await apiFetch('/files');
  cachedFiles = data.files || [];
  renderFiles(cachedFiles);
  if (selectedFile) {
    selectedFile = cachedFiles.find((f) => f.id === selectedFile.id) || null;
    updateFileDetail();
  }
};

const loadHistory = async (fileId) => {
  const data = await apiFetch(`/files/${fileId}/history`);
  renderHistory(data.versions || []);
};

const loadPermissions = async (fileId) => {
  const data = await apiFetch(`/files/${fileId}/permissions`);
  renderPermissions(data.permissions || []);
};

const loadTeams = async () => {
  const data = await apiFetch('/teams');
  return data.teams || [];
};

const loadAudit = async () => {
  const data = await apiFetch('/audit?limit=20');
  return data.logs || [];
};

const loadDashboard = async () => {
  setLoading(true);
  try {
    const [teams, logs] = await Promise.all([loadTeams(), loadAudit()]);
    await loadFiles();
    renderTeams(teams);
    renderAudit(logs);
    renderStats(cachedFiles, teams, logs);
    if (selectedFile) await loadHistory(selectedFile.id);
  } finally {
    setLoading(false);
  }
};

const handleRegisterSubmit = async (event) => {
  event.preventDefault();
  try {
    await apiFetch('/auth/register', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        email: document.getElementById('register-email').value.trim(),
        username: document.getElementById('register-username').value.trim(),
        password: document.getElementById('register-password').value,
      }),
    });
    showToast('Регистрация успешна. Войдите в аккаунт.');
    document.getElementById('login-email').value = document.getElementById('register-email').value.trim();
    document.getElementById('tab-login').click();
  } catch (error) {
    showToast(error.message, true);
  }
};

const handleLoginSubmit = async (event) => {
  event.preventDefault();
  try {
    const data = await apiFetch('/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        email: document.getElementById('login-email').value.trim(),
        password: document.getElementById('login-password').value,
      }),
    });
    setSession(data.token, { userId: data.user_id, username: data.username });
    updateAuthUI();
    await loadDashboard();
    showToast(`Добро пожаловать, ${data.username}!`);
  } catch (error) {
    showToast(error.message, true);
  }
};

const handleLogoutClick = () => {
  clearSession();
  selectedFile = null;
  cachedFiles = [];
  updateAuthUI();
  showToast('Вы вышли из системы');
};

const handleRefreshClick = async () => {
  await loadDashboard();
  showToast('Данные обновлены');
};

const handleUploadSubmit = async (event) => {
  event.preventDefault();
  const fileInput = document.getElementById('upload-file');
  const comment = document.getElementById('upload-comment').value.trim();
  const fileId = document.getElementById('upload-file-id').value.trim();
  const messageEl = document.getElementById('upload-message');

  if (!fileInput.files.length) {
    showToast('Выберите файл', true);
    return;
  }
  if (fileInput.files[0].size > MAX_UPLOAD_BYTES) {
    showToast('Файл слишком большой (максимум 64 МБ)', true);
    return;
  }

  const formData = new FormData();
  formData.append('file', fileInput.files[0]);
  formData.append('comment', comment);
  if (fileId) {
    formData.append('file_id', fileId);
    if (selectedFile) {
      formData.append('expected_version', String(selectedFile.current_version));
      const conflict = await apiFetch(`/files/${fileId}/conflict/detect`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ expected_version: selectedFile.current_version }),
      });
      if (conflict.has_conflict) {
        messageEl.textContent = conflict.message;
        showToast(conflict.message, true);
        return;
      }
    }
  }

  setLoading(true);
  try {
    const data = await apiFetch('/files', { method: 'POST', body: formData });
    messageEl.textContent = data.deduplicated
      ? 'Загружено (дубликат объединён по хешу)'
      : 'Файл успешно загружен';
    showToast('Файл загружен');
    fileInput.value = '';
    document.getElementById('drop-zone-label').textContent = 'Перетащите файл сюда или нажмите для выбора';
    document.getElementById('upload-comment').value = '';
    await loadDashboard();
  } catch (error) {
    showToast(error.message, true);
  } finally {
    setLoading(false);
  }
};

const handleShareSubmit = async (event) => {
  event.preventDefault();
  if (!selectedFile) {
    showToast('Выберите файл', true);
    return;
  }
  try {
    await apiFetch(`/files/${selectedFile.id}/permissions`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        email: document.getElementById('share-email').value.trim(),
        level: document.getElementById('share-level').value,
      }),
    });
    showToast('Доступ предоставлен');
    document.getElementById('share-email').value = '';
    await loadPermissions(selectedFile.id);
  } catch (error) {
    showToast(error.message, true);
  }
};

const handleTeamSubmit = async (event) => {
  event.preventDefault();
  const name = document.getElementById('team-name').value.trim();
  if (!name) return;
  try {
    await apiFetch('/teams', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name }),
    });
    document.getElementById('team-name').value = '';
    showToast('Команда создана');
    await loadDashboard();
  } catch (error) {
    showToast(error.message, true);
  }
};

const handleDownload = async (fileId, fileName) => {
  try {
    const response = await fetch(`${API_BASE}/files/${fileId}/download`, {
      headers: { Authorization: `Bearer ${getToken()}` },
    });
    if (!response.ok) throw new Error('Не удалось скачать файл');
    const blob = await response.blob();
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = fileName || 'download';
    link.click();
    URL.revokeObjectURL(url);
    showToast('Скачивание начато');
  } catch (error) {
    showToast(error.message, true);
  }
};

const handleDelete = async (fileId) => {
  const confirmed = await showConfirm('Удалить файл?', 'Это действие необратимо. Файл и все версии будут удалены.');
  if (!confirmed) return;
  try {
    await apiFetch(`/files/${fileId}`, { method: 'DELETE' });
    if (selectedFile?.id === fileId) selectedFile = null;
    showToast('Файл удалён');
    updateFileDetail();
    await loadDashboard();
  } catch (error) {
    showToast(error.message, true);
  }
};

const handleFilesListClick = async (event) => {
  const button = event.target.closest('button[data-action]');
  if (!button) return;
  await selectFile(button.dataset.id);
};

const handleHistoryClick = async (event) => {
  const button = event.target.closest('.revert-btn');
  if (!button || !selectedFile) return;
  const targetVersion = Number(button.dataset.version);
  const confirmed = await showConfirm(
    `Откатить к версии ${targetVersion}?`,
    'Будет создана новая версия на основе выбранной.',
  );
  if (!confirmed) return;
  try {
    await apiFetch(`/files/${selectedFile.id}/revert`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ target_version: targetVersion, comment: `Откат к v${targetVersion}` }),
    });
    showToast('Откат выполнен');
    await loadDashboard();
  } catch (error) {
    showToast(error.message, true);
  }
};

const handleDropZoneDragOver = (event) => {
  event.preventDefault();
  document.getElementById('drop-zone').classList.add('drop-zone-active');
};

const handleDropZoneDragLeave = () => {
  document.getElementById('drop-zone').classList.remove('drop-zone-active');
};

const handleDropZoneDrop = (event) => {
  event.preventDefault();
  document.getElementById('drop-zone').classList.remove('drop-zone-active');
  const input = document.getElementById('upload-file');
  if (!event.dataTransfer.files.length) return;
  const file = event.dataTransfer.files[0];
  if (file.size > MAX_UPLOAD_BYTES) {
    showToast('Файл слишком большой (максимум 64 МБ)', true);
    return;
  }
  input.files = event.dataTransfer.files;
  document.getElementById('drop-zone-label').textContent = `${file.name} (${formatBytes(file.size)})`;
};

const handleFileInputChange = (event) => {
  if (!event.target.files.length) return;
  const file = event.target.files[0];
  if (file.size > MAX_UPLOAD_BYTES) {
    showToast('Файл слишком большой (максимум 64 МБ)', true);
    event.target.value = '';
    document.getElementById('drop-zone-label').textContent = 'Перетащите файл сюда или нажмите для выбора';
    return;
  }
  document.getElementById('drop-zone-label').textContent = `${file.name} (${formatBytes(file.size)})`;
};

const handleFilesSearchInput = () => renderFiles(cachedFiles);

const handleKeyDown = (event, callback) => {
  if (event.key === 'Enter' || event.key === ' ') {
    event.preventDefault();
    callback(event);
  }
};

document.getElementById('tab-login').addEventListener('click', handleAuthTabClick);
document.getElementById('tab-register').addEventListener('click', handleAuthTabClick);
document.querySelectorAll('.app-tab').forEach((tab) => tab.addEventListener('click', handleAppTabClick));

document.getElementById('register-form').addEventListener('submit', handleRegisterSubmit);
document.getElementById('login-form').addEventListener('submit', handleLoginSubmit);
document.getElementById('upload-form').addEventListener('submit', handleUploadSubmit);
document.getElementById('share-form').addEventListener('submit', handleShareSubmit);
document.getElementById('team-form').addEventListener('submit', handleTeamSubmit);
document.getElementById('files-list').addEventListener('click', handleFilesListClick);
document.getElementById('history-list').addEventListener('click', handleHistoryClick);
document.getElementById('files-search').addEventListener('input', handleFilesSearchInput);

document.getElementById('logout-btn').addEventListener('click', handleLogoutClick);
document.getElementById('logout-btn').addEventListener('keydown', (e) => handleKeyDown(e, handleLogoutClick));
document.getElementById('refresh-btn').addEventListener('click', handleRefreshClick);
document.getElementById('refresh-btn').addEventListener('keydown', (e) => handleKeyDown(e, handleRefreshClick));

document.getElementById('detail-download-btn').addEventListener('click', () => {
  if (selectedFile) handleDownload(selectedFile.id, selectedFile.name);
});
document.getElementById('detail-delete-btn').addEventListener('click', () => {
  if (selectedFile) handleDelete(selectedFile.id);
});

document.getElementById('confirm-ok').addEventListener('click', handleConfirmOk);
document.getElementById('confirm-cancel').addEventListener('click', handleConfirmCancel);

const dropZone = document.getElementById('drop-zone');
dropZone.addEventListener('dragover', handleDropZoneDragOver);
dropZone.addEventListener('dragleave', handleDropZoneDragLeave);
dropZone.addEventListener('drop', handleDropZoneDrop);
document.getElementById('upload-file').addEventListener('change', handleFileInputChange);

updateAuthUI();
if (getToken()) {
  loadDashboard().catch((error) => showToast(error.message, true));
}
