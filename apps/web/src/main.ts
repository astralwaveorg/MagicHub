import { createApp } from 'vue'
import App from './App.vue'
import './style.css'

// Some browsers mark native selects as focus-visible even after a pointer click.
const root = document.documentElement
document.addEventListener('pointerdown', () => root.setAttribute('data-pointer-navigation', ''), { capture: true, passive: true })
document.addEventListener('keydown', (event) => {
  if (event.key === 'Tab') root.removeAttribute('data-pointer-navigation')
}, { capture: true })

createApp(App).mount('#app')
