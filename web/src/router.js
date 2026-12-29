import { createRouter, createWebHistory } from 'vue-router'
import { session, loadSession } from './api'
import { selectProject } from './lib/project'

const routes = [
  { path: '/login', component: () => import('./pages/Login.vue'), meta: { public: true, bare: true } },
  { path: '/', component: () => import('./pages/Dashboard.vue'), meta: { title: 'Dashboard' } },
  // Runs of one project have a page of their own since 1.8; older links lead there.
  { path: '/runs', component: () => import('./pages/Runs.vue'), meta: { title: 'Runs' }, beforeEnter: (to) => { const { project, ...query } = to.query; if (project) return { path: `/projects/${project}/runs`, query, replace: true } } },
  { path: '/runs/:id', component: () => import('./pages/RunDetail.vue'), props: true, meta: { title: 'Run' } },
  { path: '/tests/:id', component: () => import('./pages/TestDetail.vue'), props: true, meta: { title: 'Test' } },
  { path: '/queue', component: () => import('./pages/Queue.vue'), meta: { title: 'Queue' } },
  { path: '/cloud', component: () => import('./pages/Cloud.vue'), meta: { title: 'Cloud' } },
  { path: '/cloud/image', component: () => import('./pages/CloudImage.vue'), meta: { title: 'Server image' } },
  { path: '/cloud/settings', component: () => import('./pages/CloudSettings.vue'), meta: { title: 'Cloud settings' } },
  { path: '/workers', component: () => import('./pages/Workers.vue'), meta: { title: 'Workers' } },
  { path: '/projects', component: () => import('./pages/Projects.vue'), meta: { title: 'Projects' } },
  { path: '/projects/:slug', component: () => import('./pages/ProjectOverview.vue'), props: true, meta: { title: 'Project' } },
  { path: '/projects/:slug/collection', component: () => import('./pages/Collection.vue'), props: true, meta: { title: 'Collection' } },
  { path: '/projects/:slug/runs', component: () => import('./pages/Runs.vue'), props: true, meta: { title: 'Runs' } },
  { path: '/projects/:slug/settings', component: () => import('./pages/ProjectSettings.vue'), props: true, meta: { title: 'Project settings' } },
  { path: '/connect', component: () => import('./pages/Connect.vue'), meta: { title: 'Connect CLI' } },
  { path: '/service', component: () => import('./pages/Service.vue'), meta: { title: 'Service' } },
  { path: '/settings', component: () => import('./pages/Settings.vue'), meta: { title: 'Settings' } },
  { path: '/:pathMatch(.*)*', redirect: '/' },
]

export const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior: (to, from, saved) => saved || (to.path !== from.path ? { top: 0 } : undefined),
})

router.beforeEach(async (to) => {
  if (!session.loaded) await loadSession()
  if (!to.meta.public && !session.authenticated) return { path: '/login', query: { next: to.fullPath } }
  if (to.path === '/login' && session.authenticated) return { path: '/' }
})

router.afterEach((to) => {
  selectProject(to.params.slug)
  document.title = to.meta.title ? `${to.meta.title} · Chiperka Hub` : 'Chiperka Hub'
})
