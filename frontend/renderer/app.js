let API_BASE = localStorage.getItem('apiBase') || 'http://localhost:9528';
const CATEGORIES = ['uncategorized', 'work', 'personal', 'code', 'private'];
const CATEGORY_NAMES = {
  'uncategorized': '未分类',
  'work': '工作',
  'personal': '个人',
  'code': '代码',
  'private': '隐私'
};

let clipboardHistory = [];
let peers = [];
let privacyRules = [];
let ws = null;
let currentCategory = 'all';
let searchQuery = '';
let currentConfig = null;
let editingRuleId = null;

function init() {
  setupTabs();
  setupEventListeners();
  loadConfig();
  loadHistory();
  loadPeers();
  loadPrivacyRules();
  loadPrivacyStats();
  connectWebSocket();
  setInterval(checkConnection, 5000);
}

function setupTabs() {
  const tabs = document.querySelectorAll('.tab');
  const tabContents = document.querySelectorAll('.tab-content');

  tabs.forEach(tab => {
    tab.addEventListener('click', () => {
      const tabName = tab.dataset.tab;

      tabs.forEach(t => t.classList.remove('active'));
      tabContents.forEach(c => c.classList.remove('active'));

      tab.classList.add('active');
      document.getElementById(`${tabName}Tab`).classList.add('active');

      if (tabName === 'peers') {
        loadPeers();
      } else if (tabName === 'settings') {
        loadConfig();
      } else if (tabName === 'privacy') {
        loadPrivacyRules();
        loadPrivacyStats();
      }
    });
  });
}

function setupEventListeners() {
  document.getElementById('refreshBtn').addEventListener('click', () => {
    loadHistory();
    loadPeers();
    loadPrivacyRules();
    loadPrivacyStats();
  });

  document.getElementById('hideBtn').addEventListener('click', () => {
    if (window.electronAPI) {
      window.electronAPI.hideWindow();
    }
  });

  document.getElementById('categoryFilter').addEventListener('change', (e) => {
    currentCategory = e.target.value;
    renderHistory();
  });

  document.getElementById('searchInput').addEventListener('input', (e) => {
    searchQuery = e.target.value.toLowerCase();
    renderHistory();
  });

  document.getElementById('saveSettings').addEventListener('click', saveSettings);
  document.getElementById('clearHistory').addEventListener('click', clearHistory);
  document.getElementById('applyPorts').addEventListener('click', applyPorts);
  
  document.getElementById('addRuleBtn').addEventListener('click', showRuleForm);
  document.getElementById('closeFormBtn').addEventListener('click', hideRuleForm);
  document.getElementById('cancelRuleBtn').addEventListener('click', hideRuleForm);
  document.getElementById('saveRuleBtn').addEventListener('click', saveRule);
  document.getElementById('clearPrivateBtn').addEventListener('click', clearPrivateContent);
}

async function loadConfig() {
  try {
    const response = await fetch(`${API_BASE}/api/config`);
    currentConfig = await response.json();
    
    document.getElementById('apiPortInput').value = currentConfig.apiPort || 9528;
    document.getElementById('syncPortInput').value = currentConfig.syncPort || 9527;
    document.getElementById('broadcastPortInput').value = currentConfig.broadcastPort || 9529;
    
    updatePortHint(currentConfig);
  } catch (error) {
    console.error('加载配置失败:', error);
  }
}

function updatePortHint(config) {
  const hint = document.getElementById('portHint');
  if (config) {
    hint.innerHTML = `当前配置: API=${config.apiPort}, 同步=${config.syncPort}, 广播=${config.broadcastPort}`;
    hint.className = 'port-hint';
  }
}

async function applyPorts() {
  const apiPort = parseInt(document.getElementById('apiPortInput').value);
  const syncPort = parseInt(document.getElementById('syncPortInput').value);
  const broadcastPort = parseInt(document.getElementById('broadcastPortInput').value);

  if (!validatePorts(apiPort, syncPort, broadcastPort)) {
    return;
  }

  const btn = document.getElementById('applyPorts');
  btn.disabled = true;
  btn.textContent = '应用中...';

  try {
    const response = await fetch(`${API_BASE}/api/config/ports`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        apiPort: apiPort,
        syncPort: syncPort,
        broadcastPort: broadcastPort
      })
    });

    if (!response.ok) {
      throw new Error('端口更新失败');
    }

    showToast('端口配置已应用，服务正在重启...');

    setTimeout(() => {
      if (apiPort !== currentConfig.apiPort) {
        API_BASE = `http://localhost:${apiPort}`;
        localStorage.setItem('apiBase', API_BASE);
      }
      
      reconnectToService();
    }, 2000);

  } catch (error) {
    console.error('应用端口配置失败:', error);
    showToast('端口配置应用失败: ' + error.message, true);
  } finally {
    btn.disabled = false;
    btn.textContent = '应用端口配置';
  }
}

