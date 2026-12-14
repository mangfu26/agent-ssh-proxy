import { createApp } from 'vue'
import App from './App.vue'
import router from './router'
import { bootstrapAuth } from './lib/auth'
import './styles/base.css'

bootstrapAuth()

const app = createApp(App)
app.use(router)
app.mount('#app')
