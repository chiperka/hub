<script setup>
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Activity, ArrowLeft, Building2, ChevronsUpDown, Cloud, FolderKanban, Gauge, House, KeyRound, LayoutDashboard, Library, ListOrdered, LogOut, Menu, PlayCircle, Plug, Server, Settings, ShieldCheck, SlidersHorizontal, UserRound, Users, X } from 'lucide-vue-next'
import { api, session } from './api'
import { connected, refreshOn, startLive } from './live'
import { currentOrg, currentProject, loadOrgs, loadProjects, nav, orgs, project } from './lib/project'
import Toasts from './components/Toasts.vue'

const route = useRoute()
const router = useRouter()
const bare = computed(() => route.meta.bare)
const mobileOpen = ref(false)

watch(() => session.authenticated, (ok) => ok && startLive(), { immediate: true })
watch(() => route.fullPath, () => (mobileOpen.value = false))

// The menu depends on where you are; its heading says what it belongs to.
const menu = computed(() => {
  const back = { to: '/', label: 'Home' }
  switch (nav.kind) {
    case 'project': {
      const base = `/projects/${nav.project}`
      const org = currentOrg.value
      return {
        kind: 'Project', name: currentProject.value?.name || nav.project, icon: FolderKanban, tone: 'bg-indigo-500/15 text-indigo-300',
        back: org ? { to: `/orgs/${org.slug}`, label: org.name } : back,
        value: nav.project, others: (project.list || []).filter((p) => p.organization === org?.slug), path: '/projects/',
        items: [
          { to: base, label: 'Overview', icon: LayoutDashboard, exact: true },
          { to: `${base}/collection`, label: 'Collection', icon: Library },
          { to: `${base}/runs`, label: 'Runs', icon: PlayCircle, runs: true },
          { to: `${base}/settings`, label: 'Settings', icon: SlidersHorizontal },
        ],
      }
    }
    case 'org': {
      const base = `/orgs/${nav.org}`
      return {
        kind: 'Organization', name: currentOrg.value?.name || nav.org, icon: Building2, tone: 'bg-emerald-500/15 text-emerald-300', back,
        value: nav.org, others: orgs.list || [], path: '/orgs/',
        items: [
          { to: base, label: 'Projects', icon: FolderKanban, exact: true },
          { to: `${base}/runs`, label: 'Runs', icon: PlayCircle, runs: true },
          { to: `${base}/members`, label: 'Members', icon: Users },
          { to: `${base}/connect`, label: 'Connect CLI', icon: Plug },
          { to: `${base}/settings`, label: 'Settings', icon: SlidersHorizontal },
        ],
      }
    }
    case 'admin':
      return {
        kind: 'Admin', name: 'Whole hub', icon: ShieldCheck, tone: 'bg-amber-500/15 text-amber-300', back,
        items: [
          { to: '/admin/workers', label: 'Workers', icon: Server },
          { to: '/admin/cloud', label: 'Cloud', icon: Cloud },
          { to: '/admin/queue', label: 'Queue', icon: ListOrdered },
          { to: '/admin/service', label: 'Service', icon: Activity },
          ...(session.authDisabled ? [] : [{ to: '/admin/users', label: 'Users', icon: Users }]),
          { to: '/admin/settings', label: 'Hub settings', icon: Settings },
        ],
      }
    case 'user':
      return {
        kind: 'User', name: session.principal?.name, icon: UserRound, tone: 'bg-sky-500/15 text-sky-300', back,
        items: [
          { to: '/user', label: 'Profile', icon: UserRound, exact: true },
          { to: '/user/password', label: 'Password', icon: KeyRound },
        ],
      }
  }
  return {
    kind: 'Home', name: 'Your work', icon: House, tone: 'bg-ink-800 text-ink-200',
    items: [
      { to: '/', label: 'Dashboard', icon: Gauge, exact: true },
      { to: '/orgs', label: 'Organizations', icon: Building2 },
      { to: '/projects', label: 'Projects', icon: FolderKanban },
      { to: '/runs', label: 'Runs', icon: PlayCircle, runs: true },
      { to: '/admin', label: 'Admin', icon: ShieldCheck },
    ],
  }
})

