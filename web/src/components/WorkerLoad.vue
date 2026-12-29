<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { api } from '../api'
import Modal from './Modal.vue'
import Spinner from './Spinner.vue'
import TimeChart from './TimeChart.vue'

// The last hour of a worker's machine.
const props = defineProps({ worker: Object })
defineEmits(['close'])
const samples = ref(null)
const error = ref('')
async function load() {
  try { samples.value = (await api.get(`/api/workers/${props.worker.id}/metrics?minutes=60`)).samples; error.value = '' } catch (e) { error.value = e.message || String(e) }
}
onMounted(load)
const timer = setInterval(load, 15_000)
onBeforeUnmount(() => clearInterval(timer))

const C = { indigo: 'rgb(129 140 248)', emerald: 'rgb(52 211 153)', amber: 'rgb(251 191 36)', rose: 'rgb(251 113 133)', sky: 'rgb(56 189 248)' }
const line = (label, color, get) => ({ label, color, values: samples.value.map((s) => ({ ts: s.ts, v: get(s) })) })
const charts = computed(() => [
  { title: 'Tests', digits: 0, series: [line('running', C.sky, (s) => s.jobs), line('weight', C.indigo, (s) => s.weight)] },
  { title: 'CPU', unit: '%', series: [line('used', C.sky, (s) => s.cpu_pct), line('tasks waiting', C.rose, (s) => s.wait_cpu_pct)] },
  { title: 'Memory', unit: ' GB', series: [line('available', C.emerald, (s) => s.mem_avail_mb / 1024), line('swap used', C.rose, (s) => s.swap_used_mb / 1024)] },
  { title: 'Disk', unit: '%', series: [line('busy', C.amber, (s) => s.disk_util_pct), line('tasks waiting', C.rose, (s) => s.wait_io_pct)] },
  { title: 'Disk traffic', unit: ' MB/s', series: [line('read', C.emerald, (s) => s.disk_read_mb), line('write', C.amber, (s) => s.disk_write_mb)] },
  { title: 'Disk operations', unit: '/s', digits: 0, series: [line('IOPS', C.indigo, (s) => s.disk_iops)] },
])
</script>

<template>
  <Modal :title="`${worker.name} — last hour`" wide @close="$emit('close')">
    <div v-if="error" class="text-sm text-red-300">{{ error }}</div>
    <Spinner v-else-if="!samples" />
    <p v-else-if="!samples.length" class="text-sm text-ink-400">No measurements yet. The worker sends them with its heartbeat; workers older than 2.12.0 do not.</p>
    <div v-else class="grid gap-3 sm:grid-cols-2">
      <TimeChart v-for="c in charts" :key="c.title" v-bind="c" />
    </div>
  </Modal>
</template>