function validatePorts(apiPort, syncPort, broadcastPort) {
  const hint = document.getElementById('portHint');
  
  if (apiPort < 1 || apiPort > 65535 || 
      syncPort < 1 || syncPort > 65535 || 
      broadcastPort < 1 || broadcastPort > 65535) {
    hint.textContent = '端口号必须在 1-65535 之间';
    hint.className = 'port-hint error';
    return false;
  }

  if (apiPort === syncPort || apiPort === broadcastPort || syncPort === broadcastPort) {
    hint.textContent = '三个端口必须互不相同';
    hint.className = 'port-hint error';
    return false;
  }

  return true;
}

function reconnectToService() {
  if (ws) {
    ws.close();
    ws = null;
  }
  
  updateStatus(false);
  setTimeout(() => {
    connectWebSocket();
    loadConfig();
    loadHistory();
    loadPrivacyRules();
    loadPrivacyStats();
  }, 1000);
}

async function loadHistory() {
  try {
    const response = await fetch(`${API_BASE}/api/history`);
    clipboardHistory = await response.json();
    updateStatus(true);
    renderHistory();
  } catch (error) {
    updateStatus(false);
    showEmpty();
  }
}

async function loadPeers() {
  try {
    const response = await fetch(`${API_BASE}/api/peers`);
    peers = await response.json();
    renderPeers();
  } catch (error) {
    document.getElementById('peersList').innerHTML = '<div class="empty">无法获取设备列表</div>';
  }
}

async function loadPrivacyRules() {
  try {
    const response = await fetch(`${API_BASE}/api/privacy/rules`);
    privacyRules = await response.json();
    renderPrivacyRules();
  } catch (error) {
    document.getElementById('rulesList').innerHTML = '<div class="empty">无法加载隐私规则</div>';
  }
}

async function loadPrivacyStats() {
  try {
    const response = await fetch(`${API_BASE}/api/privacy/stats`);
    const stats = await response.json();
    document.getElementById('privateCount').textContent = stats.privateCount || 0;
    document.getElementById('totalRules').textContent = stats.totalRules || 0;
  } catch (error) {
    console.error('加载隐私统计失败:', error);
  }
}

function renderHistory() {
  const list = document.getElementById('clipboardList');

  let filtered = clipboardHistory;

  if (currentCategory !== 'all') {
    filtered = filtered.filter(item => item.category === currentCategory);
  }

  if (searchQuery) {
    filtered = filtered.filter(item =>
      item.text && item.text.toLowerCase().includes(searchQuery)
    );
  }

  if (filtered.length === 0) {
    list.innerHTML = '<div class="empty">暂无剪贴板内容</div>';
    return;
  }

  list.innerHTML = filtered.map(item => {
    const displayText = item.isPrivate ? escapeHtml(item.maskedText || item.text) : escapeHtml(item.text || '');
    const privateBadge = item.isPrivate ? '<span class="private-badge">🔒 隐私</span>' : '';
    const privateClass = item.isPrivate ? ' private-item' : '';
    
    return `
      <div class="clipboard-item ${item.source}${privateClass}" data-id="${item.id}">
        <div class="clipboard-text">${displayText}${privateBadge}</div>
        <div class="clipboard-meta">
          <span class="clipboard-category">${CATEGORY_NAMES[item.category] || item.category}</span>
          <span>${formatTime(item.timestamp)}</span>
        </div>
        <div class="clipboard-actions">
          ${!item.isPrivate ? `<button class="action-btn" onclick="copyToClipboard('${item.id}')">复制</button>` : ''}
          <button class="action-btn" onclick="showCategoryMenu(event, '${item.id}')">分类</button>
          <button class="action-btn" onclick="deleteItem('${item.id}')">删除</button>
        </div>
      </div>
    `;
  }).join('');
}

function renderPrivacyRules() {
  const list = document.getElementById('rulesList');

  if (privacyRules.length === 0) {
    list.innerHTML = '<div class="empty">暂无隐私规则</div>';
    return;
  }

  list.innerHTML = privacyRules.map(rule => `
    <div class="rule-item ${rule.enabled ? 'enabled' : 'disabled'}">
      <div class="rule-info">
        <div class="rule-name">${escapeHtml(rule.name)}</div>
        <div class="rule-pattern">${escapeHtml(rule.pattern)}</div>
        <div class="rule-desc">${escapeHtml(rule.description || '')}</div>
      </div>
      <div class="rule-actions">
        <label class="switch">
          <input type="checkbox" ${rule.enabled ? 'checked' : ''} onchange="toggleRule('${rule.id}', this.checked)">
          <span class="slider"></span>
        </label>
        ${!rule.builtIn ? `
          <button class="action-btn" onclick="editRule('${rule.id}')">编辑</button>
          <button class="action-btn delete" onclick="deleteRule('${rule.id}')">删除</button>
        ` : '<span class="built-in-badge">内置</span>'}
      </div>
    </div>
  `).join('');
}

