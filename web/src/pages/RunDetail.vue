<script setup>
import { computed, onBeforeUnmount, onMounted, ref, toRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Archive, ArrowLeft, ArrowRight, CheckCircle2, ChevronRight, Download, FileCode2, FileText, FolderOpen, Gauge, Maximize2, RotateCcw, Search, Square, Trash2, X } from 'lucide-vue-next'
import { api } from '../api'
import { onLive, refreshOn, watchRun } from '../live'
import { ago, dateTime, duration, runDuration } from '../format'
import { money } from '../cloud'
import PageHeader from '../components/PageHeader.vue'
import RunOrigin from '../components/RunOrigin.vue'
import RunProgress from '../components/RunProgress.vue'
import Spinner from '../components/Spinner.vue'
import Modal from '../components/Modal.vue'
import RunPerformance from '../components/RunPerformance.vue'
import RunTestRow from '../components/RunTestRow.vue'
import TestView from '../components/test/TestView.vue'
import { byFolder, groupFailures } from '../lib/failures'
import { showRun } from '../lib/project'
import { toast, toastError } from '../components/toast'
import { useQuery } from '../lib/query'

const props = defineProps({ id: String })
const route = useRoute()
const router = useRouter()
const data = ref(null)
const filter = useQuery('status', 'all', { push: true })
const q = useQuery('q')
const confirmDelete = ref(false)
const tick = ref(0)
const cloudUse = ref(null)
const performance = useQuery('performance')
const showPerformance = computed({ get: () => performance.value === '1', set: (on) => { performance.value = on ? '1' : '' } })

async function loadCloudUse() {
  try {
    const u = await api.get(`/api/cloud/runs/${props.id}`)
    cloudUse.value = u.servers.length ? u : null
  } catch { cloudUse.value = null }
}
onMounted(loadCloudUse)
refreshOn(['run_completed'], loadCloudUse, 1000)

async function load() {
  try {
    data.value = await api.get(`/api/runs/${props.id}`)
    showRun(data.value.run)
  } catch (e) {
    if (e.status === 404) router.replace('/runs')
  }
}
onMounted(load)
watchRun(toRef(props, 'id'))

// Live: patch test rows in place, refresh the run header from run_update.
onLive('test_update', (ev) => {
  const t = data.value?.tests.find((t) => t.id === ev.test_id)
  if (!t) return
  t.status = ev.status
  if (ev.duration != null) t.duration_ms = ev.duration
  if (ev.message != null) t.error_message = ev.message
  if (ev.worker_id) t.worker_id = ev.worker_id
  if (ev.status === 'running') t.started_at = Date.now()
})
onLive('run_update', (run) => { if (data.value && run?.id === props.id) data.value.run = run })
refreshOn(['run_completed', 'run_cancelled'], load, 200)
const timer = setInterval(() => tick.value++, 1000)
onBeforeUnmount(() => clearInterval(timer))

const run = computed(() => data.value?.run)
const tests = computed(() => data.value?.tests || [])
const isFailed = (t) => t.status === 'failed' || t.status === 'error'

// ── comparison with the default branch ──
const baseline = ref({ branch: '', tests: {}, usual_ms: 0 })
async function loadBaseline() {
  try { baseline.value = await api.get(`/api/runs/${props.id}/baseline`) } catch { /* the page works without it */ }
}
let baselineTimer
onMounted(loadBaseline)
onBeforeUnmount(() => clearTimeout(baselineTimer))
watch(() => tests.value.filter(isFailed).length, (n, before) => {
  if (!before && !n) return
  clearTimeout(baselineTimer)
  baselineTimer = setTimeout(loadBaseline, 1500)
})
const branch = computed(() => baseline.value.branch)
const fresh = computed(() => tests.value.filter((t) => isFailed(t) && baseline.value.tests[t.id]?.status === 'passed').length)

