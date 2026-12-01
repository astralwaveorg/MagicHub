<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, watch, ref } from 'vue'
import {
  DialogRoot, DialogPortal, DialogOverlay, DialogContent, DialogTitle, DialogDescription, DialogClose,
  TabsRoot, TabsList, TabsTrigger, TabsContent,
} from 'reka-ui'
import DeviceTemplates from './DeviceTemplates.vue'
import HubIcon from './HubIcon.vue'
import SourceIssueDialog from './SourceIssueDialog.vue'
import EditSheet from './EditSheet.vue'
import TaskSwitch from './TaskSwitch.vue'
import { passwordHint, plain, policies, ruleLayers, ruleTypes, validNewPassword } from './copy'

type Preset = { ID: string; Name: string; Target: string; Help: string }
type Channel = { ID: string; Preset: string; Name: string; URL?: string; Ready: boolean; Revoked: boolean; Hold: boolean; Count?: number; Version?: string; Receipt?: string }
type Source = { ID: string; Name: string; Kind: string; Status: string; Count: number; Checked: string; RetryAt: string; Excluded?: Record<string, number>; Issues?: Record<string,{Position:number; Name?:string; Protocol?:string; SameAs?:number}[]> }
type ServiceEvidence = { Status: string; ReachableAt: string; ReachableUntil: string; QualifiedAt: string; QualifiedUntil: string }
type Point = { ID: string; Name: string; Asset: string }
type Node = { WireGuardReason: string; Points: { Point: string; Region: string; Reachable: boolean; At: string }[]; Reused?: { Source: string; At: string; Until: string }; ID: string; Source: string; Name: string; Protocol: string; Reason: string; StashReason: string; ObservedBy: string; Evidence: { Status: string; Checked: string; Until: string; ExitRegion: string; ExitFamily:string; LastFailure:string; Service: ServiceEvidence } }
type Rule = { Kind: string; Value: string; Policy: string }
type Ruleset = { ID: string; Name: string; SHA256: string; License: string; Policy: string }
type Settings = { IntervalMinutes: number; Budget: number; GroupSource: string; GroupProtocol: string; ProbeSource:string; LimitPerInterval?:boolean; ServiceProbe: boolean }
type Version = { ID: string; At: string; Digest: string; Revoked: boolean; Safe: boolean; Active: boolean }
type Incident = {Kind:'sync'|'probe'|'delivery';Active:boolean;Count:number;Since:string;Changed:string}
const incidentNames = {sync:'来源同步失败',probe:'节点测试暂时异常',delivery:'配置没有可用节点'}
type Info = { Alerts:Incident[]; Sources: Source[] | null; Nodes: Node[] | null; Presets: Preset[]; BasePolicies: string[]; Channels: Channel[] | null; Rules: Rule[] | null; Points: Point[]; RuleSets: Ruleset[]; Settings: Settings; Revision: string }
type Feed = { Page: number; Total: number; Events: { At: string; Action: string; Detail: string }[] }
type Inquiry = { Layer: string; Rule: string; Policy: string; Action: string; Candidates: number }
const pages:Record<string,string>={configs:'配置',sources:'来源与节点',rules:'模板与规则',ops:'运行记录'}
const sourceView=ref('list'), rulesView=ref('edit'), opsView=ref('events'), excludedOnly=ref(false)
const editor=ref<''|'add'|'edit'|'custom'>(''), editorTrigger=ref<HTMLElement|null>(null)
const showPassword=ref(false), connectionFailed=ref(false)
function openEditor(mode:'add'|'edit'|'custom',event:Event) {
  editorTrigger.value=event.currentTarget as HTMLElement
  error.value='';message.value=''
  if(mode==='add') sourceForm.value={Name:'',Kind:'subscription',Input:''}
  if(mode==='custom') draft.value={Preset:selectedDevice.value,Name:'',Group:'',Strategy:'fallback',Display:'original',Entry:'',Exit:''}
  editor.value=mode
}
function closeEditor(){
  editor.value='';sourceForm.value.Input='';changeInput.value='';changeId.value=''
}
const origin = window.location.origin
const authenticated = ref(false), setup = ref(false), initial = ref(true), busy = ref(false)
const page = ref('configs'), password = ref(''), token = ref(''), message = ref(''), error = ref('')
const data = ref<Info>(), versionList = ref<Version[]>([]), versionChannel = ref<Channel>()
const nameOrder=new Intl.Collator('zh-CN',{numeric:true})
const sources = computed(() => [...(data.value?.Sources || [])].sort((a,b)=>nameOrder.compare(a.Name,b.Name)||a.ID.localeCompare(b.ID)))
const nodes = computed(() => [...(data.value?.Nodes || [])].sort((a,b)=>nameOrder.compare(a.Name,b.Name)||a.ID.localeCompare(b.ID)))
const eligibleCount = computed(() => nodes.value.filter(n=>!n.Reason).length)
const channels = computed(() => data.value?.Channels || [])
const selectedDevice=ref('openclash')
const devices=computed(()=>(data.value?.Presets || []).map(p=>{
  const [platform,app]=p.Name.split(' · ')
  return {...p,platform:app?platform:'',app:app || p.Name,format:p.Target==='nodes'?'Mihomo 纯节点':p.Target==='stash'?'Stash 完整配置':'Mihomo 完整配置'}
}))
const deviceFamily=computed({get:()=>selectedDevice.value==='openclash-full'?'openclash':selectedDevice.value,set:(id:string)=>{selectedDevice.value=id}})
const device=computed(()=>devices.value.find(p=>p.ID===selectedDevice.value) || devices.value[0])
const deviceChannels=computed(()=>channels.value.filter(c=>c.Preset===device.value?.ID).sort((a,b)=>a.Name.localeCompare(b.Name,'zh-CN',{numeric:true}) || a.ID.localeCompare(b.ID)))
const activeConfigs=computed<Array<Channel|null>>(()=>{
  const active=deviceChannels.value.filter(c=>!c.Revoked)
  return [active.find(c=>!c.Name) || null,...active.filter(c=>c.Name)]
})
const revokedConfigs=computed(()=>deviceChannels.value.filter(c=>c.Revoked))
const sourceForm = ref({ Name:'', Kind:'subscription', Input:'' }), fileField = ref<HTMLInputElement>()
const changeInput = ref(''), changeId = ref(''), replacementField = ref<HTMLInputElement|HTMLTextAreaElement>()
const pushSecret = ref(''), pushId = ref(''), agentSecret = ref('')
const pointForm = ref({Name:'',Asset:''}), pointSecret = ref<{URL:string;Token:string}>()
async function addPoint() {
  await run(async()=>{
    pointSecret.value=await api('/api/probe-points','POST',pointForm.value)
    pointForm.value={Name:'',Asset:''}
    await load()
  }, '测试凭据已生成。请现在保存。')
}
async function exportTunnel(id:string){
  await run(async()=>{
    const response=await fetch('/api/nodes/'+id+'/wireguard')
    if(!response.ok){const err=await response.json();throw new Error(err.error || '无法下载隧道配置')}
    const href=URL.createObjectURL(await response.blob())
    const link=document.createElement('a');link.href=href;link.download='magichub-tunnel.conf';link.click()
    setTimeout(()=>URL.revokeObjectURL(href),1000)
  }, '请在浏览器的下载列表中查看隧道配置。')
}
const probeScope = ref(''), search = ref('')
const settings = ref<Settings>({ IntervalMinutes:60, Budget:20, GroupSource:'', GroupProtocol:'', ProbeSource:'', ServiceProbe:false })
const scheduledCount=computed(()=>nodes.value.filter(n=>n.Protocol!=='wireguard' && (!settings.value.ProbeSource || n.Source===settings.value.ProbeSource)).length)
const draft = ref({ Preset:'openclash', Name:'', Group:'', Strategy:'fallback', Display:'original', Entry:'', Exit:'' })
const copy = ref(''), copyOpen = ref(false), copyReady = ref(true), copyField = ref<HTMLInputElement>()
const versionOpen = ref(false), dangerOpen = ref(false)
const dangerTitle = ref(''), dangerText = ref(''), dangerSuccess = ref('')
let dangerAction: () => Promise<void>
const rules = ref<Rule[]>([])
const ruleset = ref({ Name:'', URL:'', SHA256:'', License:'', Policy:'PROXY' })
const explainHost = ref(''), explainChannel = ref(''), hit = ref<Inquiry>()
const feed = ref<Feed>()
function validUntil(iso: string) { return new Date(iso).getTime() > Date.now() }
async function receipt(id:string, verified:boolean) {
  await api('/api/nodes/'+id+'/receipt','POST',{Verified:verified}); await load()
}
const kinds: Record<string, string> = { subscription:'订阅地址', manual:'节点链接或文件', vps:'自建 VPS 推送', wireguard:'WireGuard 隧道' }
const editingSource = computed(() => sources.value.find(s=>s.ID===changeId.value))
const theme = ref(document.documentElement.dataset.theme==='light'?'light':'dark')
const themeAction=computed(()=>theme.value==='dark'?'切换到浅色模式':'切换到深色模式')
const visibleNodes = computed(() => {
  const query = search.value.trim().toLowerCase()
  return nodes.value.filter(n => (!probeScope.value || n.Source===probeScope.value) && (!excludedOnly.value || !!n.Reason) && (n.Name+' '+n.Protocol+' '+n.Evidence.ExitRegion).toLowerCase().includes(query))
})
const nodePage=ref(1), nodePageSize=25
const nodePages=computed(()=>Math.max(1,Math.ceil(visibleNodes.value.length/nodePageSize)))
const pageNodes=computed(()=>visibleNodes.value.slice((nodePage.value-1)*nodePageSize,nodePage.value*nodePageSize))
watch([search,probeScope,excludedOnly],()=>{nodePage.value=1})
watch(nodePages,n=>{nodePage.value=Math.min(nodePage.value,n)})
const sourceCounts=computed(()=>{
 const counts:Record<string,{ready:number;untested:number}>={}
 for(const n of nodes.value){const c=counts[n.Source] ||= {ready:0,untested:0};if(!n.Reason)c.ready++;if(n.Protocol!=='wireguard' && n.Evidence.Checked.startsWith('0001'))c.untested++}
 return counts
})
function toggleTheme() {
  theme.value=theme.value==='dark'?'light':'dark'
  document.documentElement.dataset.theme = theme.value
  try{localStorage.setItem('mh-theme', theme.value)}catch{/* 当前页面仍可切换主题。 */}
}
function date(iso: string) {
  if (!iso || iso.startsWith('0001')) return '未记录'
  return new Date(iso).toLocaleString('zh-CN', {hour12:false})
}
function sourceName(id:string) { return sources.value.find(s=>s.ID===id)?.Name || '来源已移除' }
function configName(c:Channel) { return c.Name || data.value?.Presets.find(p=>p.ID===c.Preset)?.Name || c.Preset }
async function api<T>(path:string, method='GET', value?:unknown): Promise<T> {
  const r = await fetch(path,{method,headers:value === undefined ? {} : {'Content-Type':'application/json'},body:value === undefined ? undefined : JSON.stringify(value)})
  const parsed = await r.json().catch(()=>({ error:'服务响应有误，请稍后重试。' }))
  if (!r.ok) {
    if (r.status===401) { authenticated.value=false; data.value=undefined; forgetSecrets() }
    throw new Error(plain(parsed.error || `请求失败（HTTP ${r.status}）`))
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
    error.value=e instanceof TypeError ? '无法连接 MagicHub，请检查网络后重试。' : e instanceof Error ? e.message : '操作失败，请重试。'
  } finally {busy.value=false}
}
async function load(reset=false) {
  data.value=await api<Info>('/api/dashboard')
  if (reset) {
    settings.value={...data.value.Settings}
    rules.value=(data.value.Rules || []).map(r=>({...r}))
  }
}
const usageOpen=ref(false), usageId=ref(''), usageTrigger=ref<HTMLElement|null>(null)
const usageChannel=computed(()=>channels.value.find(c=>c.ID===usageId.value && !c.Revoked))
async function showUsage(c:Channel,event:Event){
  usageId.value=c.ID; usageTrigger.value=event.currentTarget as HTMLElement; usageOpen.value=true
  await run(()=>load())
}
async function recordUse(c:Channel,stage:string) {
  await run(async()=>{
    try{await api('/api/channels/'+c.ID+'/receipt','POST',{Version:c.Version,Stage:stage})}
    finally{await load()}
  },stage==='downloaded'?'已清除手动标记。':'已保存标记。')
}
function showSourceNodes(id:string){
  probeScope.value=id;search.value='';excludedOnly.value=false;sourceView.value='nodes';changePage('sources')
}
function openIncident(kind:Incident['Kind']){
  if(kind==='delivery'){changePage('configs');return}
  sourceView.value=kind==='sync'?'list':'nodes';probeScope.value='';excludedOnly.value=false;search.value='';changePage('sources')
}
function eventDetail(detail:string){
  const [id,...rest]=detail.split(' ')
  const source=sources.value.find(s=>s.ID===id)
  const device=devices.value.find(p=>p.ID===id)
  if(rest[0]==='·')rest.shift()
  if(source || device)return [source?.Name || device?.app, plain(rest.join(' '))].filter(Boolean).join(' · ')
  return plain(detail)
}
async function loadEvents(target=1) {feed.value=await api<Feed>('/api/events?page='+target)}
async function enter() {
  initial.value=true;connectionFailed.value=false
  await run(async()=>{
    const s=await api<{authenticated:boolean;setup:boolean}>('/api/session')
    setup.value=s.setup
    authenticated.value=s.authenticated
    if (s.authenticated) await load(true)
  })
  connectionFailed.value=!!error.value;initial.value=false
}
function routePage(){const key=window.location.hash.slice(1);return Object.hasOwn(pages,key)?key:'configs'}
const mobileLayout=window.matchMedia('(max-width:740px)')
const navOrientation=ref<'horizontal'|'vertical'>(mobileLayout.matches?'horizontal':'vertical')
function layoutChanged(){navOrientation.value=mobileLayout.matches?'horizontal':'vertical'}
function readRoute(){
 const next=routePage()
 if(page.value!==next){page.value=next;message.value='';error.value='';if(next==='ops')feed.value=undefined}
 window.scrollTo(0,0)
}
onMounted(()=>{mobileLayout.addEventListener('change',layoutChanged);readRoute();window.addEventListener('hashchange',readRoute);void enter()})
onUnmounted(()=>{window.removeEventListener('hashchange',readRoute);mobileLayout.removeEventListener('change',layoutChanged)})
watch([page,authenticated,busy],()=>{if(authenticated.value && page.value==='ops' && !feed.value && !busy.value && !error.value)void run(()=>loadEvents())})
watch([explainHost,explainChannel,data],()=>{hit.value=undefined})
const dirtyRules=computed(()=>JSON.stringify(rules.value)!==JSON.stringify(data.value?.Rules || []))
const dirtySettings=computed(()=>!!data.value && JSON.stringify(settings.value)!==JSON.stringify(data.value.Settings))
function resetRules(){rules.value=(data.value?.Rules || []).map(r=>({...r}))}
function resetSettings(){if(data.value)settings.value={...data.value.Settings}}

