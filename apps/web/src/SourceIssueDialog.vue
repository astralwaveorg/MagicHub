<script setup lang="ts">
import { computed, ref } from 'vue'
import { DialogRoot, DialogTrigger, DialogPortal, DialogOverlay, DialogContent, DialogTitle, DialogDescription, DialogClose } from 'reka-ui'
import HubIcon from './HubIcon.vue'
import { plain } from './copy'

type Item = { Position:number; Name?:string; Protocol?:string; SameAs?:number }
const p=defineProps<{source:string; kind:string; reason:string; count:number; checked:string; items?:Item[]; failure?:boolean; retry?:string}>()
const search=ref('')
const rows=computed(()=> (p.items || []).filter(i=>[i.Name,i.Protocol,String(i.Position)].join(' ').toLowerCase().includes(search.value.trim().toLowerCase())))
const advice=computed(()=>{
  if(p.failure){
    if (/上游 HTTP (401|403)/.test(p.reason)) return '请检查订阅是否已到期，或从服务商重新复制订阅地址。'
    if (/上游 HTTP 5|上游连接失败|DNS 查询/.test(p.reason)) return '来源暂时没有响应。可稍后再同步。'
    if (/网页|识别节点/.test(p.reason)) return '请从来源复制客户端使用的订阅地址，或检查上传的节点文件。'
    if (/OmniSub|转换分批/.test(p.reason)) return '转换服务未完成本次同步。请检查服务状态后重试。'
    if (/减少超过一半/.test(p.reason)) return '请向来源核对节点列表是否完整，再重新同步。'
    return '请核对来源内容。若下方列有未导入原因，可点开对应条目。'
  }
  if(p.reason==='来源内重复连接') return '这些条目的连接设置与前面的条目相同。每组只处理第一项，无需删除重复项。'
  if(p.reason==='服务器使用非公网地址') return '这些条目的服务器地址不能从公网使用。如果条目只是流量或到期提醒，可以忽略；如果要连接，请向来源索取公网节点。'
  if(/TLS.*验证|TLS.*校验/.test(p.reason)) return '这些节点要求关闭证书校验。请向来源索取能正常验证证书的节点。'
  if(/WireGuard.*专用来源/.test(p.reason)) return '请添加一个「WireGuard 隧道」来源，再导入这些条目。'
  if(/专用来源只接纳/.test(p.reason)) return '请用「节点链接或文件」导入普通代理节点。'
  if(/无法.*保留|不能保留|尚不支持|未支持|能力范围|支持范围/.test(p.reason)) return '请向来源索取兼容的节点或配置。MagicHub 会跳过无法完整转换的条目。'
  return '请按下方序号在来源中核对节点设置，修正后再同步。'
})
</script>
<template>
 <DialogRoot @update:open="search=''">
  <DialogTrigger as-child><button type="button" class="issue-link" :aria-label="source+'：'+plain(reason)+'，查看详情'">
    <span>{{ failure ? '同步失败：'+plain(reason) : '未导入 '+count+' 个：'+plain(reason) }}</span><HubIcon name="next"/>
  </button></DialogTrigger>
  <DialogPortal><DialogOverlay class="overlay"/><DialogContent class="dialog issue-dialog">
   <header class="heading"><DialogTitle>{{ plain(reason) }}</DialogTitle><DialogClose as-child><button class="icon-btn" aria-label="关闭详情"><HubIcon name="close"/></button></DialogClose></header>
   <DialogDescription>{{ source }} · {{ checked }}</DialogDescription>
   <p>{{ advice }}</p>
   <template v-if="failure">
    <p>{{ count ? '仍保留上次导入的 '+count+' 个节点。' : '这个来源还没有导入节点。' }}</p>
    <p v-if="retry && kind==='subscription'">下次重试：{{ retry }} 之后</p>
   </template>
   <template v-else>
    <strong>未导入的条目（{{ count }}）</strong>
    <p v-if="!items?.length">{{ kind==='vps'?'这次只记录了数量。下次推送后可查看条目。':'这次只记录了数量。重新同步后可查看条目。' }}</p>
    <template v-else>
     <label v-if="items.length>=8"><span class="sr-only">查找条目</span><input v-model="search" type="search" placeholder="按名称、协议或序号查找"></label>
     <ul v-if="rows.length" class="issue-entries" aria-label="未导入的条目" tabindex="0"><li v-for="i in rows" :key="i.Position">
       <span class="issue-pos">第 {{ i.Position }} 项</span><div><strong v-if="i.Name">{{ i.Name }}</strong><small v-if="i.SameAs">与第 {{ i.SameAs }} 项重复</small></div><small>{{ i.Protocol?.toUpperCase() }}</small>
     </li></ul>
     <p v-else role="status">没有匹配的条目。<button class="link" @click="search=''">清除搜索</button></p>
    </template>
   </template>
  </DialogContent></DialogPortal>
 </DialogRoot>
</template>
