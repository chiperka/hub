<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { AlertTriangle, ArrowRight, Boxes, ChevronRight, Database, FileCode2, FolderOpen, GanttChart, ListChecks, RotateCcw, ScrollText, Send, SquareTerminal, Undo2, Wrench } from 'lucide-vue-next'
import { api } from '../../api'
import { onLive, refreshOn, watchRun } from '../../live'
import { ago, dateTime, duration } from '../../format'
import PageHeader from '../PageHeader.vue'
import StatusBadge from '../StatusBadge.vue'
import RunOrigin from '../RunOrigin.vue'
import Spinner from '../Spinner.vue'
import EmptyState from '../EmptyState.vue'
import ArtifactBrowser from './ArtifactBrowser.vue'
import AssertionList from './AssertionList.vue'
import DatabaseChanges from './DatabaseChanges.vue'
import LogView from './LogView.vue'
import StepList from './StepList.vue'
import StepTimeline from './StepTimeline.vue'
import TestDefinition from './TestDefinition.vue'
import { baseName } from '../../lib/files'
import { causeOf, describeStep, phaseOf } from '../../lib/testview'
import { gitlabLinks } from '../../lib/gitlab'
import { showRun } from '../../lib/project'
import { toastError } from '../toast'

// A page of its own, or `embedded` beside the list of a run, which owns the address then.
const props = defineProps({ id: String, embedded: Boolean })
const route = useRoute()
const router = useRouter()
const v = ref(null)
const logs = ref([])
const runId = computed(() => v.value?.test.run_id || '')
const testId = computed(() => Number(props.id))

async function load() {
  const id = props.id
  try {
    const view = await api.get(`/api/tests/${id}`)
    if (id === props.id) { v.value = view; if (!props.embedded) showRun(view.run) }
  } catch (e) {
    if (e.status === 404 && !props.embedded) router.replace('/runs')
  }
}
async function loadLogs() {
  const id = props.id
  const l = await api.get(`/api/tests/${id}/logs`)
  if (id === props.id) logs.value = l
}
onMounted(() => { load(); loadLogs() })
watch(() => props.id, () => { v.value = null; logs.value = []; diffs.value = {}; load(); loadLogs() })
if (!props.embedded) watchRun(runId)

let reloadTimer
function reloadSoon() { clearTimeout(reloadTimer); reloadTimer = setTimeout(load, 300) }
onLive('step_update', (ev) => ev.test_id === testId.value && reloadSoon())
onLive('artifact', (ev) => ev.test_id === testId.value && reloadSoon())
onLive('test_update', (ev) => {
  if (ev.test_id !== testId.value) return
  if (ev.status === 'running') logs.value = []
  reloadSoon()
})
onLive('test_log', (ev) => { if (ev.test_id === testId.value) logs.value.push(...ev.logs) })
refreshOn('run_completed', load)

const t = computed(() => v.value?.test)
const links = computed(() => gitlabLinks(v.value?.run?.origin))
const unfinished = computed(() => ['pending', 'running'].includes(t.value?.status))
const steps = computed(() => (v.value?.steps || []).map((s) => describeStep(s, v.value)))
const inPhase = (p) => steps.value.filter((s) => phaseOf(s.name) === p)
const cause = computed(() => v.value && causeOf(v.value, steps.value))
const artifactUrl = (a, dl) => `/api/tests/${props.id}/artifacts/${a.name.split('/').map(encodeURIComponent).join('/')}${dl ? '?download=1' : ''}`

// ── database changes ──
// The empty diffs matter as much as the others, so they are all read at once.
const diffs = ref({})
const diffFiles = computed(() => (v.value?.artifacts || []).filter((a) => /_state\.diff$/.test(a.name)))
watch(() => (unfinished.value ? '' : diffFiles.value.map((a) => a.name).join('|')), (names) => names && diffFiles.value.forEach(loadDiff))
async function loadDiff(a) {
  const id = props.id
  let d
  try {
    const res = await fetch(artifactUrl(a))
    if (!res.ok) throw new Error('The file is no longer stored.')
    const text = await res.text()
    d = { text, changed: /^@@/m.test(text) }
  } catch (e) { d = { error: e.message } }
  if (id === props.id) diffs.value = { ...diffs.value, [a.name]: d }
}
const databases = computed(() => diffFiles.value.map((a) => ({ name: a.name, title: databaseName(a.name), ...diffs.value[a.name] })).sort((a, b) => !!b.changed - !!a.changed))
// "db_state.diff" does not say which database it is; its dump command does.
function databaseName(file) {
  const key = baseName(file).replace(/\.diff$/, '')
  const dump = steps.value.find((s) => s.command?.includes(`/${key}_before.json`))
  return /--database[ =](\S+)/.exec(dump?.command || '')?.[1] || key.replace(/_state$/, '')
}
const changed = computed(() => Object.fromEntries(Object.entries(diffs.value).map(([k, d]) => [k, d.changed])))