function forgetSecrets(){usageOpen.value=false;usageId.value='';selectedDevice.value='openclash';closeEditor();showPassword.value=false;feed.value=undefined;hit.value=undefined;versionOpen.value=false;dangerOpen.value=false;versionList.value=[];versionChannel.value=undefined;password.value='';token.value='';copy.value='';copyOpen.value=false;pushSecret.value='';agentSecret.value='';pointSecret.value=undefined;changeInput.value='';sourceForm.value.Input=''}
async function login(){
  await run(async()=>{
    if (setup.value && !validNewPassword(password.value)) throw new Error(`密码${passwordHint}`)
    await api('/api/login','POST',{Password:password.value,Token:token.value})
    password.value='';token.value='';showPassword.value=false;authenticated.value=true;setup.value=false
    try{await load(true)}catch(e){connectionFailed.value=true;throw e}
  })
}
async function logout(){
  await run(async()=>{await api('/api/logout','POST');authenticated.value=false;data.value=undefined;forgetSecrets();changePage('configs')})
}
async function uploadFile(e:Event) {
  const f=(e.target as HTMLInputElement).files?.[0]
  if (!f) return
  await run(async()=>{ if (f.size>2097152) throw new Error('文件不能超过 2 MiB。');sourceForm.value.Input=await f.text() }, '文件已读取。点击「添加来源」保存。')
  if(fileField.value) fileField.value.value=''
}
async function addSource() {
  await run(async()=>{
    const result=await api<{ID:string;PushToken:string}>('/api/sources','POST',sourceForm.value)
    pushSecret.value=result.PushToken;pushId.value=result.ID
    const kind=sourceForm.value.Kind, sync=kind!=='vps'
    closeEditor();sourceView.value='list';if(page.value!=='sources')changePage('sources')
    try {
      if(sync) await api('/api/sources/'+result.ID+'/sync','POST')
      message.value=!sync ? '来源已添加。请保存推送地址和密钥。' : kind==='wireguard' ? '来源已添加并同步。展开 WireGuard 节点查看隧道配置。' : '来源已添加并同步。下一步：测试节点。'
    } catch (e) {
      throw new Error(`来源已添加，但同步失败。${e instanceof Error ? e.message : '请稍后重试。'}`)
    } finally {await load()}
  })
}
async function sync(id:string) {
  await run(async()=>{try{await api('/api/sources/'+id+'/sync','POST')}finally{await load()}}, '来源已同步。')
}
async function editSource(id: string,event:Event) {
  openEditor('edit',event)
  changeId.value=id;changeInput.value=''
  await nextTick()
  replacementField.value?.focus()
}
async function updateSource(){
  await run(async()=>{
    const id=changeId.value
    await api('/api/sources/'+id,'PATCH',{Input:changeInput.value})
    closeEditor()
    try{await api('/api/sources/'+id+'/sync','POST')}
    catch (e) {throw new Error(`更改已保存，但同步失败。${e instanceof Error ? e.message : '请稍后重试。'}`)}
    finally{await load()}
  },'更改已保存，来源已同步。')
}
async function probe(id='') {
  await run(async()=>{
    await api('/api/probe','POST',{Source:id?'':probeScope.value,ID:id,Budget:data.value?.Settings.Budget ?? 20})
    await load()
  },'测试完成。展开节点查看结果。')
}
async function copyValue(value:string, ready:boolean, trigger=activeControl()){
  copyTrigger.value=trigger
  error.value='';message.value=''
  try {
    await navigator.clipboard.writeText(value)
    message.value=ready?'地址已复制。':'地址已复制。当前没有可下载的配置。'
  } catch {
    copy.value=value;copyReady.value=ready;copyOpen.value=true
    await nextTick()
    copyField.value?.select()
  }
}
const copyTrigger=ref<HTMLElement|null>(null),dangerTrigger=ref<HTMLElement|null>(null),versionTrigger=ref<HTMLElement|null>(null)
function activeControl(){return document.activeElement instanceof HTMLElement?document.activeElement:null}
function restoreControl(e:Event,el:HTMLElement|null){
 e.preventDefault()
 if(document.querySelector('[role=dialog][data-state=open]'))return
 const next=el?.isConnected && !el.matches(':disabled')?el:document.querySelector<HTMLElement>('.nav [aria-selected=true]')
 next?.focus({preventScroll:true})
}
async function issue(preset:string, custom=false){
  const trigger=custom?editorTrigger.value:activeControl()
  await run(async()=>{
    const c=await api<{URL:string;Ready:boolean}>('/api/channels','POST',custom?draft.value:{Preset:preset})
    if (custom) {selectedDevice.value=preset;closeEditor();await nextTick()}
    await copyValue(c.URL,c.Ready,trigger)
    try{await load()}catch{throw new Error('地址已创建。请刷新页面查看地址列表。')}
  })
}
function ask(title:string,text:string,action:()=>Promise<void>,success:string){
  dangerTrigger.value=activeControl();dangerTitle.value=title;dangerText.value=text;dangerAction=action;dangerSuccess.value=success;dangerOpen.value=true
}
async function confirm(){dangerOpen.value=false; await run(dangerAction,dangerSuccess.value)}
async function readVersions(c:Channel){
  versionChannel.value=c
  versionList.value=await api<Version[] | null>('/api/channels/'+c.ID+'/versions') || []
}
async function history(c:Channel){
  versionTrigger.value=activeControl()
  await run(async()=>{await readVersions(c);versionOpen.value=true})
}
async function versionWrite(c:Channel,path:string,method:string,body?:unknown){
  await api('/api/channels/'+c.ID+'/'+path,method,body)
  await load();await readVersions(channels.value.find(ch=>ch.ID===c.ID)||c)
}
function moveRule(i:number,offset:number){const result=rules.value.splice(i,1)[0];if(result)rules.value.splice(i+offset,0,result)}
async function saveRules(){await run(async()=>{await api('/api/rules','PUT',{Rules:rules.value});await load()},'规则和顺序已保存。')}
async function addRuleset(){await run(async()=>{await api('/api/rulesets','POST',ruleset.value);ruleset.value={Name:'',URL:'',SHA256:'',License:'',Policy:'PROXY'};await load()},'规则集已验证并保存。')}
async function explain(){await run(async()=>{
  hit.value=undefined
  const host=explainHost.value,id=explainChannel.value
  const result=await api<Inquiry>('/api/explain?'+new URLSearchParams({host,id}))
  if(host===explainHost.value&&id===explainChannel.value)hit.value=result
})}
const chainChoices=computed(()=>nodes.value.filter(n=>!n.Reason && ['ss','trojan','vmess','vless'].includes(n.Protocol) && (!draft.value.Group || n.Source===draft.value.Group)))
watch(()=>draft.value.Group,()=>{if(!chainChoices.value.some(n=>n.ID===draft.value.Entry))draft.value.Entry='';if(!chainChoices.value.some(n=>n.ID===draft.value.Exit))draft.value.Exit=''})
const incompleteChain=computed(()=>Boolean(draft.value.Entry)!==Boolean(draft.value.Exit))
function focusMain(){document.getElementById('main-content')?.focus()}
function changePage(tab:string|number){
 const key=String(tab)
 if(!Object.hasOwn(pages,key))return
 if(key!==page.value && key==='ops')feed.value=undefined
 page.value=key;message.value='';error.value=''
 if(location.hash!=='#'+key)window.location.hash=key
 window.scrollTo(0,0)
}
</script>

