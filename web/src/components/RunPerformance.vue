<script setup>
import { computed, onMounted, ref } from 'vue'
import { api } from '../api'
import { duration } from '../format'
import Spinner from './Spinner.vue'
import TimeChart from './TimeChart.vue'

// Where the time of a run went: phases, commands, services and the machines.
const props = defineProps({ runId: String })
const data = ref(null)
const error = ref('')
onMounted(async () => {
  try { data.value = await api.get(`/api/runs/${props.runId}/performance`) } catch (e) { error.value = e.message || String(e) }
})

const pct = (part) => (data.value?.total_ms ? (part / data.value.total_ms) * 100 : 0)
const busy = computed(() => [{ label: 'running tests', color: 'rgb(56 189 248)', values: (data.value?.busy || []).map((p) => ({ ts: p.ts, v: p.jobs })) }])
const lists = computed(() => [
  { title: 'Parts of the tests', rows: data.value.phases },
  { title: 'Commands that took the most time', rows: data.value.commands, mono: true },
])
const gb = (mb) => `${(mb / 1024).toFixed(1)} GB`
const measured = computed(() => data.value.workers.some((w) => w.samples))
</script>

<template>
  <div v-if="error" class="card mb-4 border-red-500/40 p-4 text-sm text-red-300">{{ error }}</div>
  <Spinner v-else-if="!data" />
  <div v-else-if="!data.jobs" class="card mb-4 p-4 text-sm text-ink-400">No test has started yet.</div>
  <div v-else class="mb-4 space-y-4">
    <TimeChart title="Tests running at once" :digits="0" :series="busy" />

    <div class="grid items-start gap-4 lg:grid-cols-2">
      <div v-for="l in lists" :key="l.title" class="card">
        <div class="card-header"><div class="card-title">{{ l.title }}</div><div class="text-xs text-ink-500">share of {{ duration(data.total_ms) }} of test time</div></div>
        <div class="space-y-2.5 p-4">
          <div v-for="r in l.rows" :key="r.name" class="text-sm">
            <div class="flex items-baseline justify-between gap-3">
              <span class="truncate text-ink-200" :class="l.mono && 'font-mono text-xs'" :title="r.name">{{ r.name }}</span>
              <span class="shrink-0 text-xs tabular-nums text-ink-400">{{ r.count }}× · avg {{ duration(r.avg_ms) }} · max {{ duration(r.max_ms) }} · <b class="text-ink-100">{{ pct(r.total_ms).toFixed(1) }}%</b></span>
            </div>
            <div class="mt-1 h-1.5 rounded-full bg-ink-800"><div class="h-1.5 rounded-full bg-indigo-400" :style="{ width: Math.min(100, pct(r.total_ms)) + '%' }" /></div>
          </div>
          <div v-if="!l.rows.length" class="text-sm text-ink-500">Nothing recorded.</div>
        </div>
      </div>
    </div>

    <div class="card overflow-x-auto">
      <div class="card-header"><div class="card-title">Workers</div><div class="text-xs text-ink-500">averages while the worker had tests of this run<template v-if="!measured"> · machine load needs a newer worker</template></div></div>
      <table class="w-full whitespace-nowrap text-sm">
        <thead class="text-left text-xs text-ink-400">
          <tr>
            <th class="px-4 py-2 font-medium">Worker</th>
            <th v-for="h in ['Tests', 'Avg test', 'Started after', 'Done before end', 'Slots used', 'CPU', 'Waiting for CPU', 'Disk busy', 'Waiting for disk', 'IOPS avg / max', 'Least free memory']" :key="h" class="px-2 py-2 text-right font-medium">{{ h }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="w in data.workers" :key="w.id" class="border-t border-ink-800 tabular-nums">
            <td class="px-4 py-1.5" :title="w.id">{{ w.name }}</td>
            <td class="px-2 py-1.5 text-right">{{ w.jobs }}</td>
            <td class="px-2 py-1.5 text-right">{{ duration(w.avg_job_ms) }}</td>
            <td class="px-2 py-1.5 text-right">{{ duration(Math.max(0, w.first_at - data.from)) }}</td>
            <td class="px-2 py-1.5 text-right">{{ duration(Math.max(0, data.to - w.last_at)) }}</td>
            <td class="px-2 py-1.5 text-right">{{ w.concurrency ? w.slots_pct + '%' : '—' }}</td>
            <template v-if="w.samples">
              <td class="px-2 py-1.5 text-right">{{ w.cpu_pct }}%</td>
              <td class="px-2 py-1.5 text-right">{{ w.wait_cpu_pct }}%</td>
              <td class="px-2 py-1.5 text-right" :class="w.disk_util_pct > 80 && 'text-amber-300'">{{ w.disk_util_pct }}%</td>
              <td class="px-2 py-1.5 text-right" :class="w.wait_io_pct > 30 && 'text-amber-300'">{{ w.wait_io_pct }}%</td>
              <td class="px-2 py-1.5 text-right">{{ Math.round(w.disk_iops) }} / {{ Math.round(w.max_disk_iops) }}</td>
              <td class="px-2 py-1.5 text-right" :class="w.min_mem_avail_mb < w.mem_total_mb * 0.1 && 'text-amber-300'">{{ gb(w.min_mem_avail_mb) }} of {{ gb(w.mem_total_mb) }}</td>
            </template>
            <td v-else colspan="6" class="px-2 py-1.5 text-right text-ink-500">not measured</td>
          </tr>
        </tbody>
      </table>
    </div>

    <div class="grid items-start gap-4 lg:grid-cols-2">
      <div class="card">
        <div class="card-header"><div class="card-title">Starting services</div><div class="text-xs text-ink-500">averages</div></div>
        <table class="w-full text-sm">
          <thead class="text-left text-xs text-ink-400"><tr><th class="px-4 py-2 font-medium">Service</th><th v-for="h in ['Count', 'Image', 'Container', 'Until healthy']" :key="h" class="px-4 py-2 text-right font-medium">{{ h }}</th></tr></thead>
          <tbody>
            <tr v-for="s in data.services" :key="s.name" class="border-t border-ink-800 tabular-nums">
              <td class="px-4 py-1.5">{{ s.name }}</td>
              <td class="px-4 py-1.5 text-right">{{ s.count }}</td>
              <td class="px-4 py-1.5 text-right">{{ duration(s.image_ms) }}</td>
              <td class="px-4 py-1.5 text-right">{{ duration(s.start_ms) }}</td>
              <td class="px-4 py-1.5 text-right">{{ duration(s.health_ms) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="card">
        <div class="card-header"><div class="card-title">Slowest tests</div></div>
        <router-link v-for="t in data.slowest" :key="t.test_id" :to="`/tests/${t.test_id}`" class="flex justify-between gap-3 border-b border-ink-800 px-4 py-1.5 text-sm last:border-b-0 hover:bg-ink-850">
          <span class="truncate">{{ t.name }}</span><span class="shrink-0 font-mono text-xs text-ink-400">{{ duration(t.duration_ms) }}</span>
        </router-link>
      </div>
    </div>
  </div>
</template>
