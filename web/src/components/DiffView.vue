<script setup>
import { computed, ref } from 'vue'
import { compare, parse, rowsOf } from '../lib/diff'

const props = defineProps({
  before: String, after: String, // either both contents …
  patch: String, // … or a finished diff
  name: String,
  beforeLabel: { type: String, default: 'Before' }, afterLabel: { type: String, default: 'After' },
  maxHeight: { type: String, default: '36rem' },
})
const split = ref(localStorage.getItem('chiperka.diff') !== 'unified')
function setSplit(v) { split.value = v; localStorage.setItem('chiperka.diff', v ? 'split' : 'unified') }

const result = computed(() => {
  if (props.patch == null) return compare(props.before ?? '', props.after ?? '', props.name)
  const hunks = parse(props.patch)
  return { hunks: hunks || [], note: hunks ? (hunks.length ? '' : 'No changes.') : 'The diff cannot be read.' }
})
const hunks = computed(() => result.value.hunks.map((h) => ({ title: `@@ −${h.oldStart},${h.oldLines} +${h.newStart},${h.newLines} @@`, rows: rowsOf(h) })))
const count = computed(() => {
  let del = 0
  let add = 0
  for (const h of hunks.value) for (const r of h.rows) if (!r.same) { if (r.left) del++; if (r.right) add++ }
  return { del, add }
})
// Unified view: all removed lines of a block come before the added ones.
function unified(rows) {
  const out = []
  let add = []
  for (const r of rows) {
    if (r.same) { out.push(...add, { sign: ' ', ...r.right, old: r.left.no }); add = []; continue }
    if (r.left) out.push({ sign: '-', ...r.left, old: r.left.no, no: '' })
    if (r.right) add.push({ sign: '+', ...r.right, old: '' })
  }
  return [...out, ...add]
}
const cls = (sign) => ({ '-': 'bg-red-500/10', '+': 'bg-emerald-500/10' }[sign] || '')
const cell = 'min-w-0 whitespace-pre-wrap pr-2 [overflow-wrap:anywhere]'
</script>

<!-- eslint-disable vue/no-v-html -- built from escaped text, see rowsOf() -->
<template>
  <div class="overflow-hidden rounded-lg border border-ink-700/70 bg-ink-950">
    <div class="flex flex-wrap items-center gap-3 border-b border-ink-700/70 bg-ink-900 px-3 py-1.5 text-xs">
      <template v-if="hunks.length">
        <span class="font-mono text-red-300">−{{ count.del }}</span>
        <span class="font-mono text-emerald-300">+{{ count.add }}</span>
      </template>
      <span v-if="result.note" class="text-ink-300">{{ result.note }}</span>
      <div v-if="hunks.length" class="seg ml-auto">
        <button type="button" :aria-pressed="split" @click="setSplit(true)">Side by side</button>
        <button type="button" :aria-pressed="!split" @click="setSplit(false)">Unified</button>
      </div>
      <slot name="toolbar" />
    </div>
    <div v-if="hunks.length" class="overflow-auto font-mono text-xs leading-relaxed text-ink-200" :style="{ maxHeight }">
      <div v-if="split" class="grid grid-cols-2 border-b border-ink-800 text-[11px] text-ink-400">
        <div class="border-r border-ink-800 px-3 py-1">{{ beforeLabel }}</div><div class="px-3 py-1">{{ afterLabel }}</div>
      </div>
      <template v-for="(h, i) in hunks" :key="i">
        <div class="bg-sky-500/10 px-3 py-0.5 text-[11px] text-sky-300/80">{{ h.title }}</div>
        <template v-if="split">
          <div v-for="(r, j) in h.rows" :key="j" class="grid grid-cols-2">
            <div class="flex border-r border-ink-800" :class="r.same ? '' : r.left ? cls('-') : 'bg-ink-900'">
              <span class="w-10 shrink-0 select-none pr-2 text-right text-ink-500">{{ r.left?.no }}</span><span class="w-4 shrink-0 select-none text-red-300">{{ !r.same && r.left ? '−' : '' }}</span><span :class="cell" v-html="r.left?.html" />
            </div>
            <div class="flex" :class="r.same ? '' : r.right ? cls('+') : 'bg-ink-900'">
              <span class="w-10 shrink-0 select-none pr-2 text-right text-ink-500">{{ r.right?.no }}</span><span class="w-4 shrink-0 select-none text-emerald-300">{{ !r.same && r.right ? '+' : '' }}</span><span :class="cell" v-html="r.right?.html" />
            </div>
          </div>
        </template>
        <template v-else>
          <div v-for="(l, j) in unified(h.rows)" :key="j" class="flex" :class="cls(l.sign)">
            <span class="w-10 shrink-0 select-none pr-2 text-right text-ink-500">{{ l.old }}</span><span class="w-10 shrink-0 select-none pr-2 text-right text-ink-500">{{ l.no }}</span>
            <span class="w-4 shrink-0 select-none" :class="l.sign === '-' ? 'text-red-300' : 'text-emerald-300'">{{ l.sign === '-' ? '−' : l.sign }}</span><span :class="cell" v-html="l.html" />
          </div>
        </template>
      </template>
    </div>
  </div>
</template>
