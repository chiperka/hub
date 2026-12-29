<script setup>
import { computed, nextTick, ref, watch } from 'vue'
import { ChevronDown, ChevronRight, ChevronUp, Download, Search, WrapText } from 'lucide-vue-next'
import CopyButton from './CopyButton.vue'
import { ansiToHTML, stripANSI } from '../lib/ansi'
import { foldRanges, highlight, htmlLines, languageOf, prettyPrint } from '../lib/highlight'

const props = defineProps({
  text: { type: String, default: '' },
  name: String,
  contentType: String,
  lang: String,
  ansi: Boolean, // terminal output: keep its colours
  downloadUrl: String,
  maxHeight: { type: String, default: '32rem' },
})

const LINES = 2000 // more are added on demand, so that large logs open at once

const language = computed(() => props.lang ?? (props.ansi ? '' : languageOf(props)))
const formatted = computed(() => prettyPrint(props.text, language.value))
const raw = ref(false)
const wrap = ref(true)
const shown = computed(() => (raw.value ? props.text : formatted.value ?? props.text).replace(/\r\n/g, '\n').replace(/\n$/, ''))
const plain = computed(() => (props.ansi ? stripANSI(shown.value) : shown.value))
const plainLines = computed(() => plain.value.split('\n'))
const lines = computed(() => htmlLines(props.ansi ? ansiToHTML(shown.value) : highlight(shown.value, language.value)))

// ── folding ──
const folds = computed(() => (language.value === 'json' && lines.value.length < 20000 ? foldRanges(plainLines.value) : new Map()))
const folded = ref(new Set())
function toggle(i) {
  const s = new Set(folded.value)
  s.has(i) ? s.delete(i) : s.add(i)
  folded.value = s
}

const limit = ref(LINES)
watch(shown, () => { folded.value = new Set(); limit.value = LINES })
const visible = computed(() => {
  const out = []
  for (let i = 0; i < Math.min(lines.value.length, limit.value); i++) {
    const end = folded.value.has(i) ? folds.value.get(i) : null
    out.push({ i, html: lines.value[i], end })
    if (end) i = end
  }
  return out
})

// ── search ──
const searching = ref(false)
const q = ref('')
const at = ref(0)
const input = ref(null)
const box = ref(null)
const hits = computed(() => {
  const s = q.value.toLowerCase()
  return s ? plainLines.value.flatMap((l, i) => (l.toLowerCase().includes(s) ? [i] : [])) : []
})
const hitSet = computed(() => new Set(hits.value))
watch(q, () => go(0))
async function go(n) {
  if (!hits.value.length) { at.value = 0; return }
  at.value = (n + hits.value.length) % hits.value.length
  const line = hits.value[at.value]
  if (line >= limit.value) limit.value = line + 200
  folded.value = new Set([...folded.value].filter((s) => !(line > s && line <= folds.value.get(s))))
  await nextTick()
  const el = box.value?.querySelector(`[data-line="${line}"]`)
  if (el) box.value.scrollTop = el.offsetTop - box.value.clientHeight / 2
}
async function openSearch() {
  searching.value = !searching.value
  if (!searching.value) { q.value = ''; return }
  await nextTick()
  input.value?.focus()
}
</script>

<template>
  <div class="overflow-hidden rounded-lg border border-ink-700/70 bg-ink-950">
    <div class="flex flex-wrap items-center gap-1 border-b border-ink-700/70 bg-ink-900 px-2 py-1">
      <div v-if="formatted != null" class="seg">
        <button type="button" :aria-pressed="!raw" @click="raw = false">Pretty</button>
        <button type="button" :aria-pressed="raw" @click="raw = true">Raw</button>
      </div>
      <span v-if="language" class="px-1.5 font-mono text-[11px] text-ink-400">{{ language }}</span>
      <span class="px-1.5 text-[11px] text-ink-400">{{ lines.length }} {{ lines.length === 1 ? 'line' : 'lines' }}</span>
      <slot name="toolbar" />
      <div class="ml-auto flex items-center gap-1">
        <template v-if="searching">
          <input ref="input" v-model="q" class="input w-40 px-2 py-0.5 text-xs" placeholder="Find…" aria-label="Find in text" @keydown.enter.prevent="go(at + ($event.shiftKey ? -1 : 1))" @keydown.esc="openSearch" />
          <span class="w-14 text-center font-mono text-[11px] text-ink-400" aria-live="polite">{{ q ? `${hits.length ? at + 1 : 0}/${hits.length}` : '' }}</span>
          <button type="button" class="icon-btn" title="Previous" aria-label="Previous match" @click="go(at - 1)"><ChevronUp class="h-3.5 w-3.5" /></button>
          <button type="button" class="icon-btn" title="Next" aria-label="Next match" @click="go(at + 1)"><ChevronDown class="h-3.5 w-3.5" /></button>
        </template>
        <button type="button" class="icon-btn" title="Find" aria-label="Find in text" :aria-pressed="searching" @click="openSearch"><Search class="h-3.5 w-3.5" /></button>
        <button type="button" class="icon-btn" title="Wrap lines" aria-label="Wrap lines" :aria-pressed="wrap" @click="wrap = !wrap"><WrapText class="h-3.5 w-3.5" /></button>
        <CopyButton :text="plain" icon />
        <a v-if="downloadUrl" class="icon-btn" :href="downloadUrl" title="Download" aria-label="Download"><Download class="h-3.5 w-3.5" /></a>
      </div>
    </div>
    <div ref="box" class="relative overflow-auto py-2 font-mono text-xs leading-relaxed text-ink-200" :style="{ maxHeight }">
      <div :class="wrap ? '' : 'w-max min-w-full'">
        <div v-for="l in visible" :key="l.i" :data-line="l.i" class="flex" :class="hitSet.has(l.i) && (hits[at] === l.i ? 'bg-amber-400/25' : 'bg-amber-400/10')">
          <span class="w-10 shrink-0 select-none pr-1 text-right text-ink-500">{{ l.i + 1 }}</span>
          <span class="w-4 shrink-0 select-none">
            <button v-if="folds.has(l.i)" type="button" class="text-ink-500 hover:text-ink-200" :aria-label="l.end ? 'Unfold' : 'Fold'" :aria-expanded="!l.end" @click="toggle(l.i)">
              <ChevronRight v-if="l.end" class="inline h-3 w-3" /><ChevronDown v-else class="inline h-3 w-3" />
            </button>
          </span>
          <!-- eslint-disable-next-line vue/no-v-html -- built from escaped text, see highlight() and ansiToHTML() -->
          <span class="min-w-0 flex-1 pr-3" :class="wrap ? 'whitespace-pre-wrap break-words [overflow-wrap:anywhere]' : 'whitespace-pre'"><span v-html="l.html" /><button v-if="l.end" type="button" class="ml-1 rounded bg-ink-700 px-1 text-ink-300 hover:text-white" @click="toggle(l.i)">… {{ plainLines[l.end].trim() }}</button></span>
        </div>
      </div>
      <button v-if="lines.length > limit" type="button" class="mx-3 mt-2 text-indigo-300 hover:underline" @click="limit += 5000">Show more ({{ lines.length - limit }} lines left)</button>
    </div>
  </div>
</template>
