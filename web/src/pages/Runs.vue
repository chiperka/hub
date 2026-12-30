<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { PlayCircle, Search } from 'lucide-vue-next'
import { api } from '../api'
import { refreshOn } from '../live'
import { ago, dateTime, duration, runDuration } from '../format'
import PageHeader from '../components/PageHeader.vue'
import StatusBadge from '../components/StatusBadge.vue'
import RunOrigin from '../components/RunOrigin.vue'
import RunProgress from '../components/RunProgress.vue'
import EmptyState from '../components/EmptyState.vue'
import Spinner from '../components/Spinner.vue'

const props = defineProps({ slug: String, org: String }) // of a project, of an organization, or all
const route = useRoute()
const router = useRouter()
const PAGE = 50

const f = reactive({ branch: route.query.branch || '', status: route.query.status || '', q: route.query.q || '', page: 0 })
const runs = ref(null)
const total = ref(0)
const branches = ref([])

const statuses = [
  { v: '', label: 'All' },
  { v: 'active', label: 'Running' },
  { v: 'passed', label: 'Passed' },
  { v: 'failed', label: 'Failed' },
  { v: 'cancelled', label: 'Cancelled' },
]

async function load() {
  const p = new URLSearchParams({ limit: PAGE, offset: f.page * PAGE })
  if (props.slug) p.set('project', props.slug)
  if (props.org) p.set('org', props.org)
  if (f.branch) p.set('branch', f.branch)
  if (f.status) p.set('status', f.status)
  if (f.q) p.set('q', f.q)
  const res = await api.get('/api/runs?' + p)
  runs.value = res.runs
  total.value = res.total
}

let qTimer
watch(() => [f.branch, f.status], () => { f.page = 0; sync(); load() })
watch(() => f.q, () => { clearTimeout(qTimer); qTimer = setTimeout(() => { f.page = 0; sync(); load() }, 250) })
watch(() => f.page, load)

function sync() {
  const q = {}
  if (f.branch) q.branch = f.branch
  if (f.status) q.status = f.status
  if (f.q) q.q = f.q
  router.replace({ query: q })
}

onMounted(async () => {
  load()
  if (props.slug) branches.value = (await api.get(`/api/projects/${props.slug}`)).branches.map((b) => b.name)
})
refreshOn('runs', load, 600)
</script>

<template>
  <PageHeader title="Runs" :subtitle="slug ? undefined : org ? 'Runs of all projects of the organization.' : 'Runs of all your organizations.'" />

  <div class="mb-4 flex flex-wrap items-center gap-3">
    <div class="flex rounded-lg border border-ink-700 bg-ink-900 p-0.5">
      <button
        v-for="s in statuses" :key="s.v" @click="f.status = s.v"
        class="rounded-md px-3 py-1 text-sm font-medium transition"
        :class="f.status === s.v ? 'bg-ink-700 text-white' : 'text-ink-400 hover:text-ink-100'"
      >{{ s.label }}</button>
    </div>
    <select v-if="branches.length || f.branch" v-model="f.branch" class="input w-auto min-w-40 max-w-72 py-1.5" aria-label="Branch">
      <option value="">All branches</option>
      <option v-if="f.branch && !branches.includes(f.branch)" :value="f.branch">{{ f.branch }}</option>
      <option v-for="b in branches" :key="b" :value="b">{{ b }}</option>
    </select>
    <div class="relative ml-auto w-full sm:w-72">
      <Search class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-500" />
      <input v-model="f.q" class="input py-1.5 pl-9" placeholder="Search run, branch, commit or test…" />
    </div>
  </div>

  <div class="card overflow-hidden">
    <Spinner v-if="!runs" />
    <EmptyState v-else-if="!runs.length" :icon="PlayCircle" title="No runs found" text="Runs appear here as soon as the CLI submits them." />
    <div v-else class="overflow-x-auto">
      <table class="table">
        <thead>
          <tr>
            <th class="w-32">Status</th>
            <th>Run</th>
            <th v-if="!slug" class="hidden lg:table-cell">Project</th>
            <th class="w-64">Progress</th>
            <th class="hidden text-right md:table-cell">Duration</th>
            <th class="hidden text-right md:table-cell">Started</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in runs" :key="r.id" class="clickable" @click="router.push(`/runs/${r.id}`)">
            <td><StatusBadge :status="r.status" /></td>
            <td>
              <div v-if="r.origin.commit" class="text-xs text-ink-100"><RunOrigin :origin="r.origin" :links="false" /></div>
              <div v-if="r.origin.commit_title" class="mt-0.5 max-w-md truncate text-xs text-ink-300">{{ r.origin.commit_title }}</div>
              <div class="font-mono" :class="r.origin.commit ? 'mt-0.5 text-[11px] text-ink-400' : 'text-xs text-ink-100'">{{ r.id }}</div>
              <div class="mt-0.5 text-[11px] text-ink-400">
                {{ r.source }}<template v-if="r.created_by"> · {{ r.created_by }}</template><template v-if="r.version"> · cli {{ r.version }}</template>
              </div>
            </td>
            <td v-if="!slug" class="hidden lg:table-cell"><span class="rounded-md bg-ink-800 px-2 py-0.5 text-xs text-ink-200"><template v-if="!org && r.organization">{{ r.organization }}/</template>{{ r.project || '—' }}</span></td>
            <td>
              <RunProgress :run="r" />
              <div class="mt-1 flex gap-3 text-[11px] text-ink-400">
                <span class="text-emerald-300">{{ r.passed }} passed</span>
                <span v-if="r.failed + r.errored" class="text-red-300">{{ r.failed + r.errored }} failed</span>
                <span v-if="r.running + r.pending" class="text-sky-300">{{ r.running + r.pending }} left</span>
                <span class="ml-auto">{{ r.total }} total</span>
              </div>
            </td>
            <td class="hidden text-right font-mono text-xs text-ink-300 md:table-cell">{{ duration(runDuration(r)) }}</td>
            <td class="hidden text-right text-xs text-ink-400 md:table-cell" :title="dateTime(r.started_at)">{{ ago(r.started_at) }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-if="total > PAGE" class="flex items-center justify-between border-t border-ink-700/70 px-4 py-2.5 text-xs text-ink-400">
      <span>{{ f.page * PAGE + 1 }}–{{ Math.min(total, (f.page + 1) * PAGE) }} of {{ total }}</span>
      <div class="flex gap-2">
        <button class="btn btn-sm" :disabled="f.page === 0" @click="f.page--">Previous</button>
        <button class="btn btn-sm" :disabled="(f.page + 1) * PAGE >= total" @click="f.page++">Next</button>
      </div>
    </div>
  </div>
</template>
