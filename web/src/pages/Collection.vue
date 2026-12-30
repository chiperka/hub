<script setup>
import { computed, onMounted, ref, shallowRef, triggerRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { AlertTriangle, ChevronRight, FileWarning, Folder, FolderGit2, FolderOpen, Play, Search } from 'lucide-vue-next'
import { api } from '../api'
import { refreshOn } from '../live'
import { ago } from '../format'
import { useQuery } from '../lib/query'
import { gitlabLinks } from '../lib/gitlab'
import { buildTree, visibleRows } from '../lib/tree'
import BranchPicker from '../components/BranchPicker.vue'
import EmptyState from '../components/EmptyState.vue'
import PageHeader from '../components/PageHeader.vue'
import RunOrigin from '../components/RunOrigin.vue'
import Spinner from '../components/Spinner.vue'
import CollectionTest from '../components/collection/CollectionTest.vue'
import EndpointList from '../components/collection/EndpointList.vue'
import ServiceList from '../components/collection/ServiceList.vue'
import { toastError } from '../components/toast'

const props = defineProps({ slug: String })
const route = useRoute()
const router = useRouter()
const branch = useQuery('branch', '', { push: true })
const commit = useQuery('commit', '', { push: true })
const view = useQuery('view', 'tests')
const status = useQuery('status')
const q = useQuery('q')
const data = shallowRef(null)
const error = ref(null)
const starting = ref(false)
const showErrors = ref(false)
const selected = ref(new Set())
const opened = ref(new Set())
let asked = 0

async function load(keep = false) {
  const n = ++asked
  if (keep !== true) { data.value = null; error.value = null }
  try {
    const p = new URLSearchParams()
    if (branch.value) p.set('branch', branch.value)
    if (commit.value) p.set('commit', commit.value)
    const res = await api.get(`/api/projects/${props.slug}/collection?${p}`)
    if (n !== asked) return
    for (const t of res.tests) t.key = `${t.file}\n${t.name}`
    data.value = res
    const known = new Set(res.tests.map((t) => t.key))
    selected.value = new Set([...selected.value].filter((k) => known.has(k)))
  } catch (e) { if (n === asked && keep !== true) error.value = e }
}
onMounted(load)
watch(() => [branch.value, commit.value], () => load())
refreshOn(['run_completed', 'runs'], () => data.value && load(true), 3000)
function setBranch(name) { router.push({ query: { branch: name, view: route.query.view, status: status.value || undefined, q: q.value || undefined } }) }

const origin = computed(() => data.value && {
  repository_url: data.value.repository_url, branch: data.value.branch, commit: data.value.commit.id,
  commit_title: data.value.commit.title, merge_request: data.value.merge_request,
})
const links = computed(() => gitlabLinks(origin.value))
const missing = computed(() => (data.value?.images || []).filter((i) => i.status === 'missing'))

const unchecked = computed(() => (data.value?.images || []).filter((i) => i.text))

const bad = (t) => ['failed', 'error'].includes(t.last?.status)
const views = computed(() => [
  { v: 'endpoints', label: 'Endpoints', n: data.value.endpoints.length },
  { v: 'services', label: 'Services', n: data.value.services.length },
  { v: 'tests', label: 'Tests', n: data.value.tests.length },
])
function setView(v) { router.push({ query: { ...route.query, view: v === 'tests' ? undefined : v, status: undefined } }) }

// Each endpoint with its tests; tests that name none, or one that does not exist, come apart.
const endpoints = computed(() => {
  const by = new Map((data.value?.endpoints || []).map((e) => [e.name, { ...e, tests: [] }]))
  const loose = []
  for (const t of data.value?.tests || []) (by.get(t.endpoint)?.tests || loose).push(t)
  return { list: [...by.values()], loose }
})
const words = computed(() => q.value.toLowerCase().split(/\s+/).filter(Boolean))
const matches = (...parts) => { const text = parts.flat().filter(Boolean).join(' ').toLowerCase(); return words.value.every((w) => text.includes(w)) }
const shownEndpoints = computed(() => endpoints.value.list.filter((e) => {
  if (status.value === 'failed' && !e.tests.some(bad)) return false
  if (status.value === 'untested' && e.tests.length) return false
  return matches(e.method, e.url, e.command, e.name, e.description, e.tags)
}))
const looseTests = computed(() => (status.value ? [] : endpoints.value.loose.filter((t) => matches(t.file, t.name, t.tags))))
const shownServices = computed(() => data.value.services.filter((s) => matches(s.name, s.image, s.description, s.tags)))
const placeholder = computed(() => ({ endpoints: 'Filter by address, command or name…', services: 'Filter by name or image…' }[view.value] || 'Filter by name, folder or tag…'))

const filters = computed(() => {
  const all = data.value?.tests || []
  if (view.value === 'services') return []
  if (view.value === 'endpoints') {
    const list = endpoints.value.list
    return [
      { v: '', label: 'All', n: list.length },
      { v: 'failed', label: 'Failed last time', n: list.filter((e) => e.tests.some(bad)).length, cls: 'text-red-300' },
      { v: 'untested', label: 'Without a test', n: list.filter((e) => !e.tests.length).length, cls: 'text-amber-300' },
    ]
  }
  return [
    { v: '', label: 'All', n: all.length },
    { v: 'failed', label: 'Failed last time', n: all.filter(bad).length, cls: 'text-red-300' },
    { v: 'new', label: 'Not run yet', n: all.filter((t) => !t.last).length },
  ]
})
const shown = computed(() => (data.value?.tests || []).filter((t) => {
  if (status.value === 'failed' && !bad(t)) return false
  if (status.value === 'new' && t.last) return false
  return matches(t.file, t.name, t.tags)
}))
const tree = computed(() => buildTree(shown.value))
// Few tests, or few left by a filter, show without further clicks.
const unfold = computed(() => shown.value.length <= (q.value || status.value ? 200 : 40))
const rows = computed(() => visibleRows(tree.value, (id) => unfold.value !== opened.value.has(id)))
function toggleOpen(id) {
  const s = new Set(opened.value)
  s.has(id) ? s.delete(id) : s.add(id)
  opened.value = s
}
watch(unfold, () => { opened.value = new Set() })

const picked = (list) => list.reduce((n, t) => n + selected.value.has(t.key), 0)
const state = (list) => { const n = picked(list); return n === 0 ? 'none' : n === list.length ? 'all' : 'some' }
function toggle(list) {
  const on = state(list) !== 'all'
  for (const t of list) on ? selected.value.add(t.key) : selected.value.delete(t.key)
  triggerRef(selected)
}
function counts(folder) {
  const c = { passed: 0, failed: 0 }
  for (const t of folder.all) { if (bad(t)) c.failed++; else if (t.last?.status === 'passed') c.passed++ }
  return c
}

async function run(list) {
  if (starting.value) return
  starting.value = true
  try {
    const all = list.length === data.value.tests.length
    const r = await api.post(`/api/projects/${props.slug}/runs`, {
      branch: data.value.branch, commit: data.value.commit.id,
      tests: all ? undefined : list.map((t) => ({ file: t.file, name: t.name })),
    })
    router.push(`/runs/${r.id}`)
  } catch (e) { toastError(e); starting.value = false }
}
const chosen = computed(() => (data.value?.tests || []).filter((t) => selected.value.has(t.key)))
// What the button runs: the selected tests, else those the view shows.
const inView = computed(() => {
  if (view.value === 'endpoints') return [...shownEndpoints.value.flatMap((e) => e.tests), ...looseTests.value]
  return view.value === 'services' ? data.value.tests : shown.value
})
const target = computed(() => (chosen.value.length ? chosen.value : inView.value))
const runLabel = computed(() => {
  const n = target.value.length
  const tests = `${n} ${n === 1 ? 'test' : 'tests'}`
  if (chosen.value.length) return `Run selected ${tests}`
  return n === data.value.tests.length ? `Run all ${tests}` : `Run ${tests} shown`
})
const pick = computed(() => ({
  has: (t) => selected.value.has(t.key), state, toggle, run, counts: (tests) => counts({ all: tests }),
  file: (name) => links.value.file?.(name), disabled: starting.value || missing.value.length > 0,
}))
const canRun = computed(() => !starting.value && !missing.value.length && target.value.length > 0)
</script>

<template>
  <PageHeader title="Collection">
    <template #meta>
      <div class="mt-2 flex min-h-8 flex-wrap items-center gap-x-4 gap-y-2 text-xs text-ink-400">
        <BranchPicker v-if="error?.status !== 400" :slug="slug" :model-value="data?.branch || branch" @update:model-value="setBranch" />
        <RunOrigin v-if="data" :origin="{ ...origin, branch: '' }" title />
        <span v-if="data">{{ ago(Date.parse(data.commit.committed_date)) }}</span>
        <button v-if="commit" type="button" class="link" @click="commit = ''">Use the latest commit</button>
      </div>
    </template>
    <button v-if="data?.tests.length" class="btn btn-primary" :disabled="!canRun" @click="run(target)"><Play class="h-4 w-4" />{{ starting ? 'Starting…' : runLabel }}</button>
  </PageHeader>

  <div v-if="error" class="card">
    <EmptyState v-if="error.status === 400" :icon="FolderGit2" title="The repository is not connected" text="Connect GitLab to see the endpoints, services and tests of any branch and run them from here."><router-link class="btn btn-primary" :to="`/projects/${slug}/settings`">Connect</router-link></EmptyState>
    <EmptyState v-else :icon="AlertTriangle" title="The tests could not be read" :text="error.message"><div class="flex gap-2"><button class="btn" @click="load()">Try again</button><router-link class="btn" :to="`/projects/${slug}/settings`">Settings</router-link></div></EmptyState>
  </div>
  <Spinner v-else-if="!data" />
  <template v-else>
    <div v-if="missing.length" class="mb-4 flex flex-wrap items-start gap-3 rounded-xl border border-amber-500/30 bg-amber-500/5 p-4" role="status">
      <AlertTriangle class="mt-0.5 h-5 w-5 shrink-0 text-amber-300" />
      <div class="min-w-0 flex-1 basis-64 text-sm">
        <div class="font-medium text-amber-100">These tests cannot run yet: CI has not built {{ missing.length }} of {{ data.images.length }} images for this commit</div>
        <p v-if="data.alternative" class="mt-1 text-ink-300">The latest commit with images is <span class="font-mono text-ink-100">{{ data.alternative.id.slice(0, 8) }}</span> {{ data.alternative.title }}.</p>
        <p v-else class="mt-1 text-ink-300">None of the branch's last 10 commits has them. They appear once a pipeline builds them.</p>
      </div>
      <button v-if="data.alternative" type="button" class="btn btn-sm" @click="commit = data.alternative.id">Use that commit</button>
      <button v-else type="button" class="btn btn-sm" @click="load()">Check again</button>
    </div>
    <div v-if="unchecked.length" class="mb-4 flex items-start gap-3 rounded-xl border border-amber-500/30 bg-amber-500/5 p-4 text-sm" role="status">
      <AlertTriangle class="mt-0.5 h-5 w-5 shrink-0 text-amber-300" />
      <div class="min-w-0"><div class="font-medium text-amber-100">The hub could not check {{ unchecked.length }} of {{ data.images.length }} images</div><p class="mt-1 text-ink-300">{{ unchecked[0].text }}. The tests can start, but fail if an image is not there.</p></div>
    </div>
    <div v-if="data.undefined?.length" class="mb-4 flex items-start gap-3 rounded-xl border border-amber-500/30 bg-amber-500/5 p-4 text-sm" role="status">
      <AlertTriangle class="mt-0.5 h-5 w-5 shrink-0 text-amber-300" />
      <div class="min-w-0"><div class="font-medium text-amber-100">The tests use variables without a value</div><p class="mt-1 font-mono text-xs text-ink-300 [overflow-wrap:anywhere]">{{ data.undefined.join(', ') }}</p><router-link class="link mt-1 inline-block" :to="`/projects/${slug}/settings`">Set them in the settings</router-link></div>
    </div>
    <div v-if="data.errors?.length" class="mb-4 rounded-xl border border-red-500/30 bg-red-500/5 p-4 text-sm">
      <button type="button" class="flex w-full items-center gap-3 text-left font-medium text-red-100" :aria-expanded="showErrors" @click="showErrors = !showErrors"><FileWarning class="h-5 w-5 shrink-0 text-red-300" />{{ data.errors.length }} {{ data.errors.length === 1 ? 'problem' : 'problems' }} in the test files<ChevronRight class="h-4 w-4 transition-transform" :class="showErrors && 'rotate-90'" /></button>
      <ul v-if="showErrors" class="mt-2 space-y-1 font-mono text-xs text-red-200 [overflow-wrap:anywhere]"><li v-for="e in data.errors" :key="e">{{ e }}</li></ul>
    </div>

    <nav class="mb-4 flex gap-5 border-b border-ink-700/70" aria-label="Kinds of files">
      <button v-for="x in views" :key="x.v" type="button" :aria-current="view === x.v ? 'page' : undefined" class="-mb-px flex shrink-0 items-center gap-2 border-b-2 pb-2.5 text-sm font-medium transition" :class="view === x.v ? 'border-indigo-400 text-white' : 'border-transparent text-ink-400 hover:text-ink-100'" @click="setView(x.v)">{{ x.label }}<span class="text-xs text-ink-400">{{ x.n }}</span></button>
    </nav>

    <div class="mb-3 flex flex-wrap items-center gap-3">
      <div v-if="filters.length" class="flex max-w-full overflow-x-auto rounded-lg border border-ink-700 bg-ink-900 p-0.5">
        <button v-for="f in filters" :key="f.v" type="button" :aria-pressed="status === f.v" class="flex items-center gap-1.5 whitespace-nowrap rounded-md px-3 py-1 text-sm font-medium transition" :class="status === f.v ? 'bg-ink-700 text-white' : 'text-ink-400 hover:text-ink-100'" @click="status = f.v">{{ f.label }}<span class="text-xs" :class="f.n ? f.cls : 'text-ink-500'">{{ f.n }}</span></button>
      </div>
      <div class="relative ml-auto w-full sm:w-80">
        <Search class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-500" />
        <input v-model="q" class="input py-1.5 pl-9" :placeholder="placeholder" :aria-label="`Filter ${view}`" />
      </div>
    </div>

    <div v-if="chosen.length && view !== 'tests'" class="mb-3 flex items-center gap-3 text-xs text-ink-400">{{ chosen.length }} {{ chosen.length === 1 ? 'test' : 'tests' }} selected<button type="button" class="link" @click="selected = new Set()">Clear</button></div>
    <EndpointList v-if="view === 'endpoints'" :endpoints="shownEndpoints" :loose="looseTests" :total="data.endpoints.length" :narrowed="!!(q || status)" :pick="pick" />
    <ServiceList v-else-if="view === 'services'" :services="shownServices" :total="data.services.length" :tests="data.tests.length" :images="data.images" :pick="pick" />
    <div v-else class="card overflow-hidden">
      <EmptyState v-if="!shown.length" title="No tests match" text="Change the filter or the branch." />
      <template v-else>
        <div class="flex items-center gap-3 border-b border-ink-700/70 bg-ink-850/50 px-4 py-2 text-xs text-ink-400">
          <input type="checkbox" class="h-4 w-4 accent-indigo-500" aria-label="Select all shown tests" :checked="state(shown) === 'all'" :indeterminate="state(shown) === 'some'" @change="toggle(shown)" />
          <span>{{ chosen.length ? `${chosen.length} selected` : `${shown.length} ${shown.length === 1 ? 'test' : 'tests'}` }}</span>
          <button v-if="chosen.length" type="button" class="link" @click="selected = new Set()">Clear</button>
          <span class="ml-auto hidden sm:inline">Last result on this branch</span>
        </div>
        <ul>
          <li v-for="r in rows" :key="r.key" class="group flex items-center gap-3 border-b border-ink-800 px-4 py-2 last:border-b-0 hover:bg-ink-850" :style="{ paddingLeft: `${1 + r.depth * 1.5}rem` }">
            <template v-if="r.folder">
              <input type="checkbox" class="h-4 w-4 shrink-0 accent-indigo-500" :aria-label="`Select ${r.folder.name}`" :checked="state(r.folder.all) === 'all'" :indeterminate="state(r.folder.all) === 'some'" @change="toggle(r.folder.all)" />
              <button type="button" class="flex min-w-0 flex-1 items-center gap-2 text-left" :aria-expanded="r.open" @click="toggleOpen(r.folder.id)">
                <ChevronRight class="h-4 w-4 shrink-0 text-ink-400 transition-transform" :class="r.open && 'rotate-90'" />
                <component :is="r.open ? FolderOpen : Folder" class="h-4 w-4 shrink-0 text-indigo-300" />
                <span class="truncate text-sm font-medium text-ink-100">{{ r.folder.name }}</span>
                <span class="text-xs text-ink-400">{{ r.folder.all.length }}</span>
              </button>
              <span class="flex shrink-0 gap-2 text-xs"><span v-if="counts(r.folder).failed" class="text-red-300">{{ counts(r.folder).failed }} failed</span><span v-if="counts(r.folder).passed" class="hidden text-emerald-300 sm:inline">{{ counts(r.folder).passed }} passed</span></span>
              <button type="button" class="btn btn-ghost btn-sm shrink-0" :disabled="starting || missing.length > 0" :title="`Run ${r.folder.all.length} tests`" :aria-label="`Run ${r.folder.name}`" @click="run(r.folder.all)"><Play class="h-3.5 w-3.5" /></button>
            </template>
            <CollectionTest v-else :test="r.test" :pick="pick" />
          </li>
        </ul>
      </template>
    </div>
  </template>
</template>