function renderPeers() {
  const list = document.getElementById('peersList');

  if (peers.length === 0) {
    list.innerHTML = '<div class="empty">未发现其他设备</div>';
    return;
  }

  list.innerHTML = peers.map(peer => `
    <div class="peer-item">
      <div class="peer-icon">💻</div>
      <div class="peer-info">
        <div class="peer-name">${escapeHtml(peer.name)}</div>
        <div class="peer-ip">${peer.IP}:${peer.Port}</div>
      </div>
      <div class="peer-status"></div>
    </div>
  `).join('');
}

function showEmpty() {
  document.getElementById('clipboardList').innerHTML = '<div class="empty">无法连接到后端服务</div>';
}

function showRuleForm() {
  editingRuleId = null;
  document.getElementById('ruleForm').style.display = 'flex';
  document.getElementById('ruleNameInput').value = '';
  document.getElementById('rulePatternInput').value = '';
  document.getElementById('ruleDescInput').value = '';
  document.getElementById('ruleEnabledInput').checked = true;
  document.getElementById('ruleForm').querySelector('.form-header span').textContent = '添加隐私规则';
}

function hideRuleForm() {
  document.getElementById('ruleForm').style.display = 'none';
  editingRuleId = null;
}

function editRule(id) {
  const rule = privacyRules.find(r => r.id === id);
  if (!rule) return;

  editingRuleId = id;
  document.getElementById('ruleForm').style.display = 'flex';
  document.getElementById('ruleNameInput').value = rule.name;
  document.getElementById('rulePatternInput').value = rule.pattern;
  document.getElementById('ruleDescInput').value = rule.description || '';
  document.getElementById('ruleEnabledInput').checked = rule.enabled;
  document.getElementById('ruleForm').querySelector('.form-header span').textContent = '编辑隐私规则';
}

async function saveRule() {
  const name = document.getElementById('ruleNameInput').value.trim();
  const pattern = document.getElementById('rulePatternInput').value.trim();
  const description = document.getElementById('ruleDescInput').value.trim();
  const enabled = document.getElementById('ruleEnabledInput').checked;

  if (!name || !pattern) {
    showToast('请填写规则名称和正则表达式', true);
    return;
  }

  try {
    if (editingRuleId) {
      await fetch(`${API_BASE}/api/privacy/rules/${editingRuleId}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name, pattern, description, enabled })
      });
    } else {
      await fetch(`${API_BASE}/api/privacy/rules`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name, pattern, description, enabled })
      });
    }
    
    hideRuleForm();
    loadPrivacyRules();
    loadPrivacyStats();
    showToast(editingRuleId ? '规则已更新' : '规则已添加');
  } catch (error) {
    console.error('保存规则失败:', error);
    showToast('保存规则失败: ' + error.message, true);
  }
}

async function toggleRule(id, enabled) {
  try {
    await fetch(`${API_BASE}/api/privacy/rules/${id}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled })
    });
    loadPrivacyRules();
    loadPrivacyStats();
  } catch (error) {
    console.error('切换规则状态失败:', error);
    showToast('操作失败', true);
  }
}

async function deleteRule(id) {
  if (!confirm('确定要删除这个规则吗？')) return;

  try {
    await fetch(`${API_BASE}/api/privacy/rules/${id}`, {
      method: 'DELETE'
    });
    loadPrivacyRules();
    loadPrivacyStats();
    showToast('规则已删除');
  } catch (error) {
    console.error('删除规则失败:', error);
    showToast('删除失败', true);
  }
}

async function clearPrivateContent() {
  if (!confirm('确定要清空所有隐私内容吗？')) return;

  try {
    await fetch(`${API_BASE}/api/privacy/clear`, {
      method: 'POST'
    });
    loadHistory();
    loadPrivacyStats();
    showToast('隐私内容已清空');
  } catch (error) {
    console.error('清空隐私内容失败:', error);
    showToast('清空失败', true);
  }
}

async function copyToClipboard(id) {
  const item = clipboardHistory.find(i => i.id === id);
  if (item && item.text) {
    try {
      await navigator.clipboard.writeText(item.text);
      showToast('已复制到剪贴板');
    } catch (err) {
      console.error('复制失败:', err);
    }
  }
}

