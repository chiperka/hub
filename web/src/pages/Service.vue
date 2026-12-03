<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { api } from '../api'
import { bytes, duration, ago } from '../format'
import PageHeader from '../components/PageHeader.vue'
import Spinner from '../components/Spinner.vue'
import TimeChart from '../components/TimeChart.vue'

const data = ref(null)
const error = ref('')
async function load() {
  try { data.value = await api.get('/api/service'); error.value = '' } catch (e) { error.value = e.message || String(e) }
}
onMounted(load)
const timer = setInterval(load, 10_000)
onBeforeUnmount(() => clearInterval(timer))

const samples = computed(() => data.value?.samples || [])
const last = computed(() => samples.value[samples.value.length - 1] || {})
const series = (key) => samples.value.map((s) => ({ ts: s.ts, v: s[key] }))

const C = { indigo: 'rgb(129 140 248)', emerald: 'rgb(52 211 153)', amber: 'rgb(251 191 36)', rose: 'rgb(251 113 133)', sky: 'rgb(56 189 248)' }

const tiles = computed(() => {
  const d = data.value
  if (!d) return []
  const m = d.memory, k = d.disk
  const used = k.fs_total - k.fs_free
  return [
    { label: 'Requests', value: `${(last.value.req_per_s ?? 0).toFixed(1)}/s`, note: `${d.inflight} in flight` + (d.oldest_ms > 2000 ? `, oldest ${duration(d.oldest_ms)}` : ''), warn: d.oldest_ms > 10000 },
    { label: 'Worker requests', value: duration(last.value.worker_avg_ms ?? 0), note: 'average answer time', warn: last.value.worker_avg_ms > 1000 },
    { label: 'Hub CPU', value: `${Math.round(last.value.cpu_pct ?? 0)}%`, note: `of one core · machine load ${(last.value.load1 ?? 0).toFixed(1)} on ${d.cpus} cores`, warn: last.value.load1 > d.cpus },
    { label: 'Memory', value: bytes(m.rss), note: m.host_total ? `machine ${bytes(m.host_available)} free of ${bytes(m.host_total)}` : `heap ${bytes(m.heap)}` },
    { label: 'Database', value: bytes(k.db + k.wal), note: `WAL ${bytes(k.wal)} · waits ${d.db.WaitCount}`, warn: k.wal > 512 * 1024 * 1024 },
    { label: 'Disk', value: `${bytes(k.fs_free)} free`, note: `${Math.round((used / k.fs_total) * 100)}% of ${bytes(k.fs_total)} used`, warn: k.fs_free < 5 * 1024 * 1024 * 1024 },
  ]
})

const routes = computed(() => {
  const r = data.value?.routes || {}
  return Object.entries(r)
    .map(([key, t]) => ({ key, phase: key.includes(':'), ...t, avg: t.count ? t.total_ms / t.count : 0 }))
    .sort((a, b) => {
      const ra = a.key.split(':')[0], rb = b.key.split(':')[0]
      if (ra !== rb) return (r[rb]?.total_ms || 0) - (r[ra]?.total_ms || 0)
      return a.phase - b.phase || a.key.localeCompare(b.key)
    })
})

const diskRows = computed(() => {
  const k = data.value?.disk
  if (!k) return []
  const rows = [{ name: 'database', size: k.db }, { name: 'database WAL', size: k.wal }]
  for (const [name, size] of Object.entries(k.scan?.dirs || {})) rows.push({ name: name + '/', size })
  const max = Math.max(1, ...rows.map((r) => r.size))
  return rows.sort((a, b) => b.size - a.size).map((r) => ({ ...r, pct: (r.size / max) * 100 }))
})

const tunnels = computed(() => Object.entries(data.value?.tunnels || {}).map(([id, t]) => ({ id, ...t })).sort((a, b) => b.bytes_in - a.bytes_in))
</script>

