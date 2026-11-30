<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import {
  DialogRoot, DialogPortal, DialogOverlay, DialogContent, DialogTitle, DialogDescription, DialogClose,
  TabsRoot, TabsList, TabsTrigger, TabsContent,
} from 'reka-ui'

type Preset = { ID: string; Name: string; Target: string; Help: string }
type Channel = { ID: string; Preset: string; Name: string; URL?: string; Ready: boolean; Revoked: boolean; Hold: boolean; Count?: number; Version?: string }
type Source = { ID: string; Name: string; Kind: string; Status: string; Count: number; Checked: string; RetryAt: string; Excluded?: Record<string, number> }
type ServiceEvidence = { Status: string; ReachableAt: string; ReachableUntil: string; QualifiedAt: string; QualifiedUntil: string }
type Point = { ID: string; Name: string; Asset: string }
type Node = { WireGuardReason: string; Points: { Point: string; Region: string; Reachable: boolean; At: string }[]; Reused?: { Source: string; At: string; Until: string }; ID: string; Source: string; Name: string; Protocol: string; Reason: string; StashReason: string; ObservedBy: string; Evidence: { Status: string; Checked: string; Until: string; ExitRegion: string; Service: ServiceEvidence } }
type Rule = { Kind: string; Value: string; Policy: string }
type Ruleset = { ID: string; Name: string; SHA256: string; License: string; Policy: string }
type Settings = { IntervalMinutes: number; Budget: number; GroupSource: string; GroupProtocol: string; ServiceProbe: boolean }
type Version = { ID: string; At: string; Digest: string; Revoked: boolean; Safe: boolean; Active: boolean }
type Info = { Sources: Source[] | null; Nodes: Node[] | null; Presets: Preset[]; Channels: Channel[] | null; Rules: Rule[] | null; Points: Point[]; RuleSets: Ruleset[]; Settings: Settings; Revision: string }
type Feed = { Page: number; Total: number; Events: { At: string; Action: string; Detail: string }[] }
type Inquiry = { Layer: string; Rule: string; Policy: string; Action: string; Candidates: number }
const origin = window.location.origin
const authenticated = ref(false), setup = ref(false), initial = ref(true), busy = ref(false)
const page = ref('configs'), password = ref(''), token = ref(''), message = ref(''), error = ref('')
const data = ref<Info>(), versionList = ref<Version[]>([]), versionChannel = ref<Channel>()
const feedback = computed(() => error.value || message.value)
const sources = computed(() => data.value?.Sources || []), nodes = computed(() => data.value?.Nodes || [])
const channels = computed(() => data.value?.Channels || [])
const sourceForm = ref({ Name:'', Kind:'subscription', Input:'' }), fileField = ref<HTMLInputElement>()
const changeInput = ref(''), changeId = ref('')
const pushSecret = ref(''), pushId = ref(''), agentSecret = ref('')
const pointForm = ref({Name:'',Asset:''}), pointSecret = ref<{URL:string;Token:string}>()
async function addPoint() {
  await run(async()=>{
    pointSecret.value=await api('/api/probe-points','POST',pointForm.value)
    pointForm.value={Name:'',Asset:''}
    await load()
  }, '已签发补充观测凭据')
}
async function exportTunnel(id:string){
  await run(async()=>{
    const response=await fetch('/api/nodes/'+id+'/wireguard')
    if(!response.ok){const err=await response.json();throw new Error(err.error || '无法下载隧道配置')}
    const href=URL.createObjectURL(await response.blob())
    const link=document.createElement('a');link.href=href;link.download='magichub-tunnel.conf';link.click()
    setTimeout(()=>URL.revokeObjectURL(href),1000)
  }, '已请求浏览器保存隧道配置，请查看下载记录')
}
const probeScope = ref(''), search = ref('')
const settings = ref<Settings>({ IntervalMinutes:60, Budget:20, GroupSource:'', GroupProtocol:'', ServiceProbe:false })
const draft = ref({ Preset:'openclash', Name:'', Group:'', Strategy:'fallback', Display:'original', Entry:'', Exit:'' })
const copy = ref(''), copyOpen = ref(false), copyField = ref<HTMLInputElement>()
const versionOpen = ref(false), dangerOpen = ref(false)
const dangerTitle = ref(''), dangerText = ref('')
let dangerAction: () => Promise<void>
const rules = ref<Rule[]>([]), ruleTypes = ['DOMAIN','DOMAIN-SUFFIX','IP-CIDR','IP-CIDR6']
const policies = ['PROXY','REJECT','DIRECT','CHAIN','VERIFIED']
const ruleset = ref({ Name:'', URL:'', SHA256:'', License:'', Policy:'PROXY' })
const explainHost = ref(''), explainChannel = ref(''), hit = ref<Inquiry>()
const feed = ref<Feed>()
function validUntil(iso: string) { return new Date(iso).getTime() > Date.now() }
async function receipt(id:string, verified:boolean) {
  await api('/api/nodes/'+id+'/receipt','POST',{Verified:verified}); await load()
}
const kinds: Record<string, string> = { subscription:'机场订阅', manual:'手动节点或文件', vps:'自建 VPS 上报', wireguard:'WireGuard 专用接入' }
const theme = ref(localStorage.getItem('mh-theme') || 'system')
const visibleNodes = computed(() => {
  const query = search.value.trim().toLowerCase()
  return nodes.value.filter(n => (n.Name+' '+n.Protocol+' '+n.Evidence.ExitRegion).toLowerCase().includes(query))
})
function setTheme() {
  document.documentElement.dataset.theme = theme.value
  localStorage.setItem('mh-theme', theme.value)
}
function date(iso: string) {
  if (!iso || iso.startsWith('0001')) return '—'
  return new Date(iso).toLocaleString('zh-CN', {hour12:false})
}
function sourceName(id:string) { return sources.value.find(s=>s.ID===id)?.Name || '来源已移除' }
async function api<T>(path:string, method='GET', value?:unknown): Promise<T> {
  const r = await fetch(path,{method,headers:value === undefined ? {} : {'Content-Type':'application/json'},body:value === undefined ? undefined : JSON.stringify(value)})
  const parsed = await r.json().catch(()=>({ error:'服务未返回有效响应' }))
  if (!r.ok) {
    if (r.status===401) { authenticated.value=false; data.value=undefined; forgetSecrets() }
    throw new Error(parsed.error || `请求失败（HTTP ${r.status}）`)
  }
  return parsed as T
}
async function run(action:()=>Promise<void>, success='') {
  if (busy.value) return
  busy.value=true;error.value='';message.value=''
  try {
    await action()
    if (success) message.value=success
  } catch (e) {
    error.value=e instanceof Error ? e.message : '操作失败'
  } finally {busy.value=false}
}
async function load(reset=false) {
  data.value=await api<Info>('/api/dashboard')
  if (reset) {
    settings.value={...data.value.Settings}
    rules.value=(data.value.Rules || []).map(r=>({...r}))
  }
}
async function loadEvents(target=1) {feed.value=await api<Feed>('/api/events?page='+target)}
async function enter() {
  await run(async()=>{
    const s=await api<{authenticated:boolean;setup:boolean}>('/api/session')
    setup.value=s.setup
    authenticated.value=s.authenticated
    if (s.authenticated) await load(true)
  })
  initial.value=false
}
onMounted(()=>{ setTheme();void enter() })
function forgetSecrets(){password.value='';token.value='';copy.value='';copyOpen.value=false;pushSecret.value='';agentSecret.value='';pointSecret.value=undefined;changeInput.value='';sourceForm.value.Input=''}
async function login(){
  await run(async()=>{
    await api('/api/login','POST',{Password:password.value,Token:token.value})
    password.value='';token.value='';authenticated.value=true;setup.value=false;await load(true)
  })
}
async function logout(){
  await run(async()=>{await api('/api/logout','POST');authenticated.value=false;data.value=undefined;forgetSecrets();page.value='configs'})
}
async function uploadFile(e:Event) {
  const f=(e.target as HTMLInputElement).files?.[0]
  if (!f) return
  await run(async()=>{ if (f.size>2097152) throw new Error('文件超过 2 MiB');sourceForm.value.Input=await f.text() }, '已加载文件；保存后同步')
  if(fileField.value) fileField.value.value=''
}
async function addSource() {
  await run(async()=>{
    const result=await api<{ID:string;PushToken:string}>('/api/sources','POST',sourceForm.value)
    pushSecret.value=result.PushToken;pushId.value=result.ID
    const sync=sourceForm.value.Kind!=='vps'
    sourceForm.value={Name:'',Kind:'subscription',Input:''}
    try {
      if(sync) await api('/api/sources/'+result.ID+'/sync','POST')
    } finally {await load()}
  }, '来源已保存；请查看同步结果')
}
async function sync(id:string) {
  await run(async()=>{try{await api('/api/sources/'+id+'/sync','POST')}finally{await load()}}, '来源同步成功')
}
async function updateSource(){
  await run(async()=>{
    const id=changeId.value
    await api('/api/sources/'+id,'PATCH',{Input:changeInput.value})
    changeId.value='';changeInput.value=''
    try{await api('/api/sources/'+id+'/sync','POST')}finally{await load()}
  },'来源已更新')
}
async function probe(id='') {
  await run(async()=>{
    await api('/api/probe','POST',{Source:id?'':probeScope.value,ID:id,Budget:settings.value.Budget})
    await load()
  },'已完成本轮测试；结果见节点证据')
}
async function copyValue(value:string){
  try {
    await navigator.clipboard.writeText(value)
    message.value='已复制配置地址'
  } catch {
    copy.value=value;copyOpen.value=true
    await nextTick()
    copyField.value?.select()
  }
}
async function issue(preset:string, custom=false){
  await run(async()=>{
    const c=await api<{URL:string;Ready:boolean}>('/api/channels','POST',custom?draft.value:{Preset:preset})
    await load()
    if (custom) draft.value.Name=''
    if(!c.Ready){message.value='地址已签发，加入合格节点后可下载';return}
    await copyValue(c.URL)
  })
}
function ask(title:string,text:string,action:()=>Promise<void>){
  dangerTitle.value=title;dangerText.value=text;dangerAction=action;dangerOpen.value=true
}
async function confirm(){dangerOpen.value=false; await run(dangerAction,'操作已完成')}
async function readVersions(c:Channel){
  versionChannel.value=c
  versionList.value=await api<Version[] | null>('/api/channels/'+c.ID+'/versions') || []
}
async function history(c:Channel){
  await run(async()=>{await readVersions(c);versionOpen.value=true})
}
async function versionWrite(c:Channel,path:string,method:string,body?:unknown){
  await api('/api/channels/'+c.ID+'/'+path,method,body)
  await load();await readVersions(channels.value.find(ch=>ch.ID===c.ID)||c)
}
function moveRule(i:number,offset:number){const result=rules.value.splice(i,1)[0];if(result)rules.value.splice(i+offset,0,result)}
async function saveRules(){await run(async()=>{await api('/api/rules','PUT',{Rules:rules.value});await load()},'顺序和规则已保存')}
async function addRuleset(){await run(async()=>{await api('/api/rulesets','POST',ruleset.value);ruleset.value={Name:'',URL:'',SHA256:'',License:'',Policy:'PROXY'};await load()},'规则集已验证并本地托管')}
async function explain(){await run(async()=>{hit.value=await api<Inquiry>('/api/explain?'+new URLSearchParams({host:explainHost.value,id:explainChannel.value}))})}
function changePage(tab: string|number){page.value=String(tab);message.value='';error.value='';if(page.value==='ops')void run(()=>loadEvents())}
</script>

