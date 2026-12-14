import { createRouter, createWebHashHistory } from 'vue-router'
import { getToken } from './api/client'
import { captureTokenFromUrl } from './lib/auth'
import ConnectView from './views/ConnectView.vue'

// createWebHashHistory rewrites the raw location hash when it is constructed
// (e.g. "#token=..." becomes a route). Capture and strip the token before that
// so hash links from the server can log in reliably.
captureTokenFromUrl()

const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    {
      path: '/connect',
      name: 'connect',
      component: ConnectView,
      meta: { title: '连接服务', public: true },
    },
    {
      path: '/overview',
      name: 'overview',
      component: () => import('./views/OverviewView.vue'),
      meta: { title: '概览' },
    },
    {
      path: '/hosts',
      name: 'hosts',
      component: () => import('./views/HostsView.vue'),
      meta: { title: '主机' },
    },
    {
      path: '/credentials',
      name: 'credentials',
      component: () => import('./views/CredentialsView.vue'),
      meta: { title: '凭据' },
    },
    {
      path: '/terminals',
      name: 'terminals',
      component: () => import('./views/TerminalsView.vue'),
      meta: { title: '终端' },
    },
    {
      path: '/tasks',
      name: 'tasks',
      component: () => import('./views/TasksView.vue'),
      meta: { title: '任务' },
    },
    {
      path: '/tasks/:id',
      name: 'task-detail',
      component: () => import('./views/TaskDetailView.vue'),
      meta: { title: '任务详情' },
    },
    {
      path: '/audit',
      name: 'audit',
      component: () => import('./views/AuditView.vue'),
      meta: { title: '审计' },
    },
    {
      path: '/settings',
      name: 'settings',
      component: () => import('./views/SettingsView.vue'),
      meta: { title: '设置与接入' },
    },
    { path: '/', redirect: '/overview' },
    { path: '/:pathMatch(.*)*', redirect: '/overview' },
  ],
})

router.beforeEach((to) => {
  if (!to.meta.public && !getToken()) {
    return { name: 'connect', query: { next: to.fullPath } }
  }
  return true
})

export default router