<template>
  <PageHeader title="Service" subtitle="How busy the hub itself is: requests, CPU, memory, database and disk. Charts cover the last hour.">
    <template #meta>
      <p v-if="data" class="mt-1 text-xs text-ink-500">version {{ data.version }} · {{ data.go }} · up since {{ ago(data.started_at) }}</p>
    </template>
  </PageHeader>

  <div v-if="error" class="card mb-4 border-red-500/40 p-4 text-sm text-red-300">{{ error }}</div>
  <Spinner v-if="!data" />
  <template v-else>
    <div class="mb-6 grid gap-px overflow-hidden rounded-xl border border-ink-700/70 bg-ink-800 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
      <div v-for="t in tiles" :key="t.label" class="bg-ink-900 p-4">
        <div class="text-xs font-medium uppercase tracking-wide text-ink-400">{{ t.label }}</div>
        <div class="mt-1 text-lg font-semibold" :class="t.warn ? 'text-amber-300' : 'text-white'">{{ t.value }}</div>
        <div class="mt-0.5 text-xs text-ink-500">{{ t.note }}</div>
      </div>
    </div>

    <div class="mb-6 grid gap-4 lg:grid-cols-2">
      <TimeChart title="Requests per second" unit="/s" :series="[{ label: 'all', color: C.indigo, values: series('req_per_s') }]" />
      <TimeChart title="Worker request time" unit=" ms" :digits="0" :series="[{ label: 'average', color: C.emerald, values: series('worker_avg_ms') }]" />
      <TimeChart title="CPU" :series="[{ label: 'hub % of a core', color: C.sky, values: series('cpu_pct') }, { label: 'machine load', color: C.amber, values: series('load1') }]" />
      <TimeChart title="Hub memory" unit=" MB" :digits="0" :series="[{ label: 'resident', color: C.indigo, values: series('rss_mb') }]" />
      <TimeChart title="Waiting for the database" unit=" ms" :digits="0" :series="[{ label: 'per 10 s', color: C.rose, values: series('db_wait_ms') }]" />
      <TimeChart title="Cloud tunnels" unit=" Mbit/s" :series="[{ label: 'to hub', color: C.emerald, values: series('tunnel_in_mbit') }, { label: 'to servers', color: C.sky, values: series('tunnel_out_mbit') }]" />
      <TimeChart title="Requests in flight" :digits="0" :series="[{ label: 'in flight', color: C.amber, values: series('inflight') }, { label: 'slow (> 2 s)', color: C.rose, values: series('slow') }]" />
      <TimeChart title="Goroutines" :digits="0" :series="[{ label: 'goroutines', color: C.indigo, values: series('goroutines') }]" />
    </div>

    <div class="mb-6 grid gap-4 lg:grid-cols-2">
      <div class="card">
        <div class="card-header">
          <div class="card-title">Disk</div>
          <div class="text-xs text-ink-500">
            <template v-if="data.disk.scan.scanned_at">{{ data.disk.scan.files.toLocaleString() }} files, counted {{ ago(data.disk.scan.scanned_at) }} in {{ duration(data.disk.scan.scan_ms) }}</template>
            <template v-else>counting…</template>
          </div>
        </div>
        <div class="space-y-2 p-4">
          <div v-for="r in diskRows" :key="r.name" class="grid grid-cols-[9rem_1fr_5rem] items-center gap-3 text-sm">
            <span class="truncate text-ink-300">{{ r.name }}</span>
            <div class="h-2 rounded-full bg-ink-800"><div class="h-2 rounded-full bg-indigo-400" :style="{ width: r.pct + '%' }" /></div>
            <span class="text-right tabular-nums text-ink-100">{{ bytes(r.size) }}</span>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-header"><div class="card-title">Cloud tunnels</div><div class="text-xs text-ink-500">since the hub started</div></div>
        <div v-if="!tunnels.length" class="p-4 text-sm text-ink-500">No cloud server has connected yet.</div>
        <table v-else class="w-full text-sm">
          <thead class="text-left text-xs text-ink-400"><tr><th class="px-4 py-2 font-medium">Server</th><th class="px-4 py-2 text-right font-medium">To hub</th><th class="px-4 py-2 text-right font-medium">To server</th><th class="px-4 py-2 text-right font-medium">Connections</th></tr></thead>
          <tbody>
            <tr v-for="t in tunnels" :key="t.id" class="border-t border-ink-800">
              <td class="px-4 py-1.5 font-mono text-xs">{{ t.id }}</td>
              <td class="px-4 py-1.5 text-right tabular-nums">{{ bytes(t.bytes_in) }}</td>
              <td class="px-4 py-1.5 text-right tabular-nums">{{ bytes(t.bytes_out) }}</td>
              <td class="px-4 py-1.5 text-right tabular-nums">{{ t.conns }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="card mb-6 overflow-x-auto">
      <div class="card-header"><div class="card-title">Requests by route</div><div class="text-xs text-ink-500">since the hub started · indented rows are parts of the request above</div></div>
      <table class="w-full text-sm">
        <thead class="text-left text-xs text-ink-400">
          <tr>
            <th class="px-4 py-2 font-medium">Route</th>
            <th class="px-4 py-2 text-right font-medium">Count</th>
            <th class="px-4 py-2 text-right font-medium">Average</th>
            <th class="px-4 py-2 text-right font-medium">Max</th>
            <th class="px-4 py-2 text-right font-medium">Slow</th>
            <th class="px-4 py-2 text-right font-medium">Errors</th>
            <th class="px-4 py-2 text-right font-medium">Received</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in routes" :key="r.key" class="border-t border-ink-800" :class="r.phase ? 'text-ink-400' : ''">
            <td class="px-4 py-1.5 font-mono text-xs" :class="r.phase ? 'pl-10' : ''">{{ r.phase ? '↳ ' + r.key.split(':')[1] : r.key }}</td>
            <td class="px-4 py-1.5 text-right tabular-nums">{{ r.count.toLocaleString() }}</td>
            <td class="px-4 py-1.5 text-right tabular-nums">{{ duration(r.avg) }}</td>
            <td class="px-4 py-1.5 text-right tabular-nums">{{ duration(r.max_ms) }}</td>
            <td class="px-4 py-1.5 text-right tabular-nums" :class="r.slow ? 'text-amber-300' : 'text-ink-500'">{{ r.slow }}</td>
            <td class="px-4 py-1.5 text-right tabular-nums" :class="r.errors ? 'text-red-300' : 'text-ink-500'">{{ r.errors }}</td>
            <td class="px-4 py-1.5 text-right tabular-nums">{{ r.bytes ? bytes(r.bytes) : '' }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </template>
</template>
