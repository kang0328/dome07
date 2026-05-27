const API = '/api/events';

let currentEvent = null;
let currentCode = null;
let pollTimer = null;

function showToast(msg, duration = 2000) {
  const toast = document.getElementById('toast');
  toast.textContent = msg;
  toast.classList.add('show');
  setTimeout(() => toast.classList.remove('show'), duration);
}

function getCodeFromUrl() {
  const hash = window.location.hash.slice(1);
  if (hash.startsWith('e=')) {
    return hash.slice(2);
  }
  return null;
}

async function createEvent() {
  const nameInput = document.getElementById('event-name');
  const name = nameInput.value.trim();
  if (!name) {
    showToast('请输入活动名称');
    return;
  }

  try {
    const res = await fetch(API, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name })
    });
    const data = await res.json();
    if (res.ok) {
      window.location.hash = `e=${data.code}`;
      loadEvent(data.code);
    } else {
      showToast(data.error || '创建失败');
    }
  } catch (e) {
    showToast('网络错误');
  }
}

async function loadEvent(code) {
  currentCode = code;
  try {
    const res = await fetch(`${API}/${code}`);
    if (!res.ok) {
      showToast('活动不存在或已删除');
      return;
    }
    currentEvent = await res.json();
    renderJoinView();
    startPolling();
  } catch (e) {
    showToast('加载失败');
  }
}

function renderJoinView() {
  document.getElementById('create-view').style.display = 'none';
  document.getElementById('join-view').style.display = 'block';
  document.getElementById('event-title').textContent = currentEvent.name;

  const shareUrl = `${window.location.origin}/#e=${currentEvent.code}`;
  document.getElementById('share-url').value = shareUrl;

  renderParticipants();

  if (currentEvent.grouped) {
    renderGroupResults();
  }
}

function renderParticipants() {
  const list = document.getElementById('participants-list');
  const participants = currentEvent.participants || [];
  if (participants.length === 0) {
    list.innerHTML = '<p style="color:#95a5a6;font-size:0.9rem;">暂无参与者，快喊大家加入吧！</p>';
    return;
  }
  list.innerHTML = participants
    .map(p => `<span class="participant-tag">${escapeHtml(p.name)}</span>`)
    .join('');
}

function renderGroupResults() {
  document.getElementById('results-card').style.display = 'block';
  document.getElementById('group-setup-card').style.display = 'none';

  const results = document.getElementById('group-results');
  const grouped = {};
  (currentEvent.participants || []).forEach(p => {
    if (p.group_id >= 0) {
      if (!grouped[p.group_id]) grouped[p.group_id] = [];
      grouped[p.group_id].push(p);
    }
  });

  const keys = Object.keys(grouped).sort((a, b) => a - b);
  if (keys.length === 0) {
    results.innerHTML = '<p style="color:#95a5a6;">暂无分组结果</p>';
    return;
  }

  results.innerHTML = keys.map(k => {
    const members = grouped[k];
    return `
      <div class="group-block">
        <div class="group-label">第 ${parseInt(k) + 1} 队（${members.length}人）</div>
        <div class="members">
          ${members.map(m => `<span class="member">${escapeHtml(m.name)}</span>`).join('')}
        </div>
      </div>
    `;
  }).join('');
}

async function joinEvent() {
  const nameInput = document.getElementById('participant-name');
  const name = nameInput.value.trim();
  if (!name) {
    showToast('请输入你的名字');
    return;
  }

  try {
    const res = await fetch(`${API}/${currentCode}/participants`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name })
    });
    if (res.ok) {
      nameInput.disabled = true;
      document.getElementById('join-btn').disabled = true;
      document.getElementById('joined-status').style.display = 'block';
      showToast('加入成功！');
      loadEvent(currentCode);
    } else {
      const data = await res.json().catch(() => ({}));
      showToast(data.error || '加入失败');
    }
  } catch (e) {
    showToast('网络错误');
  }
}

async function doGroup() {
  const count = parseInt(document.getElementById('group-count').value);
  if (!count || count < 2) {
    showToast('请输入有效的分组数量（至少2队）');
    return;
  }

  try {
    const res = await fetch(`${API}/${currentCode}/groups`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ group_count: count })
    });
    if (res.ok) {
      showToast('分组完成！');
      loadEvent(currentCode);
    } else {
      const data = await res.json().catch(() => ({}));
      showToast(data.error || '分组失败');
    }
  } catch (e) {
    showToast('网络错误');
  }
}

async function doRegroup() {
  try {
    const res = await fetch(`${API}/${currentCode}/regroup`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: '{}'
    });
    if (res.ok) {
      showToast('重新分组完成！');
      loadEvent(currentCode);
    } else {
      const data = await res.json().catch(() => ({}));
      showToast(data.error || '重新分组失败');
    }
  } catch (e) {
    showToast('网络错误');
  }
}

function copyShareUrl() {
  const input = document.getElementById('share-url');
  input.select();
  document.execCommand('copy');
  showToast('链接已复制！');
}

function escapeHtml(str) {
  const div = document.createElement('div');
  div.textContent = str;
  return div.innerHTML;
}

function startPolling() {
  if (pollTimer) clearInterval(pollTimer);
  pollTimer = setInterval(async () => {
    try {
      const res = await fetch(`${API}/${currentCode}`);
      if (res.ok) {
        const prev = currentEvent;
        currentEvent = await res.json();
        renderParticipants();
        if (currentEvent.grouped && (!prev || !prev.grouped || prev.group_count !== currentEvent.group_count)) {
          renderGroupResults();
        }
      }
    } catch (e) {}
  }, 3000);
}

document.getElementById('create-btn').addEventListener('click', createEvent);
document.getElementById('join-btn').addEventListener('click', joinEvent);
document.getElementById('group-btn').addEventListener('click', doGroup);
document.getElementById('regroup-btn').addEventListener('click', doRegroup);
document.getElementById('copy-btn').addEventListener('click', copyShareUrl);

document.getElementById('event-name').addEventListener('keypress', e => {
  if (e.key === 'Enter') createEvent();
});
document.getElementById('participant-name').addEventListener('keypress', e => {
  if (e.key === 'Enter') joinEvent();
});

const code = getCodeFromUrl();
if (code) {
  loadEvent(code);
}
