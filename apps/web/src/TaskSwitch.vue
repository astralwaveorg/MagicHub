<script setup lang="ts">
defineProps<{label:string; options:Record<string,string>}>()
const selected=defineModel<string>({required:true})
</script>
<template><div class="tasks" role="group" :aria-label="label"><button v-for="(text,key) in options" :key="key" :data-task="key" :aria-pressed="selected===key" @click="selected=key">{{ text }}</button></div></template>