// ── result ──
const nf = new Intl.NumberFormat('en')
const title = computed(() => run.value.origin.commit_title || run.value.origin.branch || (run.value.rerun_of ? 'Re-run' : 'Run from the CLI'))
const bad = computed(() => run.value.failed + run.value.errored)
const done = computed(() => run.value.total - run.value.pending - run.value.running)
const result = computed(() => {
  const r = run.value
  const of = `of ${nf.format(r.total)}`
  if (bad.value) return { big: `${nf.format(bad.value)} failed`, rest: of, cls: 'text-red-300' }
  if (!r.completed_at) return { big: `${nf.format(done.value)} done`, rest: of, cls: 'text-sky-300' }
  if (r.status === 'cancelled') return { big: 'Stopped', rest: `after ${nf.format(r.passed)} ${of} passed`, cls: 'text-ink-200' }
  return { big: `${nf.format(r.passed)} passed`, rest: r.skipped ? `, ${nf.format(r.skipped)} skipped` : '', cls: 'text-emerald-300' }
})
// Compared with recent runs of about the same size; the hub cannot know better.
const remaining = computed(() => {
  tick.value
  if (run.value.completed_at || !baseline.value.usual_ms) return ''
  const left = baseline.value.usual_ms - runDuration(run.value)
  if (left < 0) return 'taking longer than usual'
  return left < 60000 ? 'less than a minute left' : `about ${Math.round(left / 60000)} min left`
})

// ── lists ──
const tabs = computed(() => {
  const n = (...st) => tests.value.filter((t) => st.includes(t.status)).length
  return [
    { v: 'all', label: 'All', n: tests.value.length },
    { v: 'failed', label: 'Failed', n: n('failed', 'error'), cls: 'text-red-300' },
    { v: 'running', label: 'Running', n: n('running', 'pending'), cls: 'text-sky-300' },
    { v: 'passed', label: 'Passed', n: n('passed'), cls: 'text-emerald-300' },
    { v: 'other', label: 'Skipped', n: n('skipped', 'cancelled') },
  ].filter((t) => t.n || t.v === 'all' || t.v === filter.value)
})
const found = computed(() => {
  const text = q.value.trim().toLowerCase()
  if (!text) return tests.value
  return tests.value.filter((t) => [t.name, t.suite, t.suite_file, t.error_message].some((s) => s?.toLowerCase().includes(text)))
})
const shows = (v) => filter.value === 'all' || filter.value === v
const groups = computed(() => (shows('failed') ? groupFailures(found.value.filter(isFailed), baseline.value.tests) : []))
const running = computed(() => (shows('running') ? found.value.filter((t) => t.status === 'running') : []))
const rest = computed(() => [
  { v: 'running', label: 'Waiting', st: ['pending'] },
  { v: 'passed', label: 'Passed', st: ['passed'] },
  { v: 'other', label: 'Skipped', st: ['skipped', 'cancelled'] },
].filter((s) => shows(s.v)).map((s) => ({ ...s, tests: found.value.filter((t) => s.st.includes(t.status)) })).filter((s) => s.tests.length)
  .map((s) => ({ ...s, folders: byFolder(s.tests) })))
const empty = computed(() => !groups.value.length && !running.value.length && !rest.value.length)

// What the user opened or closed; the rest follows the filter: searching shows what it found.
const toggled = ref({})
const PREVIEW = 5
const isOpen = (key, initial = false) => toggled.value[key] ?? initial
const toggle = (key, initial) => { toggled.value = { ...toggled.value, [key]: !isOpen(key, initial) } }
const sectionOpen = (s) => isOpen(s.v + s.label, filter.value === s.v || !!q.value)
const folderOpen = (s, f) => isOpen(`${s.label}/${f.name}`, !!q.value && s.tests.length <= 50)
const visible = (g) => (isOpen(`g:${g.key}`) || g.tests.length <= PREVIEW + 1 || g.tests.slice(PREVIEW).some((t) => t.id === selected.value) ? g.tests : g.tests.slice(0, PREVIEW))

// ── a test beside the list ──
const selected = computed(() => Number(route.query.test) || 0)
const selectedTest = computed(() => tests.value.find((t) => t.id === selected.value))
const queue = computed(() => {
  const failed = groups.value.flatMap((g) => g.tests)
  if (failed.some((t) => t.id === selected.value)) return failed
  return [...running.value, ...rest.value.flatMap((s) => s.folders.flatMap((f) => f.tests))]
})
const position = computed(() => queue.value.findIndex((t) => t.id === selected.value))
function select(t) {
  const query = { ...route.query, test: t ? String(t.id) : undefined, step: undefined, file: undefined, view: undefined, layout: undefined }
  // The first test adds a step to go Back from; moving between tests does not.
  router[selected.value && t ? 'replace' : 'push']({ query })
}
function step(by) {
  const t = queue.value[position.value + by]
  if (!t) return
  select(t)
  requestAnimationFrame(() => document.querySelector(`[data-test="${t.id}"]`)?.scrollIntoView({ block: 'nearest' }))
}
function onKey(e) {
  if (!selectedTest.value || e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey || confirmDelete.value) return
  if (e.target.closest?.('input, textarea, select, [contenteditable], [role="slider"]')) return
  if (e.key === 'ArrowLeft') step(-1)
  else if (e.key === 'ArrowRight') step(1)
  else if (e.key === 'Escape') select(null)
}
onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))

