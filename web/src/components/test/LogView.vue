<script setup>
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { Check, Search } from 'lucide-vue-next'
import { ansiToHTML } from '../../lib/ansi'
import { useQuery, useQueryList } from '../../lib/query'

const props = defineProps({ logs: Array, pending: Boolean })
const box = ref(null)
const follow = ref(props.pending)
const q = useQuery('q')
const level = useQuery('level')

// ── services ──
const OWN = '-' // entries of the worker itself, which belong to no service
const selected = useQueryList('service')
const services = computed(() => {
  const n = new Map()
  for (const l of props.logs) n.set(l.service || OWN, (n.get(l.service || OWN) || 0) + 1)
  for (const s of selected.value) if (!n.has(s)) n.set(s, 0) // from a link; it may still log something
  return [...n].map(([name, count]) => ({ name, count })).sort((a, b) => (b.name === OWN) - (a.name === OWN) || a.name.localeCompare(b.name))
})
const palette = ['badge-violet', 'badge-sky', 'badge-green', 'badge-amber', 'badge-pink', 'badge-teal']
const colors = computed(() => Object.fromEntries(services.value.filter((s) => s.name !== OWN).map((s, i) => [s.name, palette[i % palette.length]])))
const colorOf = (name) => colors.value[name] || 'badge-neutral'
function toggle(name) {
  selected.value = selected.value.includes(name) ? selected.value.filter((s) => s !== name) : [...selected.value, name]
}
const problems = computed(() => props.logs.filter((l) => /^(warn|error|fail)/.test(l.level)).length)
const shown = computed(() => {
  const s = q.value.toLowerCase()
  return props.logs.filter((l) => (!selected.value.length || selected.value.includes(l.service || OWN)) && (!level.value || /^(warn|error|fail)/.test(l.level)) && (!s || JSON.stringify(l).toLowerCase().includes(s)))
})
function scroll() { if (follow.value && box.value) box.value.scrollTop = box.value.scrollHeight }
watch(() => props.logs.length, () => nextTick(scroll))
onMounted(scroll)
const cls = (l) => ({ error: 'text-red-300', fail: 'text-red-300', warn: 'text-amber-300', warning: 'text-amber-300', debug: 'text-ink-500' }[l] || 'text-ink-400')
const row = (l) => ({ error: 'bg-red-500/10', fail: 'bg-red-500/10', warn: 'bg-amber-500/5', warning: 'bg-amber-500/5' }[l] || 'hover:bg-ink-900')
const time = (ms) => (ms == null ? '' : (ms / 1000).toFixed(3).padStart(8, ' '))
</script>

<template>
  <div>
    <div class="flex flex-wrap items-center gap-3 border-b border-ink-700/70 px-4 py-2">
      <div class="relative w-64"><Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-ink-500" /><input v-model="q" class="input py-1 pl-8 text-xs" placeholder="Filter logs…" aria-label="Filter logs" /></div>
      <div class="seg"><button type="button" :aria-pressed="!level" @click="level = ''">All</button><button type="button" :aria-pressed="!!level" @click="level = 'problems'">Warnings and errors <span class="text-ink-400">{{ problems }}</span></button></div>
      <label class="ml-auto flex items-center gap-2 text-xs text-ink-400"><input v-model="follow" type="checkbox" class="accent-indigo-500" />Follow</label>
    </div>
    <div v-if="services.length > 1" class="flex flex-wrap items-center gap-1.5 border-b border-ink-700/70 px-4 py-2" role="group" aria-label="Services">
      <button type="button" class="badge px-2 py-1 ring-1 ring-inset transition" :class="selected.length ? 'text-ink-400 ring-ink-700 hover:text-ink-100' : 'badge-neutral ring-ink-400 text-ink-100'" :aria-pressed="!selected.length" @click="selected = []">All services</button>
      <button
        v-for="s in services" :key="s.name" type="button" :aria-pressed="selected.includes(s.name)" @click="toggle(s.name)"
        class="badge px-2 py-1 ring-1 ring-inset transition" :class="[colorOf(s.name), selected.includes(s.name) ? 'ring-current' : 'ring-transparent', selected.length && !selected.includes(s.name) && 'opacity-50 hover:opacity-100']"
      ><Check v-if="selected.includes(s.name)" class="h-3 w-3" />{{ s.name === OWN ? 'test steps' : s.name }}<span class="font-mono opacity-70">{{ s.count }}</span></button>
    </div>
    <div ref="box" class="max-h-[70vh] overflow-auto bg-ink-950 p-2 font-mono text-xs leading-relaxed">
      <div v-if="!shown.length" class="p-6 text-center text-ink-400">{{ logs.length ? 'No entries match the filter.' : pending ? 'No log entries yet.' : 'No log entries.' }}</div>
      <div v-for="(l, i) in shown" :key="i" class="flex gap-3 rounded px-2" :class="row(l.level)">
        <span class="shrink-0 whitespace-pre text-ink-500">{{ time(l.relative_ms) }}</span>
        <span class="w-10 shrink-0" :class="cls(l.level)">{{ l.level }}</span>
        <span v-if="l.service" class="badge h-fit shrink-0" :class="colorOf(l.service)">{{ l.service }}</span>
        <span v-if="l.step" class="shrink-0 text-sky-300">{{ l.step }}</span>
        <!-- eslint-disable-next-line vue/no-v-html -- ansiToHTML() escapes the text -->
        <span class="min-w-0 whitespace-pre-wrap text-ink-200 [overflow-wrap:anywhere]" v-html="ansiToHTML(l.message || '')" />
      </div>
    </div>
  </div>
</template>