function active(item) {
  if (item.exact) return route.path === item.to
  if (item.runs && /^\/(runs|tests)\//.test(route.path)) return true
  return route.path === item.to || route.path.startsWith(item.to + '/')
}

const load = () => Promise.all([loadOrgs(), loadProjects()]).catch(() => {})
watch(() => session.authenticated, (ok) => ok && load(), { immediate: true })
refreshOn('runs', () => loadProjects().catch(() => {}), 5000)

// Switching keeps the page: the runs of one project lead to those of another.
function switchTo(slug) {
  const page = /^\/(?:projects|orgs)\/[^/]+(\/[^/]+)?/.exec(route.path)?.[1] || ''
  router.push(menu.value.path + slug + page)
}

async function logout() {
  await api.post('/api/auth/logout')
  session.authenticated = false
  orgs.list = project.list = null
  router.push('/login')
}
</script>

<template>
  <router-view v-if="bare" />
  <div v-else class="flex min-h-full">
    <!-- Sidebar -->
    <aside
      class="fixed inset-y-0 left-0 z-40 flex w-60 flex-col border-r border-ink-800 bg-ink-900/95 backdrop-blur transition-transform lg:translate-x-0"
      :class="mobileOpen ? 'translate-x-0' : '-translate-x-full'"
    >
      <div class="flex h-14 items-center px-5">
        <router-link to="/" class="flex items-center gap-2.5" title="Home">
        <div class="grid h-7 w-7 place-items-center rounded-lg bg-indigo-500 shadow-lg shadow-indigo-500/30">
          <svg viewBox="0 0 32 32" class="h-4 w-4"><path d="M8 16.5l5 5 11-11" fill="none" stroke="#fff" stroke-width="3.5" stroke-linecap="round" stroke-linejoin="round" /></svg>
        </div>
        <div class="text-sm font-semibold tracking-tight">Chiperka</div>
        </router-link>
        <button class="btn-ghost ml-auto rounded p-1 lg:hidden" @click="mobileOpen = false"><X class="h-4 w-4" /></button>
      </div>
      <div class="border-y border-ink-800 px-3 py-3">
        <router-link v-if="menu.back" :to="menu.back.to" class="mb-2 flex items-center gap-1.5 px-2 text-xs text-ink-400 hover:text-ink-100"><ArrowLeft class="h-3 w-3 shrink-0" /><span class="truncate">{{ menu.back.label }}</span></router-link>
        <div class="relative flex items-center gap-2.5 rounded-lg px-2 py-1.5" :class="menu.others?.length > 1 && 'hover:bg-ink-850'">
          <div class="grid h-8 w-8 shrink-0 place-items-center rounded-lg" :class="menu.tone"><component :is="menu.icon" class="h-4 w-4" /></div>
          <div class="min-w-0 flex-1 leading-tight">
            <div class="text-[11px] font-medium uppercase tracking-wide text-ink-400">{{ menu.kind }}</div>
            <div class="truncate text-sm font-semibold text-white" :title="menu.name">{{ menu.name }}</div>
          </div>
          <template v-if="menu.others?.length > 1">
            <ChevronsUpDown class="h-4 w-4 shrink-0 text-ink-400" />
            <select class="absolute inset-0 w-full cursor-pointer opacity-0" :aria-label="`Switch ${menu.kind.toLowerCase()}`" :value="menu.value" @change="switchTo($event.target.value)">
              <option v-for="o in menu.others" :key="o.slug" :value="o.slug">{{ o.name }}</option>
            </select>
          </template>
        </div>
      </div>
      <nav class="flex-1 space-y-0.5 overflow-y-auto px-3 py-3" :aria-label="`${menu.kind} menu`">
        <router-link
          v-for="item in menu.items" :key="item.to" :to="item.to" :aria-current="active(item) ? 'page' : undefined"
          class="flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm font-medium transition"
          :class="active(item) ? 'bg-ink-800 text-white' : 'text-ink-300 hover:bg-ink-850 hover:text-ink-100'"
        >
          <component :is="item.icon" class="h-4 w-4" :class="active(item) ? 'text-indigo-300' : 'text-ink-400'" />
          {{ item.label }}
        </router-link>
      </nav>
      <div class="border-t border-ink-800 p-3">
        <div class="flex items-center gap-2 px-2 py-1.5 text-xs text-ink-400">
          <span class="relative flex h-2 w-2">
            <span v-if="connected" class="absolute inline-flex h-full w-full animate-ping rounded-full bg-emerald-400 opacity-60" />
            <span class="relative inline-flex h-2 w-2 rounded-full" :class="connected ? 'bg-emerald-400' : 'bg-ink-500'" />
          </span>
          {{ connected ? 'Live' : 'Reconnecting…' }}
          <span class="ml-auto font-mono text-[10px] text-ink-500">{{ session.version }}</span>
        </div>
        <div class="mt-1 flex items-center gap-1">
          <component :is="session.principal?.kind === 'user' ? 'router-link' : 'div'" to="/user" class="flex min-w-0 flex-1 items-center gap-2 rounded-lg px-2 py-1.5" :class="session.principal?.kind === 'user' && 'hover:bg-ink-850'" title="Your profile">
            <div class="grid h-7 w-7 shrink-0 place-items-center rounded-full bg-ink-700 text-xs font-semibold uppercase text-ink-200">{{ (session.principal?.name || '?').slice(0, 1) }}</div>
            <div class="min-w-0 flex-1 truncate text-xs text-ink-300">{{ session.principal?.kind === 'user' ? session.principal.name : 'Local mode (no auth)' }}</div>
          </component>
          <button v-if="!session.authDisabled" class="btn-ghost rounded p-1" title="Log out" @click="logout"><LogOut class="h-4 w-4" /></button>
        </div>
      </div>
    </aside>
    <div v-if="mobileOpen" class="fixed inset-0 z-30 bg-black/50 lg:hidden" @click="mobileOpen = false" />

    <!-- Main -->
    <div class="flex min-w-0 flex-1 flex-col lg:pl-60">
      <header class="sticky top-0 z-20 flex h-14 items-center gap-3 border-b border-ink-800 bg-ink-950/80 px-4 backdrop-blur lg:hidden">
        <button class="btn-ghost rounded p-1" @click="mobileOpen = true"><Menu class="h-5 w-5" /></button>
        <span class="truncate text-sm font-semibold">{{ menu.kind }}<span class="font-normal text-ink-300"> · {{ menu.name }}</span></span>
      </header>
      <main class="mx-auto w-full max-w-[1400px] flex-1 px-4 py-6 sm:px-6 lg:px-8">
        <router-view v-slot="{ Component }">
          <component :is="Component" :key="$route.path" />
        </router-view>
      </main>
    </div>
  </div>
  <Toasts />
</template>
