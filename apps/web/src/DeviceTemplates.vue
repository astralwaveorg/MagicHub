<script setup lang="ts">
import { ref, computed, watch } from 'vue'
type Draft={Text:string;Base:string}
type Preview={Active:number;Held:number;Nodes:number;Rules:number;Groups:number;RuleOrder:string[];Port:number}
const props=defineProps<{presets:{ID:string;Name:string;Target:string}[]; initial:string}>()
const emit=defineEmits<{published:[]}>()
const current=ref(props.initial==='openclash'?'stash':props.initial)
const saved=ref<Record<string,Draft>>({}), drafts=ref<Record<string,string>>({})
const text=computed({get:()=>drafts.value[current.value]??'',set:(v:string)=>{drafts.value[current.value]=v;preview.value=undefined;notice.value='';error.value=''}})
const preview=ref<Preview>(),busy=ref(false),error=ref(''),notice=ref('')
const example=computed(()=>(current.value==='stash'?'':'mixed-port: 7890\n')+'dns:\n  nameserver: [1.1.1.1]\nproxy-groups:\n  - name: 工作\n    type: select\n    proxies: [PROXY, VERIFIED]\nrules:\n  - DOMAIN-SUFFIX,example.org,工作\n')
async function request<T>(id:string,path='',method='GET',value?:unknown):Promise<T>{
 const r=await fetch('/api/templates/'+encodeURIComponent(id)+path,{method,headers:value?{'Content-Type':'application/json'}:{},body:value?JSON.stringify(value):undefined})
 const data=await r.json();if(!r.ok)throw Error(data.error||'请求失败');return data
}
function fail(e:unknown){error.value=e instanceof Error?e.message:'无法连接 MagicHub'}
async function load(id:string,force=false){
 preview.value=undefined;notice.value='';error.value=''
 if(saved.value[id]&&!force)return
 busy.value=true
 try{const d=await request<Draft>(id);saved.value[id]=d;drafts.value[id]=d.Text}
 catch(e){fail(e)}finally{busy.value=false}
}
watch(current,id=>load(id),{immediate:true})
async function submit(publish:boolean){
 const id=current.value, value=text.value, state=saved.value[id];if(!state)return
 busy.value=true;error.value='';notice.value=''
 try{
  const info=await request<Preview&{Base:string}>(id,publish?'':'/preview',publish?'PUT':'POST',{Text:value,Base:state.Base})
  if(publish){saved.value[id]={Text:value,Base:info.Base};preview.value=undefined;notice.value=info.Active?'模板已发布。设备下次更新时使用。':'模板已保存。新建此设备的配置时会使用。';emit('published')}
  else preview.value=info
 }catch(e){fail(e);preview.value=undefined}finally{busy.value=false}
}
async function readFile(ev:Event){const el=ev.target as HTMLInputElement,f=el.files?.[0];el.value='';if(!f)return;try{if(f.size>32768)throw Error('文件超过 32 KiB');text.value=await f.text()}catch(e){fail(e)}}
</script>
<template>
 <section class="panel stack" aria-label="设备模板">
  <h2>设备模板</h2>
  <p>修改手机和电脑的配置。OpenClash 继续用路由器上的模板。</p>
  <label>设备<select v-model="current" :disabled="busy"><option v-for="p in presets.filter(x=>x.Target!=='nodes')" :key="p.ID" :value="p.ID">{{ p.Name }}</option></select></label>
  <p v-if="busy" role="status">处理中…</p>
  <template v-if="saved[current]">
   <details class="advanced"><summary>模板可以改什么？</summary>
    <p>可以设置 DNS、增加手选代理组和域名或 IP 规则。Mihomo 还可以设置本机端口。节点由订阅提供。模板规则排在共享规则之后。</p>
    <pre class="template-example">{{ example }}</pre>
   </details>
   <label>模板内容<textarea v-model="text" :disabled="busy" rows="9" spellcheck="false" class="template-text" placeholder="留空使用内置模板，也可以粘贴 YAML。"></textarea></label>
   <div class="actions"><label class="upload">从文件读取<input type="file" accept=".yaml,.yml,text/yaml" :disabled="busy" @change="readFile"></label><button :disabled="busy || !!text" @click="text=example">填入示例</button><button :disabled="busy || !text" @click="text=''">使用内置模板</button></div>
   <p v-if="saved[current]?.Text!==text"><small>草稿尚未发布，现有地址仍可使用。</small></p>
   <div class="actions"><button class="secondary" :disabled="busy" @click="submit(false)">预览</button><button class="primary" :disabled="busy || !preview || saved[current]?.Text===text" @click="submit(true)">发布模板</button></div>
   <p v-if="preview" role="status">当前有 {{ preview.Nodes }} 个兼容的可用节点。模板添加 {{ preview.Groups }} 个组、{{ preview.Rules }} 条规则。发布后更新 {{ preview.Active }} 个地址；已暂停的 {{ preview.Held }} 个地址保持原版。</p>
  </template>
  <p v-if="error" role="alert" class="error">{{ error }} <button class="link" :disabled="busy" @click="load(current,true)">重新载入已保存模板</button></p>
  <details class="advanced" v-if="preview"><summary>查看实际规则顺序</summary><p v-if="preview.Port">本机端口：{{ preview.Port }}</p><ol><li v-for="(line,i) in preview.RuleOrder" :key="i"><code>{{ line }}</code></li></ol></details>
  <p v-if="notice" role="status">{{ notice }}</p>
 </section>
</template>
