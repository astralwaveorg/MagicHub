<script setup lang="ts">
defineProps<{name:string}>()
const paths:Record<string,string>={
 configs:'M3 5h13v10H3z M7 19h6 M10 15v4 M18 9h4v11h-6v-3',
 sources:'M12 3l9 5-9 5-9-5z M3 12l9 5 9-5 M3 16l9 5 9-5',
 rules:'M4 5h5a3 3 0 0 1 3 3v8a3 3 0 0 0 3 3h5 M16 15l4 4-4 4 M12 10a5 5 0 0 1 5-5h3 M16 1l4 4-4 4',
 ops:'M4 3h16v18H4z M8 8h8 M8 12h5 M8 16h7',
 openclash:'M3 13h18v7H3z M6 13V5 M18 13V5 M6 17h1 M10 17h1',
 stash:'M8 2h8a2 2 0 0 1 2 2v16a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2z M10 18h4',
 windows:'M2 4h20v13H2z M12 17v3 M7 21h10',
 android:'M7 3h10a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z M9 7h6 M11 17h2',
 linux:'M2 4h20v16H2z M6 9l3 3-3 3 M12 15h5',
 next:'M9 5l7 7-7 7',add:'M12 5v14 M5 12h14',copy:'M8 8h12v13H8z M5 16H3V3h12v2',
 sun:'M12 2v2 M12 20v2 M2 12h2 M20 12h2 M4.9 4.9l1.45 1.45 M17.65 17.65l1.45 1.45 M4.9 19.1l1.45-1.45 M17.65 6.35l1.45-1.45 M16 12a4 4 0 1 0-8 0 4 4 0 0 0 8 0z',
 moon:'M20.2 14.1A8.5 8.5 0 0 1 9.9 3.8 8.6 8.6 0 1 0 20.2 14.1z',
 close:'M6 6l12 12 M18 6L6 18', lock:'M5 10h14v11H5z M8 10V7a4 4 0 1 1 8 0v3 M12 14v3',
}
</script>
<template><svg class="hub-icon" aria-hidden="true" focusable="false" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linejoin="round" stroke-linecap="round"><path :d="paths[name]"/></svg></template>