function testDuration(t) {
  tick.value
  return t.status === 'running' && t.started_at ? Date.now() - t.started_at : t.duration_ms || undefined
}

async function stop() {
  try { await api.post(`/api/runs/${props.id}/stop`); toast('Run stopped') } catch (e) { toastError(e) }
}
async function rerun(what) {
  try {
    const r = await api.post(`/api/runs/${props.id}/rerun`, what)
    router.push(`/runs/${r.id}`)
  } catch (e) { toastError(e) }
}
async function del() {
  try { await api.del(`/api/runs/${props.id}`); toast('Run deleted'); router.push('/runs') } catch (e) { toastError(e) }
}
</script>

<template>
  <Spinner v-if="!run" />
  <template v-else>
    <PageHeader :title="title">
      <template #eyebrow>
        <div class="mb-1 flex items-center gap-1 text-xs text-ink-400">
          <template v-if="run.organization"><router-link :to="`/orgs/${run.organization}`" class="hover:text-ink-200">{{ run.organization }}</router-link><ChevronRight class="h-3 w-3" /></template>
          <template v-if="run.project"><router-link :to="`/projects/${run.project}`" class="hover:text-ink-200">{{ run.project }}</router-link><ChevronRight class="h-3 w-3" /></template>
          <router-link :to="run.project ? `/projects/${run.project}/runs` : '/runs'" class="hover:text-ink-200">Runs</router-link>
        </div>
      </template>
      <template #meta>
        <div class="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-ink-400">
          <RunOrigin v-if="run.origin.branch || run.origin.commit" :origin="run.origin" />
          <span :title="dateTime(run.started_at)">{{ ago(run.started_at) }}<template v-if="run.created_by"> by {{ run.created_by }}</template></span>
          <span v-if="run.rerun_of">re-run of <router-link class="link font-mono" :to="`/runs/${run.rerun_of}`">{{ run.rerun_of }}</router-link></span>
          <span class="font-mono" :title="run.version ? `Started by CLI ${run.version}` : undefined">{{ run.id }}</span>
          <router-link v-if="cloudUse" to="/admin/cloud" class="hover:text-ink-200" :title="cloudUse.servers.map((s) => `${s.id} (${s.type}): ${s.jobs} tests`).join('\n')">
            on <span class="text-ink-200">{{ cloudUse.servers.length }}</span> cloud server{{ cloudUse.servers.length > 1 ? 's' : '' }} · {{ cloudUse.jobs }} tests · <template v-if="cloudUse.price_unknown === cloudUse.servers.length">price unknown</template><template v-else>~<span class="font-mono text-ink-200">{{ money(cloudUse.cost, cloudUse.currency) }}</span><template v-if="cloudUse.price_unknown"> + {{ cloudUse.price_unknown }} of unknown price</template></template>
          </router-link>
        </div>
      </template>
      <button v-if="!run.completed_at" class="btn btn-danger" @click="stop"><Square class="h-4 w-4" />Stop</button>
      <template v-else>
        <button v-if="run.failed + run.errored + run.cancelled > 0" class="btn btn-primary" @click="rerun({ failed_only: true })"><RotateCcw class="h-4 w-4" />Re-run failed</button>
        <button class="btn" @click="rerun({})"><RotateCcw class="h-4 w-4" />Re-run all</button>
      </template>
      <button class="btn" :class="showPerformance && 'bg-ink-700'" @click="showPerformance = !showPerformance"><Gauge class="h-4 w-4" />Performance</button>
      <div class="group relative">
        <button class="btn"><Download class="h-4 w-4" />Reports</button>
        <div class="invisible absolute right-0 z-10 mt-1 w-52 rounded-lg border border-ink-700 bg-ink-850 p-1 opacity-0 shadow-xl transition group-focus-within:visible group-focus-within:opacity-100 group-hover:visible group-hover:opacity-100">
          <a :href="`/api/runs/${run.id}/report.html`" target="_blank" class="flex items-center gap-2 rounded-md px-3 py-2 text-sm hover:bg-ink-700"><FileText class="h-4 w-4 text-ink-400" />HTML report</a>
          <a :href="`/api/runs/${run.id}/report.xml`" class="flex items-center gap-2 rounded-md px-3 py-2 text-sm hover:bg-ink-700"><FileCode2 class="h-4 w-4 text-ink-400" />JUnit XML</a>
          <a :href="`/api/runs/${run.id}/artifacts.zip`" class="flex items-center gap-2 rounded-md px-3 py-2 text-sm hover:bg-ink-700"><Archive class="h-4 w-4 text-ink-400" />Artifacts (zip)</a>
        </div>
      </div>
      <button class="btn btn-ghost" title="Delete run" @click="confirmDelete = true"><Trash2 class="h-4 w-4" /></button>
    </PageHeader>

    <section class="card mb-4 p-4" aria-label="Result">
      <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <div class="text-2xl font-semibold tracking-tight" :class="result.cls">{{ result.big }}<span class="text-base font-normal text-ink-300">{{ result.rest.startsWith(',') ? '' : ' ' }}{{ result.rest }}</span></div>
        <span v-if="fresh" class="badge badge-red">{{ fresh }} new</span>
        <span v-if="fresh" class="text-xs text-ink-400">passed the last time on {{ branch }}</span>
        <div class="ml-auto text-sm text-ink-300">
          <template v-if="!run.completed_at"><template v-if="bad">{{ nf.format(done) }} done · </template><span class="text-sky-300">{{ run.running }} running</span> · </template>
          <span class="font-mono">{{ (tick, duration(runDuration(run))) }}</span><template v-if="remaining"> · {{ remaining }}</template>
        </div>
      </div>
      <RunProgress :run="run" height="h-2" class="mt-3" />
      <p v-if="!run.snapshots_ready" class="mt-2 text-xs text-amber-300">Waiting for the snapshots to be uploaded…</p>
    </section>

    <RunPerformance v-if="showPerformance" :key="`${run.id}-${run.completed_at}`" :run-id="run.id" />

    <div class="mb-3 flex flex-wrap items-center gap-3">
      <div class="flex max-w-full overflow-x-auto rounded-lg border border-ink-700 bg-ink-900 p-0.5">
        <button
          v-for="t in tabs" :key="t.v" type="button" :aria-pressed="filter === t.v" @click="filter = t.v"
          class="flex shrink-0 items-center gap-1.5 rounded-md px-3 py-1 text-sm font-medium transition"
          :class="filter === t.v ? 'bg-ink-700 text-white' : 'text-ink-400 hover:text-ink-100'"
        >{{ t.label }}<span class="text-xs" :class="t.cls">{{ nf.format(t.n) }}</span></button>
      </div>
      <div class="relative ml-auto w-full sm:w-80">
        <Search class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-500" />
        <input v-model="q" class="input py-1.5 pl-9" placeholder="Search test, folder or error…" aria-label="Search tests" />
      </div>
    </div>

    <div class="grid items-start gap-4" :class="selectedTest && 'lg:grid-cols-[minmax(18rem,24rem)_minmax(0,1fr)]'">
      <div class="min-w-0 space-y-3" :class="selectedTest && 'hidden lg:sticky lg:top-4 lg:block lg:max-h-[calc(100vh-2rem)] lg:overflow-y-auto'">
        <section v-for="g in groups" :key="g.key" class="card overflow-hidden border-red-500/30">
          <div class="flex items-start gap-3 bg-red-500/5 px-4 py-2.5">
            <div class="min-w-0 flex-1">
              <h2 class="line-clamp-3 text-sm font-medium text-red-100 [overflow-wrap:anywhere]">{{ g.title }}</h2>
              <div class="mt-0.5 text-xs text-ink-300">{{ g.tests.length }} {{ g.tests.length === 1 ? 'test' : 'tests' }}<template v-if="g.fresh"> · <span class="text-red-300">{{ g.fresh }} new</span></template><template v-if="g.known"> · {{ g.known }} also on {{ branch }}</template></div>
            </div>
            <button v-if="run.completed_at" type="button" class="btn btn-sm shrink-0" :title="`Run these ${g.tests.length} tests again`" @click="rerun({ test_ids: g.tests.map((t) => t.id) })"><RotateCcw class="h-3.5 w-3.5" />Re-run</button>
          </div>
          <RunTestRow v-for="t in visible(g)" :key="t.id" :test="t" :selected="t.id === selected" :compact="!!selectedTest" :message="g.varies" :before="baseline.tests[t.id]" :branch="branch" @open="select" />
          <button v-if="visible(g).length < g.tests.length" type="button" class="w-full border-t border-ink-800 px-4 py-2 text-left text-xs text-indigo-300 hover:bg-ink-850" @click="toggle(`g:${g.key}`)">Show all {{ g.tests.length }}</button>
        </section>

        <section v-if="running.length" class="card overflow-hidden">
          <h2 class="px-4 py-2.5 text-sm font-medium">Running now <span class="text-ink-400">{{ running.length }}</span></h2>
          <RunTestRow v-for="t in running" :key="t.id" :test="t" :selected="t.id === selected" :compact="!!selectedTest" :ms="testDuration(t)" @open="select" />
        </section>

        <section v-for="s in rest" :key="s.label" class="card overflow-hidden">
          <button type="button" class="flex w-full items-center gap-2 px-4 py-2.5 text-left hover:bg-ink-850" :aria-expanded="sectionOpen(s)" @click="toggle(s.v + s.label, filter === s.v || !!q)">
            <ChevronRight class="h-4 w-4 text-ink-400 transition" :class="sectionOpen(s) && 'rotate-90'" />
            <CheckCircle2 v-if="s.v === 'passed'" class="h-4 w-4 text-emerald-400" />
            <span class="text-sm font-medium">{{ s.label }}</span><span class="text-sm text-ink-400">{{ nf.format(s.tests.length) }}</span>
          </button>
          <div v-for="f in sectionOpen(s) ? s.folders : []" :key="f.name">
            <button type="button" class="flex w-full items-center gap-2 border-t border-ink-800 py-2 pl-8 pr-4 text-left text-sm hover:bg-ink-850" :aria-expanded="folderOpen(s, f)" @click="toggle(`${s.label}/${f.name}`, !!q && s.tests.length <= 50)">
              <ChevronRight class="h-3.5 w-3.5 shrink-0 text-ink-400 transition" :class="folderOpen(s, f) && 'rotate-90'" />
              <FolderOpen class="h-4 w-4 shrink-0 text-ink-500" />
              <span class="truncate text-ink-200" :title="f.name">{{ f.name }}</span>
              <span class="ml-auto shrink-0 text-xs text-ink-400">{{ f.tests.length }}</span>
            </button>
            <template v-if="folderOpen(s, f)"><RunTestRow v-for="t in f.tests" :key="t.id" :test="t" :selected="t.id === selected" :compact="!!selectedTest" class="pl-12" @open="select" /></template>
          </div>
        </section>
        <div v-if="empty" class="card py-10 text-center text-sm text-ink-400">No tests match the filter.</div>
      </div>

      <section v-if="selectedTest" class="min-w-0" aria-label="Selected test">
        <div class="mb-3 flex flex-wrap items-center gap-1 whitespace-nowrap">
          <button type="button" class="btn btn-sm lg:hidden" @click="select(null)"><ArrowLeft class="h-3.5 w-3.5" />All tests</button>
          <button type="button" class="btn btn-sm" :disabled="position <= 0" title="Previous test (←)" aria-label="Previous test" @click="step(-1)"><ArrowLeft class="h-3.5 w-3.5" /></button>
          <button type="button" class="btn btn-sm" :disabled="position < 0 || position >= queue.length - 1" title="Next test (→)" aria-label="Next test" @click="step(1)"><ArrowRight class="h-3.5 w-3.5" /></button>
          <span v-if="position >= 0" class="ml-2 text-xs text-ink-400">{{ position + 1 }} of {{ queue.length }}<template v-if="isFailed(selectedTest)"> failed</template></span>
          <button v-if="run.completed_at" type="button" class="btn btn-sm ml-auto" @click="rerun({ test_ids: [selected] })"><RotateCcw class="h-3.5 w-3.5" />Re-run test</button>
          <router-link :to="`/tests/${selected}`" class="btn btn-sm" :class="!run.completed_at && 'ml-auto'" title="Open on its own page" aria-label="Open on its own page"><Maximize2 class="h-3.5 w-3.5" /></router-link>
          <button type="button" class="btn btn-sm hidden lg:inline-flex" title="Close (Esc)" aria-label="Close" @click="select(null)"><X class="h-3.5 w-3.5" /></button>
        </div>
        <TestView :id="String(selected)" embedded />
      </section>
    </div>

    <Modal v-if="confirmDelete" title="Delete run" @close="confirmDelete = false">
      <p class="text-sm text-ink-300">Delete run <span class="font-mono">{{ run.id }}</span> with all results, logs and artifacts? This cannot be undone.</p>
      <template #footer>
        <button class="btn" @click="confirmDelete = false">Cancel</button>
        <button class="btn btn-danger" @click="del">Delete</button>
      </template>
    </Modal>
  </template>
</template>
