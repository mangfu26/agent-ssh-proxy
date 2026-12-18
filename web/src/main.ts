import { createApp } from 'vue'
import App from './App.vue'
import router from './router'
import { bootstrapAuth } from './lib/auth'
import { initRealtime } from './lib/realtime'
import './styles/base.css'

bootstrapAuth()
initRealtime()

const app = createApp(App)
app.use(router)
app.mount('#app')