<template>
  <a class="skip" href="#main-content">跳到主要内容</a>
  <header class="topbar">
    <a href="/" class="brand" aria-label="MagicHub 首页"><img class="wordmark light" src="/brand/logo-light.svg" alt="MagicHub"><img class="wordmark dark" src="/brand/logo-dark.svg" alt="MagicHub"></a>
    <div class="top-actions"><label><span class="sr-only">主题</span><select v-model="theme" @change="setTheme"><option value="system">跟随系统</option><option value="light">浅色</option><option value="dark">深色</option></select></label><button v-if="authenticated" class="plain" :disabled="busy" @click="logout">退出</button></div>
  </header>
  <main id="main-content">
    <p v-if="error" class="feedback error" role="alert">{{ error }}</p>
    <p v-else class="feedback" role="status" aria-live="polite">{{ feedback || (busy ? '处理中，请稍候…' : '') }}</p>
    <section v-if="initial" class="login panel"><h1>正在连接 MagicHub</h1><p>正在检查会话。</p></section>
    <form v-else-if="!authenticated" class="login panel" @submit.prevent="login">
      <p class="eyebrow">个人代理控制中枢</p>
      <h1>{{ setup ? '首次设置' : '登录 MagicHub' }}</h1>
      <p v-if="setup">在部署终端获取一次性设置码。请使用密码管理器生成并保存密码。</p>
      <label v-if="setup">一次性设置码<input v-model="token" required autocomplete="one-time-code"></label>
      <label>管理员密码<input v-model="password" type="password" required :minlength="setup ? 14 : undefined" maxlength="72" :autocomplete="setup ? 'new-password' : 'current-password'"></label>
      <button class="primary" :disabled="busy">{{ setup ? '设置密码并登录' : '登录' }}</button>
    </form>
    <TabsRoot v-else :model-value="page" @update:model-value="changePage">
      <TabsList class="nav" aria-label="工作台">
        <TabsTrigger value="configs">配置中心</TabsTrigger><TabsTrigger value="sources">来源与节点</TabsTrigger>
        <TabsTrigger value="rules">分组与规则</TabsTrigger><TabsTrigger value="ops">运行记录</TabsTrigger>
      </TabsList>

      <TabsContent value="configs" class="section">
        <div class="heading"><div><p class="eyebrow">设备交付</p><h1>选配置，复制地址</h1></div><span class="pill">{{ nodes.filter(n=>!n.Reason).length }} 个基础合格节点</span></div>
        <p v-if="!nodes.length" class="notice">还没有节点。<button class="link" @click="changePage('sources')">添加你的第一个来源</button></p>
        <div class="presets">
          <article v-for="p in data?.Presets" :key="p.ID" class="panel preset">
            <span class="eyebrow">{{ p.Target === 'nodes' ? 'Mihomo 纯节点' : p.Target === 'stash' ? 'Stash 完整配置' : 'Mihomo 完整配置' }}</span>
            <h2>{{ p.Name }}</h2><p>{{ p.Help }}</p>
            <button class="primary" :disabled="busy" @click="issue(p.ID)">复制地址</button>
          </article>
        </div>
        <div class="panel">
          <h2>已签发地址</h2><p v-if="!channels.length">领取默认预设后配置信息会出现在这里。无需登记设备。</p>
          <div v-for="c in channels" :key="c.ID" class="row">
            <div><strong>{{ c.Name || data?.Presets.find(p=>p.ID===c.Preset)?.Name }}</strong><p>{{ c.Revoked ? '已撤销' : c.Ready ? '可下载 · '+(c.Count ?? 0)+' 节点，设备导入未确认' : '暂无可安全下载的版本' }}{{ c.Hold && !c.Revoked ? ' · 自动发布已冻结' : '' }}</p></div>
            <div class="actions" v-if="!c.Revoked">
              <button :disabled="busy" @click="copyValue(c.URL || '')">复制</button>
              <a v-if="c.Ready" class="button" :href="c.URL" download>下载 YAML</a>
              <button :disabled="busy" @click="history(c)">版本</button>
              <button class="danger" :disabled="busy" @click="ask('撤销这个地址','以后无法用该地址下载配置或规则。已导入客户端的内容需在设备上移除。',async()=>{await api('/api/channels/'+c.ID,'DELETE');await load()})">撤销</button>
            </div>
          </div>
        </div>
        <details class="panel"><summary>签发独立地址和个性配置</summary>
          <form class="stack" @submit.prevent="issue(draft.Preset,true)">
            <div class="fields">
              <label>名称<input v-model="draft.Name" placeholder="例如：客厅网关" required maxlength="60"></label>
              <label>预设<select v-model="draft.Preset" @change="draft.Entry='';draft.Exit=''"><option v-for="p in data?.Presets" :key="p.ID" :value="p.ID">{{ p.Name }}</option></select></label>
              <label>只交付指定来源<select v-model="draft.Group"><option value="">全部合格来源</option><option v-for="s in sources" :key="s.ID" :value="s.ID">{{ s.Name }}</option></select></label>
              <label>展示名<select v-model="draft.Display"><option value="original">原名 + 稳定短编号</option><option value="region">实测地区 + 原名 + 稳定短编号</option></select></label>
              <label v-if="draft.Preset!=='openclash'">选路方式<select v-model="draft.Strategy"><option value="fallback">故障转移</option><option value="select">手选</option><option value="url-test">健康检查自动选择</option></select></label>
            </div>
            <p v-if="['windows','android','linux'].includes(draft.Preset)">仅 CHAIN 策略使用两跳。两跳分别通过基础测试才可生成，链路仍需客户端实测。</p>
            <div v-if="['windows','android','linux'].includes(draft.Preset)" class="fields">
              <label>两跳入口<select v-model="draft.Entry"><option value="">不用两跳</option><option v-for="n in nodes" :key="n.ID" :value="n.ID">{{ n.Name }} · {{ n.ID.slice(0,6) }}</option></select></label>
              <label>两跳出口<select v-model="draft.Exit"><option value="">不用两跳</option><option v-for="n in nodes" :key="n.ID" :value="n.ID">{{ n.Name }} · {{ n.ID.slice(0,6) }}</option></select></label>
            </div><button class="primary" :disabled="busy">签发并复制</button>
          </form>
        </details>
      </TabsContent>

      <TabsContent value="sources" class="section">
        <div class="heading"><div><p class="eyebrow">资产与证据</p><h1>来源与节点</h1></div></div>
        <form class="panel stack" @submit.prevent="addSource">
          <h2>添加来源</h2>
          <div class="fields"><label>名称<input v-model="sourceForm.Name" required maxlength="70"></label>
            <label>类别<select v-model="sourceForm.Kind" @change="sourceForm.Input=''"><option v-for="(label,key) in kinds" :key="key" :value="key">{{ label }}</option></select></label>
          </div>
          <label v-if="sourceForm.Kind==='subscription'">私人 HTTPS 订阅地址<input v-model="sourceForm.Input" required type="password" autocomplete="off" placeholder="https://…"></label>
          <template v-else-if="sourceForm.Kind!=='vps'">
            <label>节点内容<textarea v-model="sourceForm.Input" required rows="4" placeholder="URI 列表或含 proxies 的 YAML"></textarea></label>
            <label>或选择本地文件<input ref="fileField" type="file" accept=".yaml,.yml,.txt" @change="uploadFile"></label>
          </template>
          <p v-else>添加后显示此来源的专用推送凭据，需当场保存。</p>
          <button class="primary" :disabled="busy">添加来源</button>
        </form>
        <aside v-if="pushSecret" class="notice stack"><h2>VPS 推送凭据仅显示一次</h2><label>推送入口<input readonly :value="`${origin}/push/${pushId}`"></label><label>Bearer 凭据<input readonly :value="pushSecret"></label><p>POST JSON：Sequence（递增整数）、At（UTC RFC 3339）、Content（节点 YAML 或 URI 列表）。</p><button @click="pushSecret=''">已保存，隐藏凭据</button></aside>
        <div class="panel">
          <h2>来源状态</h2><p v-if="!sources.length">还没有来源。</p>
          <div v-for="s in sources" :key="s.ID" class="row">
            <div><strong>{{ s.Name }}</strong><p>{{ kinds[s.Kind] }} · {{ s.Count }} 节点 · {{ s.Status }}</p><p v-if="!s.Checked.startsWith('0001')">检查：{{ date(s.Checked) }}<template v-if="!s.RetryAt.startsWith('0001')"> · 退避至 {{ date(s.RetryAt) }}</template></p>
              <ul v-if="s.Excluded"><li v-for="(n,reason) in s.Excluded" :key="reason">{{ reason }}（{{ n }}）</li></ul>
            </div>
            <div class="actions"><button v-if="s.Kind!=='vps'" :disabled="busy" @click="sync(s.ID)">同步</button><button v-if="s.Kind!=='vps'" :disabled="busy" @click="changeId=s.ID;changeInput=''">更新来源</button>
              <button class="danger" :disabled="busy" @click="ask('移除来源','立即将来源的节点退出发布；客户端已下载的内容需另行移除。', async()=>{await api('/api/sources/'+s.ID,'DELETE');await load(true)})">移除</button>
            </div>
          </div>
          <form v-if="changeId" class="stack" @submit.prevent="updateSource"><label>替换内容 · {{ sourceName(changeId) }}<textarea v-model="changeInput" required rows="3" autocomplete="off"></textarea></label><div class="actions"><button class="primary" :disabled="busy">保存并同步</button><button type="button" @click="changeId='';changeInput=''">取消</button></div></form>
        </div>
        <div class="panel">
          <div class="heading"><div><h2>节点证据</h2><p>基础可达与实测出口地区分别展示。可选服务探测与设备回执各有有效期。</p></div></div>
          <div class="fields"><label>搜索<input v-model="search" type="search" placeholder="名称、地区或协议"></label>
            <label>探测范围<select v-model="probeScope"><option value="">全部来源</option><option v-for="s in sources" :key="s.ID" :value="s.ID">{{ s.Name }}</option></select></label>
            <button class="primary" :disabled="busy || !nodes.length" @click="probe()">测试 {{ data?.Settings.Budget || 20 }} 个以内</button>
          </div>
          <p v-if="!visibleNodes.length">{{ nodes.length ? '未找到匹配节点。' : '同步来源后会显示节点。' }} <button v-if="search" class="link" @click="search=''">清空搜索</button></p>
          <details v-for="n in visibleNodes" :key="n.ID" class="asset">
            <summary><strong>{{ n.Name }}</strong><span>{{ n.Protocol }} · {{ n.Reason || '基础组已入选' }}</span></summary>
            <p>{{ sourceName(n.Source) }} · {{ n.ID.slice(0,6) }} · {{ n.ObservedBy }}</p>
            <p>{{ n.Evidence.Status || '未测试' }} · 出口地区：{{ n.Evidence.ExitRegion || '未知' }} · 记录：{{ date(n.Evidence.Checked) }} · 有效至：{{ date(n.Evidence.Until) }}</p>
            <div v-if="settings.ServiceProbe && n.Protocol!=='wireguard'" class="stack">
              <p>Wikipedia 服务：{{ validUntil(n.Evidence.Service.ReachableUntil) ? '首页可达' : (n.Evidence.Service.Status ? '未知或已过期' : '未测试') }} · 设备回执：{{ validUntil(n.Evidence.Service.QualifiedUntil) ? '用户已确认，至 '+date(n.Evidence.Service.QualifiedUntil) : '未确认或已过期' }}</p>
              <div class="actions"><button v-if="validUntil(n.Evidence.Service.ReachableUntil)" :disabled="busy" @click="ask('记录设备回执','仅在设备选用这一个节点、确实访问 Wikipedia 后记录；这不是 Hub 的自动测试。',()=>receipt(n.ID,true))">记录设备通过</button>
              <button v-if="validUntil(n.Evidence.Service.QualifiedUntil)" :disabled="busy" @click="run(()=>receipt(n.ID,false),'设备回执已撤销')">撤回设备回执</button></div>
            </div>
            <p v-if="n.StashReason">Stash：{{ n.StashReason }}</p>
            <p v-if="n.Reused">同出口参考：Wikipedia 可达，原证据 {{ date(n.Reused.At) }}，至 {{ date(n.Reused.Until) }}。不计入本节点实测或资格。</p>
            <p v-for="p in n.Points" :key="p.Point">{{ p.Point }} 补充回执：{{ p.Reachable ? '可达，地区 '+p.Region : '未测到可达' }} · {{ date(p.At) }}。不参与自动入组。</p>
            <template v-if="n.Protocol==='wireguard'"><p>{{ n.WireGuardReason || '专用隧道文件只包含明确网段，不改默认路由。按设备确认后导入。' }}</p>
              <button v-if="!n.WireGuardReason" :disabled="busy" @click="exportTunnel(n.ID)">下载专用隧道配置</button></template>
            <button v-if="n.Protocol!=='wireguard'" :disabled="busy" @click="probe(n.ID)">仅测试此节点</button>
          </details>
        </div>
      </TabsContent>

      <TabsContent value="rules" class="section">
        <div class="heading"><div><p class="eyebrow">选路与排障</p><h1>分组与规则</h1></div></div>
        <form class="panel stack" @submit.prevent="run(async()=>{await api('/api/settings','PUT',settings);await load()},'探测计划和基础组已保存')">
          <h2>基础节点组与定时探测</h2><p>只接纳有效实测证据；策略组在合格节点间选择。没有候选时，必须代理的业务拒绝连接。</p>
          <div class="fields"><label>来源<select v-model="settings.GroupSource"><option value="">不限制</option><option v-for="s in sources" :key="s.ID" :value="s.ID">{{ s.Name }}</option></select></label>
            <label>协议<select v-model="settings.GroupProtocol"><option value="">不限制</option><option v-for="p in ['ss','trojan','vless','vmess','hysteria2']" :key="p">{{ p }}</option></select></label>
            <label>自动探测间隔（分钟）<input v-model.number="settings.IntervalMinutes" type="number" min="5" max="1440" required></label>
            <label>每轮节点预算<input v-model.number="settings.Budget" type="number" min="1" max="30" required></label>
          </div>
          <label class="checkbox"><input v-model="settings.ServiceProbe" type="checkbox">允许每个待测节点额外请求一次 Wikipedia 公共首页</label>
          <p>VERIFIED 只选用首页可达且有有效设备回执的节点。其他网站和账号资格仍未验证。</p>
          <button class="primary" :disabled="busy">保存计划</button>
        </form>
        <form class="panel stack" @submit.prevent="saveRules">
          <h2>私有规则</h2><p>从上到下取首条命中。顺序为管理入口保护 → 私有规则 → 已锁定上游 → 默认代理。家庭纯节点不接管路由规则。</p>
          <div v-for="(r,i) in rules" :key="i" class="fields rule">
            <label>类型<select v-model="r.Kind"><option v-for="kind in ruleTypes" :key="kind">{{ kind }}</option></select></label>
            <label>值<input v-model.trim="r.Value" required placeholder="example.com 或网段"></label>
            <label>策略<select v-model="r.Policy"><option v-for="p in policies" :key="p">{{ p }}</option></select></label>
            <div class="actions"><button type="button" :disabled="i===0" @click="moveRule(i,-1)">上移</button><button type="button" :disabled="i===rules.length-1" @click="moveRule(i,1)">下移</button><button type="button" @click="rules.splice(i,1)">删除</button></div>
          </div>
          <div class="actions"><button type="button" @click="rules.push({Kind:'DOMAIN',Value:'',Policy:'PROXY'})">添加规则</button><button class="primary" :disabled="busy">保存顺序及规则</button></div>
        </form>
        <form class="panel stack" @submit.prevent="explain">
          <h2>首命中解释</h2><div class="fields">
            <label>域名或 IP<input v-model.trim="explainHost" required placeholder="example.com"></label>
            <label>配置<select v-model="explainChannel"><option value="">默认完整配置</option><option v-for="c in channels.filter(c=>!c.Revoked && c.Preset!=='openclash')" :key="c.ID" :value="c.ID">{{ c.Name || c.Preset }}</option></select></label>
          </div><button :disabled="busy">解释</button>
          <p v-if="hit">首命中：{{ hit.Layer }} · {{ hit.Rule }}；策略 {{ hit.Policy }} → {{ hit.Action }}；基础组候选：{{ hit.Candidates }}。</p><p>按当前规则作静态回放，和已冻结或已缓存的配置可能不同。</p>
        </form>
        <details class="panel"><summary>托管上游经典规则</summary>
          <p>只导入固定摘要、允许再分发的经典 YAML payload。更新时导入新摘要，再移除旧版本。</p>
          <form class="stack" @submit.prevent="addRuleset">
            <div class="fields"><label>名称<input v-model="ruleset.Name" required></label><label>固定 HTTPS URL<input v-model="ruleset.URL" required type="url"></label>
              <label>SHA-256<input v-model.trim="ruleset.SHA256" minlength="64" maxlength="64" required></label><label>再分发许可证<input v-model.trim="ruleset.License" required></label>
              <label>策略<select v-model="ruleset.Policy"><option v-for="p in policies" :key="p">{{ p }}</option></select></label>
            </div><button class="primary" :disabled="busy">校验并托管</button>
          </form>
          <div v-for="s in data?.RuleSets" :key="s.ID" class="row"><p>{{ s.Name }} · {{ s.License }} · {{ s.Policy }} · {{ s.SHA256.slice(0,12) }}</p><button class="danger" :disabled="busy" @click="ask('撤销规则资源','引用这项规则的历史版本也将撤销。',async()=>{await api('/api/rulesets/'+s.ID,'DELETE');await load()})">撤销规则资源</button></div>
        </details>
      </TabsContent>

      <TabsContent value="ops" class="section">
        <div class="heading"><div><p class="eyebrow">可追溯运行</p><h1>运行记录</h1></div><code>{{ data?.Revision?.slice(0,12) }}</code></div>
        <div class="notice" v-if="sources.some(s=>!s.RetryAt.startsWith('0001'))"><strong>有来源同步失败，节点池保留最近快照。</strong> <button class="link" @click="changePage('sources')">查看来源</button></div>
        <div class="panel"><h2>最近操作和故障</h2>
          <div v-for="(e,i) in feed?.Events" :key="i" class="row"><div><strong>{{ e.Action }}</strong><p v-if="e.Detail">{{ e.Detail }}</p></div><time :datetime="e.At">{{ date(e.At) }}</time></div>
          <p v-if="!feed?.Events.length">没有运行记录。</p>
          <div class="actions"><button :disabled="busy || !feed || feed.Page<=1" @click="run(()=>loadEvents(feed!.Page-1))">上一页</button><button :disabled="busy || !feed || feed.Page*20>=feed.Total" @click="run(()=>loadEvents(feed!.Page+1))">下一页</button><button :disabled="busy" @click="run(()=>loadEvents())">刷新</button><button class="danger" :disabled="busy" @click="ask('清理运行记录','清理历史事件。配置、节点和发布版本不会删除。',async()=>{await api('/api/events','DELETE');await loadEvents()})">清理日志</button></div>
        </div>
        <details class="panel"><summary>补充观测点</summary>
          <p>在另一台可信设备上用指定节点访问探测端点。每个观测点只能提交关联节点的结果，不读取订阅，结果不改变入组。</p>
          <form class="stack" @submit.prevent="addPoint"><div class="fields">
            <label>名称<input v-model="pointForm.Name" required placeholder="例如：蜂窝网络"></label>
            <label>关联节点<select v-model="pointForm.Asset" required><option value="">选择一个节点</option><option v-for="n in nodes.filter(n=>n.Protocol!=='wireguard')" :key="n.ID" :value="n.ID">{{ n.Name }} · {{ n.ID.slice(0,6) }}</option></select></label>
          </div><button class="primary" :disabled="busy">签发观测凭据</button></form>
          <div v-if="pointSecret" class="notice stack"><label>回执入口<input readonly :value="pointSecret.URL"></label><label>一次显示的 Bearer 凭据<input readonly :value="pointSecret.Token"></label>
            <p>在第二台设备选用该节点，再执行仓库内的 tools/point-report.py。凭据在终端隐藏输入。</p><button @click="pointSecret=undefined">已保存，隐藏</button>
          </div>
          <div v-for="p in data?.Points" :key="p.ID" class="row"><p>{{ p.Name }} · {{ p.Asset.slice(0,6) }}</p><button :disabled="busy" class="danger" @click="ask('撤销观测点','它将无法提交新回执，现有回执也将隐藏。',async()=>{await api('/api/probe-points/'+p.ID,'DELETE');await load()})">撤销观测点</button></div>
        </details>
        <div class="panel stack"><h2>只读 Agent</h2><p>独立凭据只能读取脱敏来源和节点状态，不能下载配置或修改规则。</p>
          <div class="actions"><button :disabled="busy" @click="ask('轮换 Agent 凭据','旧凭据将立即失效；新凭据只显示一次。',async()=>{agentSecret=(await api<{Token:string}>('/api/agent-token','POST')).Token})">签发或轮换</button><button :disabled="busy" @click="ask('撤销 Agent 凭据','授权立即失效。',async()=>{await api('/api/agent-token','DELETE');agentSecret=''})">撤销</button></div>
          <label v-if="agentSecret">GET /agent/v1/status · Bearer 凭据<input readonly :value="agentSecret"></label><button v-if="agentSecret" @click="agentSecret=''">已保存，隐藏</button>
        </div>
      </TabsContent>
    </TabsRoot>
  </main>
  <footer>MagicHub <span>配置、证据与设备状态分别核对。</span></footer>

  <DialogRoot v-model:open="copyOpen" @update:open="v=>{if(!v)copy=''}">
    <DialogPortal><DialogOverlay class="overlay"/><DialogContent class="dialog"><DialogTitle>手动复制地址</DialogTitle><DialogDescription>浏览器没有授予剪贴板访问。请选中地址并手动复制。</DialogDescription><input ref="copyField" readonly aria-label="私人配置地址" :value="copy" @focus="copyField?.select()"><DialogClose>关闭</DialogClose></DialogContent></DialogPortal>
  </DialogRoot>
  <DialogRoot v-model:open="dangerOpen">
    <DialogPortal><DialogOverlay class="overlay"/><DialogContent class="dialog"><DialogTitle>{{ dangerTitle }}</DialogTitle><DialogDescription>{{ dangerText }}</DialogDescription><div class="actions"><DialogClose>取消</DialogClose><button class="danger" @click="confirm">{{ dangerTitle }}</button></div></DialogContent></DialogPortal>
  </DialogRoot>
  <DialogRoot v-model:open="versionOpen">
    <DialogPortal><DialogOverlay class="overlay"/><DialogContent class="dialog wide"><DialogTitle>发布版本</DialogTitle><DialogDescription>回退后冻结此渠道；有撤销或过期依赖的旧版本不可用。</DialogDescription>
      <p v-if="error" class="error" role="alert">{{ error }}</p><p v-if="!versionList.length">此配置没有可显示的发布版本。</p>
      <div v-for="v in versionList" :key="v.ID" class="row"><div><strong>{{ v.Digest.slice(0,10) }} · {{ v.Active?'当前': '历史' }}</strong><p>{{ date(v.At) }} · {{ v.Revoked?'已撤销':v.Safe?'可用':'不可用' }}</p></div>
        <div v-if="versionChannel" class="actions">
          <button v-if="v.Safe&&!v.Active" :disabled="busy" @click="run(()=>versionWrite(versionChannel!,'rollback','POST',{Version:v.ID}),'回退成功；渠道已冻结')">回退</button>
          <button v-if="!v.Revoked" class="danger" :disabled="busy" @click="versionOpen=false;ask('撤销版本','该版本将停止交付，并且不能被回退恢复。',async()=>{await versionWrite(versionChannel!,'versions/'+v.ID,'DELETE');versionOpen=true})">撤销版本</button>
        </div>
      </div>
      <div class="actions"><DialogClose>关闭</DialogClose><button v-if="versionChannel?.Hold" :disabled="busy" @click="run(()=>versionWrite(versionChannel!,'resume','POST'),'已恢复自动发布')">恢复自动发布</button></div>
    </DialogContent></DialogPortal>
  </DialogRoot>
</template>
