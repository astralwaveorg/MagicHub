const $ = (selector) => document.querySelector(selector);
const configs = [
  { id: 'router', name: '家庭路由器', sub: 'OpenWrt · OpenClash · Mihomo（纯节点）', type: '路由器', nodes: 3, tag: '家庭网络' },
  { id: 'apple', name: '随身 Apple', sub: 'Stash · iPhone / iPad / Mac', type: '移动', nodes: 3, tag: '随身设备' },
  { id: 'windows', name: 'Windows', sub: 'Clash Verge Rev · 桌面客户端', type: '桌面', nodes: 3, tag: '桌面设备' },
  { id: 'android', name: 'Android', sub: 'FlClash · 移动客户端', type: '移动', nodes: 3, compact: true },
  { id: 'linux', name: 'Linux', sub: '本地端口 · 127.0.0.1:7890（示例）', type: '桌面', nodes: 3, compact: true },
];
const nodes = [
  { id: 'hk01', name: '香港 · 01', region: '香港', status: '证据完整', latency: 42, protocol: 'Trojan', ip: '192.0.2.21', check: '2026-11-29 14:32', business: '代码托管可达', basis: '实测', candidate: true },
  { id: 'jp01', name: '东京 · 01', region: '日本', status: '证据完整', latency: 78, protocol: 'VLESS', ip: '192.0.2.42', check: '2026-11-29 14:31', business: '文档站可达', basis: '复用', candidate: true },
  { id: 'sg01', name: '新加坡 · 01', region: '新加坡', status: '待复检', latency: 96, protocol: 'Trojan', ip: '192.0.2.63', check: '2026-11-28 09:12', business: '业务可达性未知', basis: '未知', candidate: false },
  { id: 'us01', name: '洛杉矶 · 01', region: '美国', status: '证据完整', latency: 168, protocol: 'VLESS', ip: '192.0.2.84', check: '2026-11-29 14:30', business: '软件包站可达', basis: '实测', candidate: true },
];
const icons = {
  router: '<path d="M3 14h18v6H3zM6 14V8m12 6V8"/><path d="M8 17h1m4 0h3"/>',
  apple: '<rect x="6.5" y="2" width="11" height="20" rx="3"/><path d="M10 5h4m-3 14h2"/>',
  windows: '<rect x="2.5" y="4" width="19" height="13" rx="2"/><path d="M12 17v3m-5 1h10"/>',
  copy: '<rect x="8" y="8" width="12" height="13" rx="2"/><path d="M15 5V4a1 1 0 0 0-1-1H5a2 2 0 0 0-2 2v9a1 1 0 0 0 1 1h1"/>',
  configs: '<rect x="4" y="4" width="16" height="16" rx="5"/><path d="M8 9h8M8 13h5M8 17h3"/>',
  nodes: '<circle cx="6" cy="7" r="2"/><circle cx="18" cy="7" r="2"/><circle cx="12" cy="18" r="2"/><path d="m7 9 4 7m6-7-4 7M8 7h8"/>',
  policies: '<path d="M5 4v7a3 3 0 0 0 3 3h10M5 10h10a3 3 0 0 0 3-3V4M18 14v6M15 17l3 3 3-3"/>',
};
function icon(name) {
  return `<svg class="line-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${icons[name]}</svg>`;
}
let view = 'configs';
let filter = '全部';
let query = '';
let nodeFilter = '全部';
let protocolFilter = '全部';
const headings = {
  configs: ['配置中心', '选择设备配置，复制示例地址。'],
  nodes: ['节点资产', '按协议与检测证据查找节点，核对业务可达性。'],
  policies: ['分组策略', '按匹配顺序查看业务去向与节点候选依据。'],
};
const chip = (value, current, attr) => `<button class="chip ${current === value ? 'selected' : ''}" ${attr}="${value}" aria-pressed="${current === value}">${value}</button>`;
function render() {
  document.title = 'MagicHub · ' + headings[view][0];
  $('#page-title').textContent = headings[view][0];
  $('#page-desc').textContent = headings[view][1];
  document.querySelectorAll('nav [data-view]').forEach((button) => {
    const active = button.dataset.view === view;
    button.classList.toggle('active', active);
    if (active) button.setAttribute('aria-current', 'page');
    else button.removeAttribute('aria-current');
  });
  if (view === 'configs') renderConfigs();
  if (view === 'nodes') renderNodes();
  if (view === 'policies') renderPolicies();
}
function configCard(config) {
  return `<article class="card ${config.id === 'router' ? 'featured' : ''}">
    <div class="card-top"><span class="icon-box">${icon(config.id)}</span><span class="badge">${config.tag}</span></div>
    <h3>${config.name}</h3><p>${config.sub}</p>
    <div class="meta"><span><strong>${config.nodes}</strong>示例节点</span><span><strong>01</strong>示例版本</span></div>
    <button class="button" data-copy="${config.id}">复制配置地址 ${icon('copy')}</button>
  </article>`;
}
function renderConfigs() {
  const list = configs.filter((config) => filter === '全部' || config.type === filter);
  $('#view').innerHTML = `<div class="section-bar"><h2>设备配置 <small>${list.length} 个示例</small></h2>
    <div class="filters" aria-label="配置筛选">${['全部', '路由器', '桌面', '移动'].map((value) => chip(value, filter, 'data-config-filter')).join('')}</div></div>
    <div class="cards">${list.filter((config) => !config.compact).map(configCard).join('')}</div>
    <div class="compact-configs">${list.filter((config) => config.compact).map((config) => `<article class="compact-config"><div><strong>${config.name}</strong><p>${config.sub}</p></div><button class="button secondary" data-copy="${config.id}">复制地址</button></article>`).join('')}</div>
    <section class="overview-nodes"><div class="section-bar"><h2>节点速览 <small>4 条资产 · 示例基准 11 月 29 日</small></h2><button class="text-link" data-view="nodes">筛选全部节点 →</button></div>
      <div class="panel">${nodeRows(nodes)}</div></section>`;
}
function nodeRows(list) {
  return list.length ? list.map((node) => `<article class="node-row">
    <div><strong>${node.name}</strong><small>${node.protocol} · ${node.id.toUpperCase()}</small></div>
    <div class="node-status">${node.business}<small>${node.basis} · ${node.check}</small></div>
    <span class="node-region">${node.candidate ? (node.basis === '复用' ? '复用候选' : '实测候选') : '不参与兜底'}</span>
    <div class="node-latency"><span class="latency">${node.latency}</span> ms<small>单次探测</small></div>
    <button class="button secondary" data-evidence="${node.id}">查看证据</button></article>`).join('') : '<p class="empty">没有匹配节点。试试其他名称或清除筛选。</p>';
}
function matchingNodes() {
  return nodes.filter((node) => (nodeFilter === '全部' || node.status === nodeFilter)
    && (protocolFilter === '全部' || node.protocol === protocolFilter)
    && `${node.name} ${node.protocol} ${node.region}`.toLowerCase().includes(query.toLowerCase()));
}
function updateNodeResults() {
  const list = matchingNodes();
  $('#node-results').innerHTML = nodeRows(list);
  $('#node-count').textContent = `${list.length} / 4 个示例`;
}
function renderNodes() {
  $('#view').innerHTML = `<div class="section-bar"><h2>节点目录 <small id="node-count"></small></h2><span class="quiet">业务结论均为示例，不代表实时状态</span></div>
    <div class="search"><input id="node-search" type="search" aria-label="搜索节点名称、地区或协议" placeholder="搜索地区、节点或协议…">
    <label class="protocol-label">协议 <select id="protocol-filter">${['全部', 'Trojan', 'VLESS'].map((value) => `<option ${value === protocolFilter ? 'selected' : ''}>${value}</option>`).join('')}</select></label>
    <div class="filters">${['全部', '证据完整', '待复检'].map((value) => chip(value, nodeFilter, 'data-node-filter')).join('')}</div></div>
    <section class="panel" id="node-results" aria-label="节点列表"></section>
    <p class="policy-note">示例检测：HTTPS 单次请求 · 5 秒超时。业务可达不代表解锁或吞吐量；未知节点不参与兜底候选。</p>`;
  $('#node-search').value = query;
  updateNodeResults();
}
const policies = [
  { name: '家庭局域网', desc: '仅此家庭网段保持直连；其他私有地址不在本规则范围内。', route: 'DIRECT / 直连', rule: 'IP-CIDR · 192.168.50.0/24' },
  { name: '开发与协作', desc: '代码托管、软件包与开发文档。', route: '开发协作 → 东京 · 01', rule: 'DOMAIN-SUFFIX · code.example.invalid' },
  { name: '影音与流媒体', desc: '按地区策略分配；业务可达性和解锁状态均需独立检测。', route: '影音出口 → 香港 · 01', rule: 'DOMAIN-SUFFIX · media.example.invalid' },
  { name: '日常浏览', desc: '已收录的外部网站使用日常连接组。', route: '日常出口 → 香港 · 01', rule: 'DOMAIN-SUFFIX · web.example.invalid' },
  { name: '最终去向', desc: '仅从证据满足要求的候选中选择；新加坡 · 01 状态未知，已排除。', route: '日常出口 → 香港 · 01', rule: 'MATCH · 最终策略' },
];
let groupTab = '业务策略';
const groups = [
  {name:'日常候选', test:'基础可达且有近期业务证据；允许复用', members:'香港 · 01、东京 · 01、洛杉矶 · 01', why:'新加坡 · 01 缺少有效业务证据，因此不参与本组。'},
  {name:'实测候选', test:'只接受本节点实测', members:'香港 · 01、洛杉矶 · 01', why:'东京 · 01 的文档站证据来自复用；严格组不收录。'},
  {name:'日本文档', test:'地区为日本，有效文档站证据；允许复用', members:'东京 · 01', why:'地区与服务证据须同时满足。'},
];
const strategies = [
  {name:'日常出口', mode:'故障转移', path:'日常候选 → 无候选时拒绝', why:'优先保留当前出口；失联后才按候选顺序切换。'},
  {name:'开发协作', mode:'手动优先', path:'日本文档 → 实测候选', why:'首选文档线路，允许切到已验证的普通开发出口。'},
  {name:'影音出口', mode:'地区固定', path:'实测候选 → 香港地区', why:'示例只限制出口地区，没有播放测试，不能声称已解锁。'},
];
function renderPolicies() {
  let section;
  if (groupTab === '节点分组') {
    section = groups.map(g => `<article class="policy"><span class="policy-index">${icon('nodes')}</span><div><h3>${g.name}</h3><p>${g.test}</p><small>${g.why}</small></div><span class="route">${g.members}</span></article>`).join('');
  } else if (groupTab === '业务策略') {
    section = strategies.map(g => `<article class="policy"><span class="policy-index">${icon('policies')}</span><div><h3>${g.name} <small>${g.mode}</small></h3><p>${g.why}</p></div><span class="route">${g.path}</span></article>`).join('');
  } else {
    section = policies.map((policy,index) => `<article class="policy"><span class="policy-index">${String(index+1).padStart(2,'0')}</span><div><h3>${policy.name}</h3><p>${policy.desc}</p><button class="text-link" data-rule="${index}">查看匹配依据</button></div><span class="route">${policy.route}</span></article>`).join('');
  }
  $('#view').innerHTML = `<div class="section-bar"><h2>${groupTab}</h2><div class="filters" aria-label="分组视图">${['节点分组','业务策略','分流规则'].map(v=>chip(v,groupTab,'data-group-tab')).join('')}</div></div><section class="panel">${section}</section><p class="policy-note">节点组决定谁能入组，策略决定怎么选，规则决定哪些流量交给它。</p>`;
}
function toast(message) {
  $('#toast').textContent = message;
  $('#toast').classList.add('visible');
  clearTimeout(window.toastTimer);
  window.toastTimer = setTimeout(() => $('#toast').classList.remove('visible'), 3500);
}
function detail(title, content) {
  $('#detail-title').textContent = title;
  $('#detail-body').innerHTML = content;
  $('#detail').showModal();
}
function navigate(next, focus = true) {
  if (!headings[next]) next = 'configs';
  view = next;
  render();
  if (focus) $('#main').focus();
}
window.addEventListener('hashchange', () => { if (location.hash !== '#main') navigate(location.hash.slice(1)); });
document.addEventListener('click', async (event) => {
  const button = event.target.closest('button');
  if (!button) return;
  if (button.dataset.view) {
    if (location.hash === `#${button.dataset.view}`) navigate(button.dataset.view);
    else location.hash = button.dataset.view;
  }
  if (button.dataset.groupTab) {
    groupTab = button.dataset.groupTab;
    renderPolicies();
    document.querySelector('[data-group-tab].selected')?.focus();
  }
  if (button.dataset.configFilter) {
    filter = button.dataset.configFilter;
    renderConfigs();
    document.querySelector(`[data-config-filter="${filter}"]`).focus();
  }
  if (button.dataset.nodeFilter) {
    nodeFilter = button.dataset.nodeFilter;
    document.querySelectorAll('[data-node-filter]').forEach((item) => {
      item.classList.toggle('selected', item.dataset.nodeFilter === nodeFilter);
      item.setAttribute('aria-pressed', item.dataset.nodeFilter === nodeFilter);
    });
    updateNodeResults();
  }
  if (button.dataset.copy) {
    const address = `https://example.invalid/subscriptions/demo/${button.dataset.copy}`;
    try {
      await navigator.clipboard.writeText(address);
      toast('已复制示例地址；此地址不可用于连接。');
    } catch {
      detail('示例配置地址', `<p>浏览器未授予剪贴板权限，可选择完整地址手动复制。</p><input class="copy-input" aria-label="示例配置地址" readonly value="${address}">`);
      $('#detail input').select();
    }
  }
  if (button.dataset.evidence) {
    const node = nodes.find((item) => item.id === button.dataset.evidence);
    detail(`${node.name} · 节点证据`, `<p>以下均为示例记录，不是实时网络测量。</p><dl>
      <dt>业务验证</dt><dd>${node.business} · ${node.basis}</dd>
      <dt>证据来源</dt><dd>${node.basis === '复用' ? '复用同一出口的既有文档站检测，未对本节点重复实测。' : node.basis === '未知' ? '暂无有效业务验证，不能作为兜底候选。' : '示例单次 HTTP 业务请求返回预期响应。'}</dd>
      <dt>检测时间</dt><dd>${node.check}（UTC+8）</dd>
      <dt>示例出口</dt><dd>${node.ip}（文档保留地址）</dd>
      <dt>目标与延迟</dt><dd>https://probe.example.invalid · ${node.latency} ms · 5 秒超时</dd>
      <dt>兜底资格</dt><dd>${node.candidate ? '示例证据满足候选条件' : '未知，已排除'}</dd>
      <dt>限制</dt><dd>业务可达性按目标判断，不代表流媒体解锁；未测量吞吐量或丢包。</dd></dl>`);
  }
  if (button.dataset.rule !== undefined) {
    const index = Number(button.dataset.rule);
    const policy = policies[index];
    detail(policy.name, `<dl><dt>匹配依据</dt><dd>${policy.rule}</dd><dt>匹配顺序</dt><dd>第 ${index + 1} 条，首次命中后结束匹配。</dd><dt>去向</dt><dd>${policy.route}</dd></dl><p>${policy.desc}</p>`);
  }
});
// Keep the search input mounted: only result rows change during Chinese composition.
document.addEventListener('input', (event) => {
  if (event.target.id === 'node-search') {
    query = event.target.value;
    if (!event.isComposing) updateNodeResults();
  }
});
document.addEventListener('compositionend', (event) => {
  if (event.target.id === 'node-search') {
    query = event.target.value;
    updateNodeResults();
  }
});
document.addEventListener('change', (event) => {
  if (event.target.id === 'protocol-filter') {
    protocolFilter = event.target.value;
    updateNodeResults();
  }
});
const media = matchMedia('(prefers-color-scheme: dark)');
let theme = 'system';
try { theme = localStorage.getItem('magichub-theme') || 'system'; } catch {}
if (!['light', 'dark', 'system'].includes(theme)) theme = 'system';
$('#theme').value = theme;
function applyTheme() {
  document.documentElement.dataset.theme = theme === 'system' ? (media.matches ? 'dark' : 'light') : theme;
}
$('#theme').addEventListener('change', (event) => {
  theme = event.target.value;
  try { localStorage.setItem('magichub-theme', theme); } catch {}
  applyTheme();
});
media.addEventListener('change', applyTheme);
applyTheme();
document.querySelectorAll('nav [data-view]').forEach((button) => {
  button.insertAdjacentHTML('afterbegin', icon(button.dataset.view));
});
navigate(location.hash.slice(1), false);