<template>
  <a class="skip" href="#main-content" @click.prevent="focusMain">跳到主要内容</a>
  <header class="topbar">
    <a href="/" class="brand" aria-label="MagicHub 首页"><img class="wordmark light" src="/brand/logo-light.svg" alt="MagicHub"><img class="wordmark dark" src="/brand/logo-dark.svg" alt="MagicHub"></a>
    <div class="top-actions"><button id="theme-toggle" type="button" :aria-label="themeAction" :title="themeAction" @click="toggleTheme"><HubIcon :name="theme==='dark'?'sun':'moon'"/></button><button v-if="authenticated" class="plain" :disabled="busy" @click="logout">退出登录</button></div>
  </header>
  <main id="main-content" tabindex="-1">
    <div v-if="authenticated && !initial && !editor && !dangerOpen && !versionOpen && !usageOpen && !copyOpen && (busy || error || message)" class="feedback-wrap"><p v-if="error" class="feedback error" role="alert">{{ error }}</p>
    <p v-else class="feedback" role="status" aria-live="polite">{{ message || (busy && !initial ? '正在处理…' : '') }}</p><button v-if="!busy" aria-label="关闭提示" class="icon-btn" @click="message='';error=''"><HubIcon name="close"/></button></div>
    <section v-if="initial" class="login panel"><h1>正在连接 MagicHub…</h1></section>
    <section v-else-if="connectionFailed" class="login panel"><h1>无法打开工作台</h1><p role="alert">{{ error }}</p><button class="primary" @click="enter">重试连接</button></section>
    <form v-else-if="!authenticated" class="login panel" @submit.prevent="login">
      <div class="login-symbol"><HubIcon name="lock"/></div>
      <h1>{{ setup ? '设置管理员密码' : '登录 MagicHub' }}</h1>
      <label v-if="setup">一次性设置码<input v-model="token" required autocomplete="one-time-code" aria-describedby="setup-help"></label>
      <p v-if="setup" id="setup-help" class="field-help">从部署终端获取设置码，15 分钟内有效。</p>
      <label>{{ setup ? '新密码' : '密码' }}<input v-model="password" :type="showPassword?'text':'password'" required :autocomplete="setup ? 'new-password' : 'current-password'" :aria-describedby="setup ? 'password-help' : undefined"></label>
      <p v-if="setup" id="password-help" class="field-help">{{ passwordHint }}</p>
      <label class="checkbox"><input type="checkbox" v-model="showPassword">显示密码</label>
      <p v-if="error" role="alert" class="error">{{ error }}</p>
      <button class="primary" :disabled="busy">{{ busy ? '正在提交…' : setup ? '设置密码并登录' : '登录' }}</button>
    </form>
    <TabsRoot v-else class="workspace" :orientation="navOrientation" :model-value="page" @update:model-value="changePage">
      <TabsList class="nav" aria-label="主导航">
        <TabsTrigger v-for="(name,key) in pages" :key="key" :value="key"><HubIcon :name="key"/><span>{{ name }}</span></TabsTrigger>
      </TabsList>

      <TabsContent value="configs" class="section">
        <div class="heading"><h1>设备配置</h1><span class="pill">{{ eligibleCount }} 个节点可用于代理</span></div>
        <p v-if="!sources.length" class="notice">还没有节点来源。 <button class="link" @click="openEditor('add',$event)">添加来源</button></p>
        <p v-else-if="!nodes.length" class="notice">还没有导入节点。 <button class="link" @click="sourceView='list';changePage('sources')">查看同步结果</button></p>
        <p v-else-if="!eligibleCount" class="notice">暂时没有节点可用于代理。 <button class="link" @click="sourceView='nodes';changePage('sources')">测试节点或查看原因</button></p>
        <fieldset class="device-picker" :disabled="busy">
          <legend>选择设备</legend>
          <div class="device-options">
            <label v-for="p in devices.filter(x=>x.ID!=='openclash-full')" :key="p.ID" class="device-option">
              <input v-model="deviceFamily" type="radio" name="device" :value="p.ID" :aria-label="p.Name+'，查看配置'" @change="error='';message=''" aria-controls="device-configs">
              <span class="device-choice"><HubIcon :name="p.ID"/><span><small>{{ p.platform==='家庭路由器'?'路由器':p.platform }}</small><strong>{{ p.app }}</strong></span></span>
            </label>
          </div>
        </fieldset>
        <section v-if="device" id="device-configs" class="panel config-list" aria-labelledby="config-heading">
          <div class="heading">
            <div><h2 id="config-heading">{{ device.app }} 配置</h2><p>{{ device.Target==='nodes' ? 'Mihomo 纯节点 · 配合自有模板使用' : device.format+' · 按应用分流，故障时自动切换' }}</p></div>
            <button id="new-address" class="secondary" :disabled="busy" @click="openEditor('custom',$event)"><HubIcon name="add"/>新建地址</button>
          </div>
          <label v-if="deviceFamily==='openclash'">路由器订阅<select v-model="selectedDevice" :disabled="busy"><option value="openclash">仅节点 · 使用自己的模板</option><option value="openclash-full">完整配置 · 使用 MagicHub 分流</option></select></label>
          <details :key="device.ID" class="advanced device-guide"><summary>如何导入</summary>
            <p>{{ device.Help }}</p><ol v-if="device.ID==='linux'"><li>保存为 <code>config.yaml</code>，运行 <code>mihomo -t -f config.yaml</code> 检查。</li><li>运行 <code>mihomo -f config.yaml</code> 启动。</li></ol>
          </details>
          <button v-if="device.Target!=='nodes'" class="link" @click="rulesView='templates';changePage('rules')">编辑设备模板</button>
          <ul class="config-rows">
            <li v-for="c in activeConfigs" :key="c?.Name ? c.ID : device.ID+'-default'" class="config-row">
              <div><strong>{{ c?.Name || '默认配置' }}</strong>
                <p>{{ !c ? '复制时会生成地址' : c.Ready ? '可下载 · '+(c.Count ?? 0)+' 个节点' : '暂无可下载的配置' }}{{ c?.Hold ? ' · 已暂停自动更新' : '' }}</p>
                <p v-if="c?.Ready && !c.Count">当前没有可用的代理节点。</p>
              </div>
              <div class="actions">
                <button class="primary copy-config" :aria-label="device.app+(device.Target==='nodes'?'：复制纯节点地址':'：复制配置地址')" :disabled="busy || (!!c && !c.URL)" @click="c ? c.URL && copyValue(c.URL,c.Ready) : issue(device.ID)"><HubIcon name="copy"/>复制地址</button>
                <a v-if="c?.Ready && c.URL" class="button" :href="c.URL" download :aria-label="device.app+'：下载 YAML 文件'">下载</a>
              </div>
              <details v-if="c" class="config-tools"><summary>更多操作</summary><div class="actions">
                <button v-if="c.Ready" :disabled="busy" @click="showUsage(c,$event)">使用记录</button>
                <button :disabled="busy" @click="history(c)">版本记录</button>
                <button class="danger" :disabled="busy" @click="ask('撤销地址',`撤销「${configName(c)}」后，此地址不能再下载配置或规则。设备上已导入的配置需手动删除。`,async()=>{await api('/api/channels/'+c.ID,'DELETE');await load()},'地址已撤销。')">撤销地址</button>
              </div></details>
            </li>
          </ul>
          <details v-if="revokedConfigs.length" :key="device.ID+'-revoked'" class="revoked-configs"><summary>已撤销的地址（{{ revokedConfigs.length }}）</summary><ul><li v-for="c in revokedConfigs" :key="c.ID">{{ c.Name || '默认配置' }} · {{ c.ID.slice(0,6) }}</li></ul></details>
        </section>
      </TabsContent>

      <TabsContent value="sources" class="section">
        <div class="heading"><h1>来源与节点</h1><button id="new-source" class="primary" :disabled="busy || !!pushSecret" @click="openEditor('add',$event)"><HubIcon name="add"/>添加来源</button></div>
        <TaskSwitch v-model="sourceView" label="资产视图" :options="{list:'我的来源',nodes:'节点测试'}"/>

        <aside v-if="pushSecret" class="notice stack"><h2>VPS 推送密钥只显示一次</h2><label>推送地址<input readonly :value="`${origin}/push/${pushId}`"></label><label>Bearer 密钥<input readonly :value="pushSecret"></label><p>用 POST 发送 JSON。填入 <code>Sequence</code>（递增整数）、<code>At</code>（UTC RFC 3339）和 <code>Content</code>（节点链接或 YAML）。</p><button @click="pushSecret=''">收起密钥</button></aside>
        <div v-if="sourceView==='list'" class="panel">
          <div class="heading"><h2>我的来源 <small>{{ sources.length }}</small></h2><button class="plain" :disabled="busy" @click="run(()=>load(),'已刷新来源列表。')">刷新</button></div><p v-if="!sources.length">暂无来源。</p>
          <div v-for="s in sources" :key="s.ID" class="row">
            <div><strong>{{ s.Name }}</strong><p>{{ kinds[s.Kind] }} · <button v-if="s.Count" class="link source-count" :aria-label="s.Name+'：查看 '+s.Count+' 个节点'" @click="showSourceNodes(s.ID)">{{ s.Count }} 个节点</button><template v-else>尚无节点</template><template v-if="s.Count && s.Kind!=='wireguard'"> · {{ sourceCounts[s.ID]?.ready || 0 }} 个可用 · {{ sourceCounts[s.ID]?.untested || 0 }} 个待测</template></p><p v-if="s.RetryAt.startsWith('0001')">{{ plain(s.Status) }}</p><SourceIssueDialog v-else failure :source="s.Name" :kind="s.Kind" :reason="s.Status" :count="s.Count" :checked="date(s.Checked)" :retry="date(s.RetryAt)"/><p v-if="!s.Checked.startsWith('0001')">最近同步：{{ date(s.Checked) }}<template v-if="!s.RetryAt.startsWith('0001') && s.Kind==='subscription'"> · 下次重试不早于 {{ date(s.RetryAt) }}</template></p>
              <div v-if="s.Excluded" class="issue-links"><SourceIssueDialog v-for="(n,reason) in s.Excluded" :key="reason" :source="s.Name" :kind="s.Kind" :reason="reason" :count="n" :items="s.Issues?.[reason]" :checked="date(s.Checked)"/></div>
            </div>
            <div class="actions"><button v-if="s.Kind!=='vps'" :disabled="busy" @click="sync(s.ID)">立即同步</button><button v-if="s.Kind!=='vps'" :disabled="busy" @click="editSource(s.ID,$event)">{{ s.Kind==='subscription' ? '更换地址' : '编辑节点' }}</button>
              <button class="danger" :disabled="busy" @click="ask('移除来源',`移除「${s.Name}」后，MagicHub 不再提供该来源的节点。请在设备上手动删除已下载的内容。`,async()=>{await api('/api/sources/'+s.ID,'DELETE');if(probeScope===s.ID)probeScope='';await load();if(settings.GroupSource===s.ID)settings.GroupSource=data!.Settings.GroupSource},'来源已移除。')">移除来源</button>
            </div>
          </div>

        </div>
        <div v-else class="panel">
          <div class="heading"><div><h2>节点测试</h2><p>展开节点可看测试结果，以及未加入代理组的原因。</p></div></div>
          <div class="fields"><label>搜索节点<input v-model="search" type="search" placeholder="名称、地区或协议"></label>
            <label>测试来源<select v-model="probeScope"><option value="">所有来源</option><option v-for="s in sources" :key="s.ID" :value="s.ID">{{ s.Name }}</option></select></label>
            <button class="primary" :disabled="busy || !nodes.some(n=>n.Protocol!=='wireguard' && (!probeScope || n.Source===probeScope))" @click="probe()">测试节点</button>
          </div>
          <label class="checkbox"><input v-model="excludedOnly" type="checkbox">只看未入组节点</label>
          <p class="field-help">每次最多测试所选来源的 {{ data?.Settings.Budget ?? 20 }} 个节点。搜索和筛选不会改变测试范围。</p>
          <p v-if="!visibleNodes.length">{{ nodes.length ? '没有匹配的节点。' : '同步来源后，这里会显示节点。' }} <button v-if="search || excludedOnly || probeScope" class="link" @click="search='';excludedOnly=false;probeScope=''">清除筛选</button></p>
          <details v-for="n in pageNodes" :key="n.ID" class="asset">
            <summary><strong>{{ n.Name }}</strong><span>{{ n.Protocol }} · {{ n.Reason ? plain(n.Reason) : '已加入代理组' }}</span></summary>
            <p>来源：{{ sourceName(n.Source) }} · 编号：{{ n.ID.slice(0,6) }}</p>
            <p v-if="n.Protocol!=='wireguard'">{{ plain(n.Evidence.Status || '未测试') }} · 出口地区：{{ n.Evidence.ExitRegion || '未知' }}{{ n.Evidence.ExitFamily ? '（'+n.Evidence.ExitFamily+'）' : '' }}<template v-if="!n.Evidence.Checked.startsWith('0001')"> · {{ date(n.Evidence.Checked) }} 测试</template><template v-if="!n.Evidence.Until.startsWith('0001')"> · 有效至 {{ date(n.Evidence.Until) }}</template></p>
            <p v-if="n.Evidence.LastFailure">上次测试未通过：{{ n.Evidence.LastFailure }}</p>
            <p v-if="n.Protocol!=='wireguard'">{{ plain(n.ObservedBy) }}</p>
            <div v-if="data?.Settings.ServiceProbe && n.Protocol!=='wireguard'" class="stack">
              <p>Wikipedia 首页：{{ validUntil(n.Evidence.Service.ReachableUntil) ? '可访问' : (n.Evidence.Service.Status ? '结果未知或已过期' : '未测试') }}。设备测试：{{ validUntil(n.Evidence.Service.QualifiedUntil) ? '已确认，有效至 '+date(n.Evidence.Service.QualifiedUntil) : '未确认或已过期' }}。</p>
              <div class="actions"><button v-if="validUntil(n.Evidence.Service.ReachableUntil)" :disabled="busy" @click="ask('确认设备测试通过','在设备上只使用这个节点，打开 Wikipedia 后再确认。',()=>receipt(n.ID,true),'已记录设备测试结果。')">标记可访问</button>
              <button v-if="validUntil(n.Evidence.Service.QualifiedUntil)" :disabled="busy" @click="run(()=>receipt(n.ID,false),'已撤销设备测试结果。')">清除标记</button></div>
            </div>
            <p v-if="n.StashReason">{{ plain(n.StashReason) }}</p>
            <p v-if="n.Reused">同一出口的其他节点可以访问 Wikipedia（{{ date(n.Reused.At) }} 测得，有效至 {{ date(n.Reused.Until) }}）。此结果仅供参考，不计入本节点的测试或入组条件。</p>
            <p v-for="p in n.Points" :key="p.Point">{{ p.Point }} 的测试：{{ p.Reachable ? '可达，地区 '+p.Region : '未测到可达' }}（{{ date(p.At) }}）。结果不影响入组。</p>
            <template v-if="n.Protocol==='wireguard'"><p>{{ plain(n.WireGuardReason) || '隧道只覆盖指定网段，不更改默认路由。导入前请核对设备设置。' }}</p>
              <button v-if="!n.WireGuardReason" :disabled="busy" @click="exportTunnel(n.ID)">下载隧道配置</button></template>
            <button v-if="n.Protocol!=='wireguard'" :disabled="busy" @click="probe(n.ID)">测试此节点</button>
          </details>
          <nav v-if="nodePages>1" class="actions" aria-label="节点分页"><button :disabled="nodePage===1" @click="nodePage--">上一页</button><span role="status">第 {{ nodePage }} / {{ nodePages }} 页 · {{ visibleNodes.length }} 个节点</span><button :disabled="nodePage===nodePages" @click="nodePage++">下一页</button></nav>
        </div>
      </TabsContent>

      <TabsContent value="rules" class="section">
        <h1>模板与规则</h1>
        <TaskSwitch v-model="rulesView" label="规则任务" :options="{edit:'我的规则',templates:'设备模板',lookup:'查规则',group:'代理组',external:'外部规则集'}"/>
        <DeviceTemplates v-if="rulesView==='templates' && data" :presets="data.Presets" :initial="selectedDevice" @published="run(()=>load())"/>
        <form v-if="rulesView==='group'" class="panel stack" @submit.prevent="run(async()=>{await api('/api/settings','PUT',settings);await load()},'代理组和测试设置已保存。')">
          <h2>代理组和自动测试</h2><p>通过连接测试的节点才会加入代理组。没有可用节点时，需要代理的连接会被拒绝。</p>
          <div class="fields"><label>允许的来源<select v-model="settings.GroupSource"><option value="">所有来源</option><option v-if="settings.GroupSource && !sources.some(s=>s.ID===settings.GroupSource)" :value="settings.GroupSource">原来源已移除（不再入组）</option><option v-for="s in sources" :key="s.ID" :value="s.ID">{{ s.Name }}</option></select></label>
            <label>允许的协议<select v-model="settings.GroupProtocol"><option value="">所有协议</option><option v-for="p in ['ss','trojan','vless','vmess','hysteria2']" :key="p">{{ p }}</option></select></label>
            <label>自动测试的来源<select v-model="settings.ProbeSource"><option value="">所有来源</option><option v-if="settings.ProbeSource && !sources.some(s=>s.ID===settings.ProbeSource)" :value="settings.ProbeSource">原来源已移除（暂停测试）</option><option v-for="s in sources.filter(s=>s.Kind!=='wireguard')" :key="s.ID" :value="s.ID">{{ s.Name }}</option></select></label>
            <label>常规复测间隔（分钟）<input v-model.number="settings.IntervalMinutes" type="number" min="5" max="1440" required></label>
            <label>每批最多测试<input v-model.number="settings.Budget" type="number" min="1" max="30" required></label>
          </div>
          <label class="checkbox"><input v-model="settings.ServiceProbe" type="checkbox" aria-describedby="service-help">测试 Wikipedia 首页</label>
          <p id="service-help" class="field-help">每个节点多测一次 Wikipedia。要让规则使用「设备已验证」的节点，还需在设备上打开 Wikipedia，再回来标记。</p>
          <label class="checkbox"><input type="checkbox" v-model="settings.LimitPerInterval">每个间隔只测一批（节省流量）</label>
          <p class="field-help">共 {{ scheduledCount }} 个节点，每轮最多测试 {{ Math.min(scheduledCount,Math.max(0,settings.Budget || 0)) }} 个。{{ settings.LimitPerInterval ? '测完一批后等待下个间隔。' : '新节点自动分批测完；连接失败会复测。' }}</p>
          <div class="actions"><button class="primary" :disabled="busy || !dirtySettings">保存设置</button><template v-if="dirtySettings"><button type="button" :disabled="busy" @click="resetSettings">撤回更改</button><small>未保存</small></template></div>
        </form>
        <form v-if="rulesView==='edit'" class="panel stack" @submit.prevent="saveRules">
          <h2>我的规则</h2><p>从上往下匹配，第一条命中就生效。</p><details class="advanced"><summary>规则的优先顺序</summary><p>管理地址 → 我的规则 → 外部规则集 → 设备模板 → 默认代理。OpenClash 只下载节点，使用你模板里的规则。</p></details>
          <p v-if="!rules.length">还没有自定义规则。</p>
          <div v-for="(r,i) in rules" :key="i" class="fields rule">
            <label>匹配方式<select v-model="r.Kind"><option v-for="(label,kind) in ruleTypes" :key="kind" :value="kind">{{ label }}</option></select></label>
            <label>{{ r.Kind.startsWith('DOMAIN') ? '域名' : '网段' }}<input v-model.trim="r.Value" required :placeholder="r.Kind.startsWith('DOMAIN') ? 'example.com' : r.Kind==='IP-CIDR6' ? '2001:db8::/32' : '192.0.2.0/24'"></label>
            <label>如何连接<select v-model="r.Policy"><option v-for="(label,p) in policies" :key="p" :value="p">{{ label }}</option><optgroup label="基础模板策略"><option v-for="p in data?.BasePolicies" :key="p" :value="p">{{ p }}</option></optgroup></select></label>
            <div class="actions"><button type="button" :disabled="i===0" @click="moveRule(i,-1)">上移</button><button type="button" :disabled="i===rules.length-1" @click="moveRule(i,1)">下移</button><button type="button" @click="rules.splice(i,1)">删除规则</button></div>
          </div>
          <div class="actions"><button type="button" @click="rules.push({Kind:'DOMAIN',Value:'',Policy:'PROXY'})">添加规则</button><button class="primary" :disabled="busy || !dirtyRules">保存规则</button><template v-if="dirtyRules"><button type="button" :disabled="busy" @click="resetRules">撤回更改</button><small>未保存</small></template></div>
        </form>
        <form v-if="rulesView==='lookup'" class="panel stack" @submit.prevent="explain">
          <h2>查询域名或 IP 的规则</h2><div class="fields">
            <label>域名或 IP<input v-model.trim="explainHost" required placeholder="example.com"></label>
            <label>配置<select v-model="explainChannel"><option value="">默认完整配置</option><option v-for="c in channels.filter(c=>!c.Revoked && c.Preset!=='openclash')" :key="c.ID" :value="c.ID">{{ configName(c) }}</option></select></label>
          </div><button :disabled="busy">查询</button>
          <div v-if="hit" class="notice" role="status">
            <p><strong>连接结果：{{ policies[hit.Action] || hit.Action }}</strong></p>
            <p>匹配的规则：{{ ruleLayers[hit.Layer] || hit.Layer }} <code>{{ hit.Rule }}</code></p>
            <p v-if="data?.BasePolicies?.includes(hit.Policy)">策略：{{ hit.Policy }}。按默认选择和所填域名或 IP 预估；设备的手动选择、端口和 DNS 结果可能改变实际路径。</p><p v-else-if="hit.Policy!==hit.Action">{{ hit.Policy==='CHAIN' ? '规则要求两跳代理，但未设置两跳，或节点不符合条件。' : `规则要求${policies[hit.Policy] || hit.Policy}，但没有符合条件的节点。` }}</p>
            <p>代理组：{{ hit.Candidates }} 个节点</p>
          </div><p class="field-help">按当前保存的规则判断。设备上的旧配置或暂停更新的版本可能不同。</p>
        </form>
        <div v-if="rulesView==='external'" class="panel stack"><h2>导入外部规则集</h2>
          <p>导入后，设备从 MagicHub 下载规则。</p><details class="advanced"><summary>文件要求</summary><p>请使用允许再分发的经典 YAML 规则集，文件需包含 <code>payload</code>。更新时先导入新版，再撤销旧版。</p></details>
          <form class="stack" @submit.prevent="addRuleset">
            <div class="fields"><label>名称<input v-model="ruleset.Name" required></label><label>规则集地址（HTTPS）<input v-model="ruleset.URL" required type="url"></label>
              <label>文件校验值（SHA-256）<input v-model.trim="ruleset.SHA256" minlength="64" maxlength="64" required></label><label>许可证名称<input v-model.trim="ruleset.License" required></label>
              <label>如何连接<select v-model="ruleset.Policy"><option v-for="(label,p) in policies" :key="p" :value="p">{{ label }}</option><optgroup label="基础模板策略"><option v-for="p in data?.BasePolicies" :key="p" :value="p">{{ p }}</option></optgroup></select></label>
            </div><button class="primary" :disabled="busy">验证并导入</button>
          </form>
          <div v-for="s in data?.RuleSets" :key="s.ID" class="row"><p>{{ s.Name }} · {{ s.License }} · {{ policies[s.Policy] || s.Policy }} · {{ s.SHA256.slice(0,12) }}</p><button class="danger" :disabled="busy" @click="ask('撤销规则集',`引用「${s.Name}」的配置版本也会被撤销。`,async()=>{await api('/api/rulesets/'+s.ID,'DELETE');await load()},'规则集已撤销。')">撤销规则集</button></div>
        </div>
      </TabsContent>

      <TabsContent value="ops" class="section">
        <div class="heading"><h1>运行记录</h1><span>站点版本：<code>{{ data?.Revision?.slice(0,12) }}</code></span></div>
        <TaskSwitch v-model="opsView" label="运维任务" :options="{events:'操作记录',tools:'工具与密钥'}"/>
        <section v-if="data?.Alerts?.length" class="panel stack"><h2>故障与恢复</h2>
          <div v-for="a in data.Alerts" :key="a.Kind" class="row"><div><strong>{{ a.Active ? incidentNames[a.Kind] : '已恢复：'+incidentNames[a.Kind] }}</strong>
            <p>{{ date(a.Changed) }}{{ a.Active && a.Kind!=='probe' ? ' · 影响 '+a.Count+(a.Kind==='sync'?' 个来源':' 个配置') : '' }}</p></div>
            <button v-if="a.Active" class="link" @click="openIncident(a.Kind)">{{ a.Kind==='delivery'?'查看配置':a.Kind==='sync'?'查看来源':'查看节点' }}</button>
          </div></section>
        <div v-if="opsView==='events'" class="panel stack"><h2>最近操作</h2>
          <div v-for="(e,i) in feed?.Events" :key="i" class="row"><div><strong>{{ plain(e.Action) }}</strong><p v-if="e.Detail">{{ eventDetail(e.Detail) }}</p></div><time :datetime="e.At">{{ date(e.At) }}</time></div>
          <p v-if="feed && !feed.Events.length">暂无运行记录。</p>
          <div class="actions"><button v-if="feed && feed.Total>20" :disabled="busy || !feed || feed.Page<=1" @click="run(()=>loadEvents(feed!.Page-1))">上一页</button><span v-if="feed && feed.Total>20">第 {{ feed.Page }} 页</span><button v-if="feed && feed.Total>20" :disabled="busy || !feed || feed.Page*20>=feed.Total" @click="run(()=>loadEvents(feed!.Page+1))">下一页</button><button :disabled="busy" @click="run(()=>loadEvents())">刷新</button><button class="danger" :disabled="busy" @click="ask('清空运行记录','将删除操作记录。配置、节点和版本会保留。',async()=>{await api('/api/events','DELETE');await loadEvents()},'运行记录已清空。')">清空记录</button></div>
        </div>
        <details v-if="opsView==='tools'" class="panel"><summary>从另一台设备测试</summary>
          <p>用另一台可信设备测试指定节点。测试凭据只能提交该节点的结果，不能读取订阅。结果不影响入组。</p>
          <form class="stack" @submit.prevent="addPoint"><div class="fields">
            <label>名称<input v-model="pointForm.Name" required placeholder="例如：蜂窝网络"></label>
            <label>要测试的节点<select v-model="pointForm.Asset" required><option value="">请选择节点</option><option v-for="n in nodes.filter(n=>n.Protocol!=='wireguard')" :key="n.ID" :value="n.ID">{{ n.Name }} · {{ n.ID.slice(0,6) }}</option></select></label>
          </div><button class="primary" :disabled="busy || !!pointSecret || !nodes.some(n=>n.Protocol!=='wireguard')">生成测试密钥</button><p v-if="!nodes.some(n=>n.Protocol!=='wireguard')" class="field-help">先添加并同步一个代理节点，再生成测试密钥。</p></form>
          <div v-if="pointSecret" class="notice stack"><label>结果提交地址<input readonly :value="pointSecret.URL"></label><label>Bearer 密钥（只显示一次）<input readonly :value="pointSecret.Token"></label>
            <p>在另一台设备选用该节点，再运行仓库中的 <code>tools/point-report.py</code>。终端会隐藏输入的密钥。</p><button @click="pointSecret=undefined">收起密钥</button>
          </div>
          <div v-for="p in data?.Points" :key="p.ID" class="row"><p>{{ p.Name }} · 节点 {{ p.Asset.slice(0,6) }}</p><button :disabled="busy" class="danger" @click="ask('撤销测试地址',`撤销「${p.Name}」后，该地址无法提交结果，已有结果也不会显示。`,async()=>{await api('/api/probe-points/'+p.ID,'DELETE');await load()},'测试地址已撤销。')">撤销测试地址</button></div>
        </details>
        <details v-if="opsView==='tools'" class="panel"><summary>Agent 只读访问</summary><div class="stack"><p>Agent 可读取来源和节点状态，不会看到订阅地址或节点凭据。它不能下载配置或修改规则。</p>
          <div class="actions"><button :disabled="busy || !!agentSecret" @click="ask('生成 Agent 密钥','旧密钥会立即失效。新密钥只显示一次。',async()=>{agentSecret=(await api<{Token:string}>('/api/agent-token','POST')).Token},'密钥已生成。请现在保存。')">生成新密钥</button><button class="danger" :disabled="busy" @click="ask('撤销 Agent 密钥','撤销后，Agent 将无法读取来源和节点状态。',async()=>{await api('/api/agent-token','DELETE');agentSecret=''},'Agent 密钥已撤销。')">撤销密钥</button></div>
          <template v-if="agentSecret"><p><code>GET /agent/v1/status</code></p><label>Bearer 密钥<input readonly :value="agentSecret"></label><button @click="agentSecret=''">收起密钥</button></template>
        </div></details>
      </TabsContent>
    </TabsRoot>
  </main>
  <footer>MagicHub</footer>

  <EditSheet :open="authenticated && editor==='add'" title="添加来源" description="订阅地址、节点链接和 WireGuard 配置会在添加后同步。" :busy="busy" :error="error" :trigger="editorTrigger" @close="closeEditor();error='';message=''">
            <form class="stack" @submit.prevent="addSource">

          <div class="fields"><label>名称<input v-model="sourceForm.Name" required maxlength="70" placeholder="例如：我的订阅"></label>
            <label>来源类型<select v-model="sourceForm.Kind" @change="sourceForm.Input=''"><option v-for="(label,key) in kinds" :key="key" :value="key">{{ label }}</option></select></label>
          </div>
          <label v-if="sourceForm.Kind==='subscription'">订阅地址<input v-model="sourceForm.Input" required type="password" autocomplete="off" placeholder="粘贴 HTTPS 订阅地址"></label>
          <template v-else-if="sourceForm.Kind!=='vps'">
            <label>节点内容<textarea v-model="sourceForm.Input" required rows="4" placeholder="粘贴节点链接或含 proxies 的 YAML"></textarea></label>
            <label>也可上传文件<input ref="fileField" type="file" accept=".yaml,.yml,.txt" @change="uploadFile"></label>
          </template>
          <p v-else>添加后会显示推送地址和密钥。请立即保存。</p>
          <div class="actions"><button type="button" :disabled="busy" @click="closeEditor();error='';message=''">取消</button><button class="primary" :disabled="busy">添加来源</button></div>
        </form>
  </EditSheet>
  <EditSheet :open="authenticated && editor==='edit'" :title="'修改 '+(editingSource?.Name || '来源')" description="保存后会重新同步此来源。" :busy="busy" :error="error" :trigger="editorTrigger" @close="closeEditor();error='';message=''">
              <form v-if="editingSource" class="stack edit-source" @submit.prevent="updateSource">

            <label v-if="editingSource.Kind==='subscription'">新订阅地址<input ref="replacementField" v-model="changeInput" required type="password" autocomplete="off" placeholder="粘贴 HTTPS 订阅地址"></label>
            <label v-else>新节点内容<textarea ref="replacementField" v-model="changeInput" required rows="3" autocomplete="off"></textarea></label>
            <div class="actions"><button class="primary" :disabled="busy">保存并同步</button><button type="button" :disabled="busy" @click="closeEditor();error='';message=''">取消</button></div>
          </form>
  </EditSheet>
  <EditSheet :open="authenticated && editor==='custom'" title="新建独立地址" description="为一台设备创建地址。撤销这个地址不会影响其他设备。" :busy="busy" :error="error" :trigger="editorTrigger" @close="closeEditor();error='';message=''">
    <form class="stack" @submit.prevent="issue(draft.Preset,true)">

            <div class="fields">
              <label>名称<input v-model="draft.Name" placeholder="例如：客厅网关" required maxlength="60"></label>
              <label>设备或应用<select v-model="draft.Preset" @change="draft.Entry='';draft.Exit=''"><option v-for="p in data?.Presets" :key="p.ID" :value="p.ID">{{ p.Name }}</option></select></label>
              <label>节点来源<select v-model="draft.Group"><option value="">所有来源</option><option v-for="s in sources" :key="s.ID" :value="s.ID">{{ s.Name }}</option></select></label>
              <label>节点名称格式<select v-model="draft.Display"><option value="original">名称 + 固定编号</option><option value="region">实测地区 + 名称 + 固定编号</option></select></label>
              <label v-if="draft.Preset!=='openclash'">自定义规则的 PROXY 组选节点方式<select v-model="draft.Strategy"><option value="fallback">故障时自动切换</option><option value="select">手动选择</option><option value="url-test">按延迟选择</option></select></label>
            </div>
            <details v-if="['windows','android','linux','openclash-full'].includes(draft.Preset)" class="advanced">
              <summary>两跳代理（可选）</summary>
              <p>选择流量依次经过的两个节点。只有设为「使用两跳代理」的规则会走这条路径。请在设备上测试整条路径。</p>
              <p v-if="chainChoices.length<2" class="field-help">当前可选节点不足两个。先测试节点，或改选其他来源。</p>
              <div v-else class="fields">
                <label>入口节点<select v-model="draft.Entry"><option value="">不设置</option><option v-for="n in chainChoices" :disabled="n.ID===draft.Exit" :key="n.ID" :value="n.ID">{{ n.Name }} · {{ n.ID.slice(0,6) }}</option></select></label>
                <label>出口节点<select v-model="draft.Exit"><option value="">不设置</option><option v-for="n in chainChoices" :disabled="n.ID===draft.Entry" :key="n.ID" :value="n.ID">{{ n.Name }} · {{ n.ID.slice(0,6) }}</option></select></label>
              </div>
            </details>
            <div class="actions"><button type="button" :disabled="busy" @click="closeEditor();error='';message=''">取消</button><span v-if="incompleteChain" role="status">请选择另一个节点，或将两项都设为「不设置」。</span><button class="primary" :disabled="busy || incompleteChain">创建并复制</button></div>
          </form>
  </EditSheet>
  <DialogRoot v-model:open="copyOpen" @update:open="v=>{if(!v)copy=''}">
    <DialogPortal><DialogOverlay class="overlay"/><DialogContent class="dialog" @close-auto-focus="e=>restoreControl(e,copyTrigger)"><DialogTitle>手动复制地址</DialogTitle><DialogDescription>浏览器无法自动复制。请手动复制下方的地址。</DialogDescription><p v-if="!copyReady">当前没有可下载的配置。可以先保存地址。</p><input ref="copyField" readonly aria-label="私人配置地址" :value="copy" @focus="copyField?.select()"><DialogClose>关闭</DialogClose></DialogContent></DialogPortal>
  </DialogRoot>
  <DialogRoot v-model:open="dangerOpen">
    <DialogPortal><DialogOverlay class="overlay"/><DialogContent class="dialog" @close-auto-focus="e=>restoreControl(e,dangerTrigger)"><DialogTitle>{{ dangerTitle }}</DialogTitle><DialogDescription>{{ dangerText }}</DialogDescription><div class="actions"><DialogClose>取消</DialogClose><button class="danger" @click="confirm">{{ dangerTitle }}</button></div></DialogContent></DialogPortal>
  </DialogRoot>
  <DialogRoot v-model:open="usageOpen">
    <DialogPortal><DialogOverlay class="overlay"/><DialogContent class="dialog usage-dialog" @close-auto-focus="e=>restoreControl(e,usageTrigger)">
      <div class="heading"><DialogTitle>使用记录</DialogTitle><DialogClose as-child><button class="icon-btn" aria-label="关闭使用记录"><HubIcon name="close"/></button></DialogClose></div>
      <DialogDescription>{{ usageChannel ? configName(usageChannel)+' · 当前版本' : '当前配置' }}</DialogDescription>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <p v-if="busy" role="status">正在更新…</p>
      <template v-else-if="usageChannel?.Ready && !error">
        <dl class="usage-steps">
          <div><dt>下载</dt><dd>{{ usageChannel.Receipt ? '已下载' : '暂无下载记录' }}</dd></div>
          <div><dt>导入设备</dt><dd>{{ ['imported','used'].includes(usageChannel.Receipt || '') ? '你已确认' : '未标记' }}</dd></div>
          <div><dt>代理可用</dt><dd>{{ usageChannel.Receipt==='used' ? '你已确认' : '未标记' }}</dd></div>
        </dl>
        <p class="field-help">下载由网站记录。导入和使用由你标记，跳过也能正常使用。</p>
        <p v-if="usageChannel.Receipt==='downloaded'">在设备上导入这份配置后，可标记为已导入。</p>
        <p v-if="usageChannel.Receipt==='imported' && usageChannel.Count">用这份配置成功访问需要代理的网站后，可标记为可用。</p>
        <div class="actions">
          <button v-if="usageChannel.Receipt==='downloaded'" class="primary" @click="recordUse(usageChannel,'imported')">标记已导入</button>
          <button v-if="usageChannel.Receipt==='imported' && usageChannel.Count" class="primary" @click="recordUse(usageChannel,'used')">标记可用</button>
          <button v-if="['used','imported'].includes(usageChannel.Receipt || '')" @click="recordUse(usageChannel,'downloaded')">清除标记</button>
        </div>
      </template>
      <p v-else-if="!error">当前没有可下载的版本。</p>
      <div class="actions"><button :disabled="busy" @click="run(()=>load())">刷新记录</button><span v-if="message && !busy && !error" role="status">{{ message }}</span></div>
    </DialogContent></DialogPortal>
  </DialogRoot>
  <DialogRoot v-model:open="versionOpen">
    <DialogPortal><DialogOverlay class="overlay"/><DialogContent class="dialog wide" @close-auto-focus="e=>restoreControl(e,versionTrigger)"><DialogTitle>版本记录</DialogTitle><DialogDescription>恢复旧版本会暂停这个地址的自动更新。依赖已过期或已撤销的版本无法恢复。</DialogDescription>
      <p v-if="error" class="error" role="alert">{{ error }}</p><p v-else-if="message" role="status">{{ message }}</p><p v-if="!versionList.length">还没有配置版本。</p>
      <div v-for="v in versionList" :key="v.ID" class="row"><div><strong>{{ v.Digest.slice(0,10) }} · {{ v.Active?'当前': '历史' }}</strong><p>{{ date(v.At) }} · {{ v.Revoked?'已撤销':v.Safe?'可用':'不可用' }}</p></div>
        <div v-if="versionChannel" class="actions">
          <button v-if="v.Safe&&!v.Active" :disabled="busy" @click="run(()=>versionWrite(versionChannel!,'rollback','POST',{Version:v.ID}),'已恢复旧版本，并暂停自动更新。')">恢复此版本</button>
          <button v-if="!v.Revoked" class="danger" :disabled="busy" @click="ask('撤销版本','撤销后，此版本无法下载，也不能再恢复。',async()=>{await versionWrite(versionChannel!,'versions/'+v.ID,'DELETE')},'版本已撤销。')">撤销版本</button>
        </div>
      </div>
      <div class="actions"><DialogClose>关闭</DialogClose><button v-if="versionChannel?.Hold" :disabled="busy" @click="run(()=>versionWrite(versionChannel!,'resume','POST'),'已恢复自动更新。')">恢复自动更新</button></div>
    </DialogContent></DialogPortal>
  </DialogRoot>
</template>