function showCategoryMenu(event, id) {
  event.stopPropagation();

  const existingMenu = document.querySelector('.category-menu');
  if (existingMenu) {
    existingMenu.remove();
  }

  const menu = document.createElement('div');
  menu.className = 'category-menu';
  menu.innerHTML = CATEGORIES.map(cat => `
    <button onclick="setCategory('${id}', '${cat}')">${CATEGORY_NAMES[cat]}</button>
  `).join('');

  const rect = event.target.getBoundingClientRect();
  menu.style.left = `${rect.left}px`;
  menu.style.top = `${rect.bottom + 5}px`;

  document.body.appendChild(menu);

  setTimeout(() => {
    document.addEventListener('click', closeCategoryMenu, { once: true });
  }, 0);
}

function closeCategoryMenu() {
  const menu = document.querySelector('.category-menu');
  if (menu) {
    menu.remove();
  }
}

async function setCategory(id, category) {
  try {
    await fetch(`${API_BASE}/api/category`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id, category })
    });
    const item = clipboardHistory.find(i => i.id === id);
    if (item) {
      item.category = category;
    }
    renderHistory();
    closeCategoryMenu();
  } catch (error) {
    console.error('更新分类失败:', error);
  }
}

async function deleteItem(id) {
  try {
    await fetch(`${API_BASE}/api/delete`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id })
    });
    clipboardHistory = clipboardHistory.filter(i => i.id !== id);
    renderHistory();
    loadPrivacyStats();
  } catch (error) {
    console.error('删除失败:', error);
  }
}

async function clearHistory() {
  if (confirm('确定要清空所有剪贴板历史吗？')) {
    try {
      await fetch(`${API_BASE}/api/clear`, { method: 'POST' });
      clipboardHistory = [];
      renderHistory();
      loadPrivacyStats();
      showToast('历史已清空');
    } catch (error) {
      console.error('清空失败:', error);
    }
  }
}

function saveSettings() {
  const apiBase = document.getElementById('apiBaseInput').value;
  const password = document.getElementById('passwordInput').value;

  localStorage.setItem('apiBase', apiBase);
  localStorage.setItem('password', password);
  showToast('设置已保存');
}

function connectWebSocket() {
  try {
    const wsUrl = API_BASE.replace('http://', 'ws://') + '/ws';
    ws = new WebSocket(wsUrl);

    ws.onopen = () => {
      updateStatus(true);
      console.log('WebSocket connected');
    };

    ws.onmessage = (event) => {
      const data = JSON.parse(event.data);
      if (data.type === 'new_clipboard') {
        const exists = clipboardHistory.find(i => i.id === data.content.id);
        if (!exists) {
          clipboardHistory.unshift(data.content);
          if (clipboardHistory.length > 100) {
            clipboardHistory.pop();
          }
          renderHistory();
          loadPrivacyStats();
        }
      }
    };

    ws.onclose = () => {
      updateStatus(false);
      setTimeout(connectWebSocket, 3000);
    };

    ws.onerror = () => {
      updateStatus(false);
    };
  } catch (error) {
    console.error('WebSocket connection failed:', error);
  }
}

async function checkConnection() {
  try {
    await fetch(`${API_BASE}/api/history`, { method: 'HEAD' });
    updateStatus(true);
  } catch {
    updateStatus(false);
  }
}

function updateStatus(connected) {
  const statusText = document.getElementById('statusText');
  const statusDot = document.getElementById('statusDot');

  if (connected) {
    statusText.textContent = '已连接';
    statusDot.classList.add('connected');
  } else {
    statusText.textContent = '未连接';
    statusDot.classList.remove('connected');
  }
}

function escapeHtml(text) {
  const div = document.createElement('div');
  div.textContent = text;
  return div.innerHTML;
}

function formatTime(timestamp) {
  const date = new Date(timestamp);
  const now = new Date();
  const diff = now - date;

  if (diff < 60000) return '刚刚';
  if (diff < 3600000) return `${Math.floor(diff / 60000)} 分钟前`;
  if (diff < 86400000) return `${Math.floor(diff / 3600000)} 小时前`;

  return date.toLocaleDateString('zh-CN', {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit'
  });
}

function showToast(message, isError = false) {
  const toast = document.createElement('div');
  toast.style.cssText = `
    position: fixed;
    bottom: 40px;
    left: 50%;
    transform: translateX(-50%);
    background: ${isError ? 'rgba(244, 67, 54, 0.9)' : 'rgba(79, 195, 247, 0.9)'};
    color: ${isError ? '#fff' : '#1a1a1a'};
    padding: 8px 16px;
    border-radius: 20px;
    font-size: 12px;
    z-index: 9999;
  `;
  toast.textContent = message;
  document.body.appendChild(toast);

  setTimeout(() => {
    toast.remove();
  }, 3000);
}

window.copyToClipboard = copyToClipboard;
window.showCategoryMenu = showCategoryMenu;
window.setCategory = setCategory;
window.deleteItem = deleteItem;
window.toggleRule = toggleRule;
window.editRule = editRule;
window.deleteRule = deleteRule;

document.addEventListener('DOMContentLoaded', init);
