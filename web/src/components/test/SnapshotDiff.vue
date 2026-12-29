<script setup>
import { computed, ref, watch } from 'vue'
import { Download } from 'lucide-vue-next'
import DiffView from '../DiffView.vue'
import Spinner from '../Spinner.vue'
import FilePreview from '../FilePreview.vue'

const props = defineProps({ assertion: Object, view: Object, artifactUrl: Function })
const a = computed(() => props.assertion)
const expectedUrl = computed(() => `/api/runs/${props.view.test.run_id}/snapshots/${a.value.snapshot.split('/').map(encodeURIComponent).join('/')}`)
const artifact = computed(() => props.view.artifacts.find((f) => f.name === a.value.artifact) || props.view.artifacts.find((f) => f.name.endsWith('/' + a.value.artifact)))
const response = computed(() => props.view.http.find((h) => h.step === 'execute'))
const actualUrl = computed(() => (a.value.snapshot_of === 'artifact' ? artifact.value && props.artifactUrl(artifact.value) : a.value.snapshot_of === 'response' ? `/api/tests/${props.view.test.id}/http/execute/body` : ''))

const state = ref({ loading: true })
let run = 0
watch(() => [a.value.snapshot, actualUrl.value], load, { immediate: true })
async function load() {
  const me = ++run
  state.value = { loading: true }
  let next
  try {
    if (a.value.snapshot_of === 'response' && response.value?.response_damaged) throw new Error('The run used a worker older than 2.13, which did not keep the content of binary responses.')
    const [expected, actual] = await Promise.all([bytesOf(expectedUrl.value), actualBytes()])
    next = isBinary(expected) || isBinary(actual) ? { binary: true } : { expected: decode(expected), actual: decode(actual) }
  } catch (e) { next = { error: e.message } }
  if (me === run) state.value = next
}
async function actualBytes() {
  if (['stdout', 'stderr'].includes(a.value.snapshot_of)) return new TextEncoder().encode(props.view.cli.find((c) => c.step === 'execute')?.[a.value.snapshot_of] ?? '')
  if (!actualUrl.value) throw new Error('The compared file was not stored with the test.')
  return bytesOf(actualUrl.value)
}
async function bytesOf(url) {
  const res = await fetch(url)
  if (!res.ok) throw new Error(res.status === 404 ? 'The compared file is no longer stored.' : `The compared file cannot be loaded (${res.status}).`)
  return new Uint8Array(await res.arrayBuffer())
}
const isBinary = (b) => b.subarray(0, 8000).includes(0) || (b[0] === 0x25 && b[1] === 0x50 && b[2] === 0x44 && b[3] === 0x46)
const decode = (b) => new TextDecoder().decode(b)
const name = computed(() => a.value.snapshot.split('/').pop())
</script>

<template>
  <Spinner v-if="state.loading" />
  <p v-else-if="state.error" class="text-sm text-amber-200">The difference cannot be shown. {{ state.error }}</p>
  <div v-else-if="state.binary" class="grid gap-3 lg:grid-cols-2">
    <div class="min-w-0"><div class="mb-1 flex items-center justify-between text-xs text-ink-400">Snapshot<a class="btn btn-sm" :href="expectedUrl" :download="name"><Download class="h-3.5 w-3.5" />Download</a></div><p class="text-sm text-ink-300">Binary files are not compared here.</p></div>
    <div class="min-w-0"><div class="mb-1 text-xs text-ink-400">This run</div><FilePreview :src="actualUrl" :name="name" max-height="50vh" /></div>
  </div>
  <DiffView v-else :before="state.expected" :after="state.actual" :name="name" before-label="Snapshot" after-label="This run" />
</template>