// ── navigation ──
const sum = (list) => list.reduce((n, s) => n + (s.duration_ms || 0), 0)
const badOf = (list) => list.some((s) => s.status === 'failed' || s.exit > 0)
const nav = computed(() => {
  if (!v.value) return []
  const setup = inPhase('setup')
  const exec = inPhase('execute')
  const teardown = inPhase('teardown')
  const passed = v.value.assertions.filter((a) => a.passed).length
  const dbChanged = databases.value.filter((d) => d.changed).length
  return [
    setup.length && { v: 'setup', label: 'Setup', icon: Wrench, info: duration(sum(setup)), bad: badOf(setup) },
    exec.length && { v: 'execute', label: exec[0].http || exec[0].instruction === 'http_request' ? 'Request' : 'Command', icon: exec[0].http || exec[0].instruction === 'http_request' ? Send : SquareTerminal, info: exec[0].duration_ms ? duration(exec[0].duration_ms) : '', bad: badOf(exec) },
    { v: 'assertions', label: 'Assertions', icon: ListChecks, info: v.value.assertions.length ? `${passed}/${v.value.assertions.length}` : '', bad: passed < v.value.assertions.length },
    diffFiles.value.length && { v: 'database', label: 'Database changes', icon: Database, info: dbChanged || 'none' },
    teardown.length && { v: 'teardown', label: 'Teardown', icon: Undo2, info: duration(sum(teardown)), bad: badOf(teardown) },
    { v: 'artifacts', label: 'Artifacts', icon: FolderOpen, info: v.value.artifacts.length || '', gap: true },
    { v: 'logs', label: 'Logs', icon: ScrollText, info: logs.value.length || '' },
    { v: 'timeline', label: 'Timeline', icon: GanttChart, info: '' },
    { v: 'environment', label: 'Environment', icon: Boxes, info: v.value.services.length || '' },
    { v: 'definition', label: 'Definition', icon: FileCode2, info: '' },
  ].filter(Boolean)
})
const view = computed(() => {
  const wanted = route.query.view
  if (nav.value.some((n) => n.v === wanted)) return wanted
  if (unfinished.value && logs.value.length) return 'logs'
  return cause.value && nav.value.some((n) => n.v === cause.value.view) ? cause.value.view : 'assertions'
})
const current = computed(() => nav.value.find((n) => n.v === view.value))
// In the address, so that a link opens the same place.
// Back returns to the previous part; what the page selects itself replaces the address.
const kept = () => (props.embedded ? { ...route.query, view: undefined, step: undefined, file: undefined, layout: undefined } : {})
function show(name, query = {}, replace = false) { router[replace ? 'replace' : 'push']({ query: { ...kept(), view: name, ...query } }) }
// Opening steps would fill the history, so it only changes the address.
function openStep(name, step) { router.replace({ query: { ...kept(), view: name, step } }) }

const phases = computed(() => {
  const p = v.value?.phases || {}
  const all = [['services_ms', 'Services', 'bg-sky-400', 'environment'], ['setup_ms', 'Setup', 'bg-amber-400', 'setup'], ['execution_ms', 'Execution', 'bg-emerald-400', 'execute'], ['teardown_ms', 'Teardown', 'bg-violet-400', 'teardown'], ['cleanup_ms', 'Cleanup', 'bg-ink-500', 'timeline']]
  return all.map(([k, label, color, to]) => ({ label, color, to, ms: p[k] || 0 })).filter((x) => x.ms > 0)
})

async function rerun() {
  try {
    const r = await api.post(`/api/tests/${props.id}/rerun`)
    router.push(`/runs/${r.id}`)
  } catch (e) { toastError(e) }
}
</script>

