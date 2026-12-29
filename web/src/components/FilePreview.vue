<script setup>
import { computed, ref, watch } from 'vue'
import { Download, ExternalLink, FileQuestion } from 'lucide-vue-next'
import CodeView from './CodeView.vue'
import DiffView from './DiffView.vue'
import DataTable from './DataTable.vue'
import EmptyState from './EmptyState.vue'
import Spinner from './Spinner.vue'
import { bytes } from '../format'
import { fileKind } from '../lib/files'
import { readCSV, readXLSX } from '../lib/xlsx'

const props = defineProps({
  src: { type: String, required: true },
  name: { type: String, default: '' },
  size: Number,
  contentType: String,
  text: String, // when the content is already loaded
  maxHeight: { type: String, default: '65vh' },
})
const MAX = 8 * 1024 * 1024

const kind = computed(() => fileKind(props.name, props.contentType).kind)
const download = computed(() => `${props.src}?download=1`)
const content = ref(null)
const sheets = ref(null)
const sheet = ref(0)
const error = ref('')
const source = ref(false)

let run = 0
watch(() => [props.src, props.text, kind.value], load, { immediate: true })
async function load() {
  const me = ++run
  content.value = sheets.value = null
  sheet.value = 0
  error.value = ''
  source.value = false
  if (['pdf', 'image', 'binary'].includes(kind.value)) return
  if (props.text != null) return use(props.text)
  if (props.size > MAX) { error.value = `This file has ${bytes(props.size)}, which is too much for a preview.`; return }
  try {
    const res = await fetch(props.src)
    if (!res.ok) throw new Error(res.status === 404 ? 'The file is no longer stored.' : `The file cannot be loaded (${res.status}).`)
    const buf = new Uint8Array(await res.arrayBuffer())
    if (me !== run) return
    if (kind.value === 'xlsx') { sheets.value = readXLSX(buf); return }
    if (kind.value === 'unknown' && buf.subarray(0, 8000).includes(0)) { error.value = 'There is no preview for this type of file.'; return }
    use(new TextDecoder().decode(buf))
  } catch (e) {
    if (me === run) error.value = e.message
  }
}
function use(text) {
  content.value = text
  if (kind.value === 'csv') sheets.value = [readCSV(text, /\.tsv$/i.test(props.name) ? '\t' : '')]
}
const views = computed(() => ({ html: 'Page', csv: 'Table', diff: 'Changes' }[kind.value]))
</script>

<template>
  <div>
    <div v-if="kind === 'pdf' || kind === 'image' || views" class="mb-2 flex items-center gap-2">
      <div v-if="views" class="seg">
        <button type="button" :aria-pressed="!source" @click="source = false">{{ views }}</button>
        <button type="button" :aria-pressed="source" @click="source = true">Source</button>
      </div>
      <a class="btn btn-sm ml-auto" :href="src" target="_blank" rel="noopener"><ExternalLink class="h-3.5 w-3.5" />Open</a>
      <a class="btn btn-sm" :href="download"><Download class="h-3.5 w-3.5" />Download</a>
    </div>

    <iframe v-if="kind === 'pdf'" :src="src" :title="name" class="h-[70vh] w-full rounded-lg border border-ink-700/70 bg-white" />
    <div v-else-if="kind === 'image'" class="checkerboard flex justify-center overflow-auto rounded-lg border border-ink-700/70 p-4" :style="{ maxHeight }">
      <img :src="src" :alt="name" class="max-w-full object-contain" />
    </div>
    <EmptyState v-else-if="error || kind === 'binary'" :icon="FileQuestion" title="No preview" :text="error || 'There is no preview for this type of file.'">
      <a class="btn" :href="download"><Download class="h-4 w-4" />Download</a>
    </EmptyState>
    <template v-else-if="kind === 'xlsx' && sheets">
      <div class="mb-2 flex items-center gap-2">
        <div v-if="sheets.length > 1" class="seg flex-wrap">
          <button v-for="(s, i) in sheets" :key="i" type="button" :aria-pressed="sheet === i" @click="sheet = i">{{ s.name }}</button>
        </div>
        <span v-else class="text-xs text-ink-400">{{ sheets[0]?.name }}</span>
        <a class="btn btn-sm ml-auto" :href="download"><Download class="h-3.5 w-3.5" />Download</a>
      </div>
      <DataTable v-if="sheets[sheet]" v-bind="sheets[sheet]" :max-height="maxHeight" />
    </template>
    <Spinner v-else-if="content == null" />
    <!-- The empty sandbox keeps the page from running scripts or reading the hub. -->
    <iframe v-else-if="kind === 'html' && !source" :srcdoc="content" sandbox="" :title="name || 'Preview'" class="h-[65vh] w-full rounded-lg border border-ink-700/70 bg-white" />
    <DataTable v-else-if="kind === 'csv' && !source" v-bind="sheets[0]" :max-height="maxHeight" />
    <DiffView v-else-if="kind === 'diff' && !source" :patch="content" :max-height="maxHeight" />
    <CodeView v-else :text="content" :name="name" :content-type="contentType" :ansi="kind === 'log'" :download-url="download" :max-height="maxHeight" />
  </div>
</template>
