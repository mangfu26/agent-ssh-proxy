import { createApp } from 'vue'
import { initTheme } from './lib/theme'
import App from './App.vue'
import router from './router'
import { bootstrapAuth } from './lib/auth'
import { initRealtime } from './lib/realtime'
import './styles/base.css'

initTheme()
bootstrapAuth()
initRealtime()

const app = createApp(App)
app.use(router)
app.mount('#app')