<template>
  <Spinner v-if="!v" />
  <template v-else>
    <div v-if="embedded" class="mb-3">
      <h2 class="font-semibold text-white [overflow-wrap:anywhere]">{{ t.name }}</h2>
      <p v-if="t.definition?.description" class="mt-1 text-sm text-ink-300">{{ t.definition.description }}</p>
      <div class="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-ink-400">
        <StatusBadge :status="t.status" />
        <span v-if="t.duration_ms">took <span class="font-mono text-ink-200">{{ duration(t.duration_ms) }}</span></span>
        <span v-if="t.worker_id">on <span class="font-mono text-ink-200">{{ t.worker_id }}</span></span>
        <button v-if="v.attempts.length > 1" type="button" class="text-amber-300 hover:underline" @click="show('environment')">{{ v.attempts.length }} attempts</button>
        <component :is="links.file?.(t.suite_file) ? 'a' : 'span'" :href="links.file?.(t.suite_file) || undefined" target="_blank" rel="noopener noreferrer" class="min-w-0 truncate font-mono" :class="links.file?.(t.suite_file) && 'text-ink-200 hover:underline'" :title="links.file?.(t.suite_file) ? `Open ${t.suite_file} in GitLab` : t.suite_file">{{ baseName(t.suite_file) }}</component>
      </div>
    </div>
    <PageHeader v-else :title="t.name">
      <template #eyebrow>
        <div class="mb-1 flex items-center gap-1 text-xs text-ink-400">
          <router-link :to="v.run?.project ? `/projects/${v.run.project}/runs` : '/runs'" class="hover:text-ink-200">Runs</router-link>
          <ChevronRight class="h-3 w-3" />
          <router-link :to="`/runs/${t.run_id}`" class="font-mono hover:text-ink-200">{{ t.run_id }}</router-link>
          <ChevronRight class="h-3 w-3" />
          <span class="truncate" :title="t.suite_file">{{ t.suite }}</span>
        </div>
      </template>
      <template #meta>
        <p v-if="t.definition?.description" class="mt-1 max-w-3xl text-sm text-ink-300">{{ t.definition.description }}</p>
        <div class="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-ink-400">
          <StatusBadge :status="t.status" />
          <span v-if="t.duration_ms">took <span class="font-mono text-ink-200">{{ duration(t.duration_ms) }}</span></span>
          <span v-if="t.worker_id">on <router-link to="/admin/workers" class="link font-mono">{{ t.worker_id }}</router-link></span>
          <span v-if="t.started_at" :title="dateTime(t.started_at)">started {{ ago(t.started_at) }}</span>
          <button v-if="v.attempts.length > 1" type="button" class="text-amber-300 hover:underline" @click="show('environment')">{{ v.attempts.length }} attempts</button>
          <RunOrigin v-if="v.run?.origin.commit" :origin="v.run.origin" />
          <a v-if="links.file?.(t.suite_file)" :href="links.file(t.suite_file)" target="_blank" rel="noopener noreferrer" class="inline-flex items-center gap-1 text-ink-200 hover:text-white hover:underline" :title="t.suite_file"><FileCode2 class="h-3.5 w-3.5 text-ink-400" />Test in GitLab</a>
          <span v-for="tag in t.tags" :key="tag" class="rounded bg-ink-800 px-1.5 py-0.5 text-[11px] text-ink-300">#{{ tag }}</span>
        </div>
      </template>
      <button class="btn" @click="rerun"><RotateCcw class="h-4 w-4" />Re-run test</button>
    </PageHeader>

    <div v-if="cause" class="mb-4 flex items-start gap-3 rounded-xl border border-red-500/30 bg-red-500/5 p-4" role="alert">
      <AlertTriangle class="mt-0.5 h-5 w-5 shrink-0 text-red-300" />
      <div class="min-w-0 flex-1">
        <div class="font-medium text-red-100 [overflow-wrap:anywhere]">{{ cause.title }}</div>
        <div v-if="cause.text" class="mt-1 line-clamp-6 whitespace-pre-wrap text-sm text-ink-200 [overflow-wrap:anywhere]">{{ cause.text }}</div>
      </div>
      <button v-if="view !== cause.view" type="button" class="btn btn-sm shrink-0" @click="show(cause.view, cause.step ? { step: cause.step } : {})">Show<ArrowRight class="h-3.5 w-3.5" /></button>
    </div>

    <div v-if="phases.length" class="mb-4">
      <div class="flex h-2 gap-px overflow-hidden rounded-full">
        <div v-for="p in phases" :key="p.label" :class="p.color" :style="{ flex: p.ms }" :title="`${p.label} ${duration(p.ms)}`" />
      </div>
      <div class="mt-2 flex flex-wrap gap-x-5 gap-y-1 text-xs text-ink-400">
        <button v-for="p in phases" :key="p.label" type="button" class="flex items-center gap-1.5 hover:text-ink-100" @click="show(p.to)">
          <span class="h-2 w-2 rounded-full" :class="p.color" />{{ p.label }}<span class="font-mono text-ink-200">{{ duration(p.ms) }}</span>
        </button>
      </div>
    </div>

    <div class="grid items-start gap-4" :class="embedded ? 'grid-cols-[minmax(0,1fr)]' : 'lg:grid-cols-[14.5rem_minmax(0,1fr)]'">
      <nav class="card flex gap-1 p-2" :class="embedded ? 'flex-wrap' : 'overflow-x-auto lg:sticky lg:top-4 lg:block'" aria-label="Parts of the test">
        <button
          v-for="n in nav" :key="n.v" type="button" :aria-current="view === n.v ? 'page' : undefined" @click="show(n.v)"
          class="flex shrink-0 items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-sm transition"
          :class="[view === n.v ? 'bg-ink-700 text-white' : 'text-ink-300 hover:bg-ink-850 hover:text-ink-100', !embedded && 'lg:w-full', !embedded && n.gap && 'lg:mt-3']"
        >
          <component :is="n.icon" class="h-4 w-4 shrink-0" :class="n.bad ? 'text-red-400' : view === n.v ? 'text-indigo-300' : 'text-ink-400'" />
          <span class="whitespace-nowrap">{{ n.label }}</span>
          <span class="ml-auto pl-2 font-mono text-[11px]" :class="n.bad ? 'text-red-300' : 'text-ink-400'">{{ n.info }}</span>
        </button>
      </nav>

      <section class="card min-w-0 overflow-hidden" :aria-label="current?.label">
        <div class="card-header"><h2 class="card-title">{{ current?.label }}</h2></div>

        <StepList v-if="view === 'setup'" key="setup" :steps="inPhase('setup')" :test-id="id" :selected="route.query.step" @select="(s) => openStep('setup', s)" />
        <StepList v-else-if="view === 'execute'" key="execute" :steps="inPhase('execute')" :test-id="id" selected="execute" />
        <StepList v-else-if="view === 'teardown'" key="teardown" :steps="inPhase('teardown')" :test-id="id" :selected="route.query.step" @select="(s) => openStep('teardown', s)" />
        <AssertionList v-else-if="view === 'assertions'" :view="v" :artifact-url="artifactUrl" />
        <DatabaseChanges v-else-if="view === 'database'" :diffs="databases" />
        <ArtifactBrowser v-else-if="view === 'artifacts'" :artifacts="v.artifacts" :services="t.definition?.services || v.services" :url="artifactUrl" :changed="changed" :selected="route.query.file" :layout="route.query.layout" @select="(f, auto) => show('artifacts', { layout: route.query.layout, file: f || undefined }, auto)" @layout="(l) => show('artifacts', { layout: l, file: route.query.file }, true)" />
        <LogView v-else-if="view === 'logs'" :logs="logs" :pending="unfinished" />
        <StepTimeline v-else-if="view === 'timeline'" :steps="steps" @open="(s) => show(phaseOf(s.name), { step: s.name })" />

        <div v-else-if="view === 'environment'">
          <EmptyState v-if="!v.services.length" title="No services" text="No service has started for this test." />
          <div v-else class="overflow-x-auto">
            <table class="table">
              <thead><tr><th>Service</th><th>Image</th><th class="text-right">Image ready</th><th class="text-right">Start</th><th class="text-right">Healthy</th><th class="text-right">Total</th></tr></thead>
              <tbody>
                <tr v-for="s in v.services" :key="s.name">
                  <td class="font-medium">{{ s.name }}</td>
                  <td class="max-w-md truncate font-mono text-xs text-ink-300" :title="s.image">{{ s.image }}</td>
                  <td v-for="k in ['image_resolve_ms', 'container_start_ms', 'health_check_ms', 'duration_ms']" :key="k" class="text-right font-mono text-xs text-ink-300">{{ duration(s[k]) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div class="border-t border-ink-700/70 px-4 pb-1 pt-4"><h3 class="card-title">Attempts</h3></div>
          <ul class="divide-y divide-ink-800">
            <li v-for="j in v.attempts" :key="j.id" class="px-4 py-2.5 text-xs">
              <div class="flex items-center gap-2">
                <StatusBadge :status="j.result || j.status" size="sm" />
                <span class="font-mono text-ink-400">job #{{ j.id }}</span>
                <span class="text-ink-400">{{ j.worker_id || 'unassigned' }} · {{ ago(j.created_at) }}</span>
                <span class="ml-auto font-mono text-ink-400">{{ j.duration_ms ? duration(j.duration_ms) : '' }}</span>
              </div>
              <div v-if="j.error_message" class="mt-1 line-clamp-3 font-mono text-red-300">{{ j.error_message }}</div>
            </li>
          </ul>
        </div>

        <TestDefinition v-else-if="view === 'definition'" :view="v" />
      </section>
    </div>
  </template>
</template>
