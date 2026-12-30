import { createRouter, createWebHistory } from 'vue-router'
import { session, loadSession } from './api'
import { enterRoute, lastOrg } from './lib/project'

const page = (path, component, context, title, extra = {}) => ({ path, component, props: true, meta: { context, title }, ...extra })
const moved = (from, to) => ({ path: from, redirect: (r) => ({ path: to, query: r.query }) })

const routes = [
  { path: '/login', component: () => import('./pages/Login.vue'), meta: { public: true, bare: true } },

  page('/', () => import('./pages/Dashboard.vue'), 'home', 'Dashboard'),
  page('/orgs', () => import('./pages/Organizations.vue'), 'home', 'Organizations'),
  page('/projects', () => import('./pages/Projects.vue'), 'home', 'Projects'),
  // Runs of one project have a page of their own since 1.8; older links lead there.
  page('/runs', () => import('./pages/Runs.vue'), 'home', 'Runs', { beforeEnter: (to) => { const { project, ...query } = to.query; if (project) return { path: `/projects/${project}/runs`, query, replace: true } } }),

  page('/orgs/:org', () => import('./pages/Projects.vue'), 'org', 'Projects'),
  page('/orgs/:org/runs', () => import('./pages/Runs.vue'), 'org', 'Runs'),
  page('/orgs/:org/members', () => import('./pages/Members.vue'), 'org', 'Members'),
  page('/orgs/:org/connect', () => import('./pages/Connect.vue'), 'org', 'Connect CLI'),
  page('/orgs/:org/settings', () => import('./pages/OrganizationSettings.vue'), 'org', 'Organization settings'),

  page('/projects/:slug', () => import('./pages/ProjectOverview.vue'), 'project', 'Project'),
  page('/projects/:slug/collection', () => import('./pages/Collection.vue'), 'project', 'Collection'),
  page('/projects/:slug/runs', () => import('./pages/Runs.vue'), 'project', 'Runs'),
  page('/projects/:slug/settings', () => import('./pages/ProjectSettings.vue'), 'project', 'Project settings'),
  // No context: these pages tell the menu whose run it is, see showRun().
  page('/runs/:id', () => import('./pages/RunDetail.vue'), undefined, 'Run'),
  page('/tests/:id', () => import('./pages/TestDetail.vue'), undefined, 'Test'),

  { path: '/admin', redirect: '/admin/workers' },
  page('/admin/workers', () => import('./pages/Workers.vue'), 'admin', 'Workers'),
  page('/admin/cloud', () => import('./pages/Cloud.vue'), 'admin', 'Cloud'),
  page('/admin/cloud/image', () => import('./pages/CloudImage.vue'), 'admin', 'Server image'),
  page('/admin/cloud/settings', () => import('./pages/CloudSettings.vue'), 'admin', 'Cloud settings'),
  page('/admin/queue', () => import('./pages/Queue.vue'), 'admin', 'Queue'),
  page('/admin/service', () => import('./pages/Service.vue'), 'admin', 'Service'),
  page('/admin/users', () => import('./pages/Users.vue'), 'admin', 'Users'),
  page('/admin/settings', () => import('./pages/Settings.vue'), 'admin', 'Hub settings'),

  page('/user', () => import('./pages/Profile.vue'), 'user', 'Profile'),
  page('/user/password', () => import('./pages/Password.vue'), 'user', 'Password'),

  // Addresses from before the hub had organizations and an admin area.
  ...['/workers', '/cloud', '/cloud/image', '/cloud/settings', '/queue', '/service', '/settings'].map((p) => moved(p, '/admin' + p)),
  { path: '/connect', component: { render: () => null }, beforeEnter: async () => { const o = await lastOrg(); return o ? { path: `/orgs/${o.slug}/connect`, replace: true } : '/orgs' } },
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
  enterRoute(to)
  document.title = to.meta.title ? `${to.meta.title} · Chiperka Hub` : 'Chiperka Hub'
})
