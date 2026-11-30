<script setup lang="ts">
import { DialogRoot,DialogPortal,DialogOverlay,DialogContent,DialogTitle,DialogDescription } from 'reka-ui'
import HubIcon from './HubIcon.vue'
const props=defineProps<{open:boolean;title:string;description:string;busy:boolean;error:string;trigger:HTMLElement|null}>()
const emit=defineEmits<{close:[]}>()
function focusField(e:Event){
 const input=(e.target as HTMLElement|null)?.querySelector<HTMLElement>('input:not([readonly]), select, textarea')
 if(input){e.preventDefault();input.focus()}
}
function restore(e:Event){
 e.preventDefault()
 if(document.querySelector('[role=dialog][data-state=open]')) return
 const target=props.trigger?.isConnected?props.trigger:document.querySelector<HTMLElement>('.nav [aria-selected=true]')
 target?.focus()
}
</script>
<template>
 <DialogRoot :open="open" @update:open="v=>{if(!v&&!busy)emit('close')}"><DialogPortal>
  <DialogOverlay class="overlay"/><DialogContent class="dialog editor" @open-auto-focus="focusField" @pointer-down-outside.prevent @escape-key-down="e=>{if(busy)e.preventDefault()}" @close-auto-focus="restore">
   <div class="heading"><DialogTitle>{{ title }}</DialogTitle><button class="icon-btn" aria-label="取消并关闭" :disabled="busy" @click="emit('close')"><HubIcon name="close"/></button></div>
   <DialogDescription>{{ description }}</DialogDescription>
   <p v-if="error" class="notice error" role="alert">{{ error }}</p>
   <slot/>
  </DialogContent>
 </DialogPortal></DialogRoot>
</template>
