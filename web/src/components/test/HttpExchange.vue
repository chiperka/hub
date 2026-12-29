<script setup>
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { AlertTriangle } from 'lucide-vue-next'
import CodeView from '../CodeView.vue'
import CopyButton from '../CopyButton.vue'
import FilePreview from '../FilePreview.vue'
import HeaderTable from './HeaderTable.vue'
import { bytes, duration } from '../../format'
import { header, headerList, methodClass, queryParams, statusClass, statusText, toCurl } from '../../lib/http'
import { fileKind } from '../../lib/files'
import { useQuery } from '../../lib/query'

const props = defineProps({ exchange: Object, testId: [String, Number] })
const x = computed(() => props.exchange)

const reqHeaders = computed(() => headerList(x.value.request_headers))
const params = computed(() => queryParams(x.value.url))
const reqTabs = computed(() => [
  { v: 'body', label: 'Body' },
  { v: 'params', label: 'Params', n: params.value.length },
  { v: 'headers', label: 'Headers', n: reqHeaders.value.length },
  { v: 'curl', label: 'cURL' },
])
const firstTab = x.value.request_body ? 'body' : params.value.length ? 'params' : 'headers'

// The address holds the tabs of one exchange: the tested request, or the setup step it names.
const route = useRoute()
const linked = computed(() => x.value.step === 'execute' || route.query.step === x.value.step)
function useTab(key, initial, allowed) {
  const query = useQuery(key, initial)
  const own = ref(initial)
  watch(() => linked.value && query.value, (value) => { if (value) own.value = allowed.includes(value) ? value : initial }, { immediate: true })
  return computed({ get: () => own.value, set(value) { own.value = value; if (linked.value) query.value = value } })
}
const reqTab = useTab('request', firstTab, ['body', 'params', 'headers', 'curl'])
const resTab = useTab('response', 'body', ['body', 'headers'])

const resHeaders = computed(() => headerList(x.value.response_headers))
const resType = computed(() => header(x.value.response_headers, 'Content-Type'))
const src = computed(() => `/api/tests/${props.testId}/http/${encodeURIComponent(x.value.step)}/body`)
const hasPreview = computed(() => x.value.response_binary || ['pdf', 'image', 'html', 'csv', 'xlsx'].includes(fileKind('', resType.value).kind))
// Every HTTP response has headers, so without them the worker lost it.
const lost = computed(() => x.value.status_code > 0 && !resHeaders.value.length && !x.value.response_size)
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-wrap items-center gap-2 rounded-lg border border-ink-700/70 bg-ink-950 p-2">
      <span class="badge px-2 py-1 font-mono text-xs font-semibold" :class="methodClass(x.method)">{{ x.method || 'GET' }}</span>
      <span class="min-w-0 flex-1 font-mono text-xs text-ink-100 [overflow-wrap:anywhere]">{{ x.url }}</span>
      <CopyButton icon label="" :text="x.url" />
    </div>
    <div v-if="x.error" class="flex gap-2 rounded-lg border border-red-500/30 bg-red-500/5 p-3 font-mono text-xs text-red-200"><AlertTriangle class="h-4 w-4 shrink-0" />{{ x.error }}</div>

    <div class="grid gap-4 2xl:grid-cols-2">
      <section class="min-w-0" aria-label="Request">
        <div class="mb-2 flex items-center gap-3">
          <h3 class="card-title">Request</h3>
          <div class="seg">
            <button v-for="t in reqTabs" :key="t.v" type="button" :aria-pressed="reqTab === t.v" @click="reqTab = t.v">{{ t.label }}<span v-if="t.n" class="ml-1 text-ink-400">{{ t.n }}</span></button>
          </div>
        </div>
        <template v-if="reqTab === 'body'">
          <CodeView v-if="x.request_body" :text="x.request_body" :content-type="header(x.request_headers, 'Content-Type')" />
          <p v-else class="py-3 text-sm text-ink-400">The request has no body.</p>
        </template>
        <HeaderTable v-else-if="reqTab === 'params'" :rows="params" empty="The address has no parameters." />
        <HeaderTable v-else-if="reqTab === 'headers'" :rows="reqHeaders" empty="The test sets no headers." />
        <div v-else>
          <CodeView :text="toCurl(x, { hideSecrets: true })" lang="bash" />
          <div class="mt-2 flex items-center gap-2 text-xs text-ink-400"><CopyButton label="Copy cURL" :text="toCurl(x)" />Copies the command with the real credentials.</div>
        </div>
      </section>

      <section class="min-w-0" aria-label="Response">
        <div class="mb-2 flex flex-wrap items-center gap-3">
          <h3 class="card-title">Response</h3>
          <div class="seg">
            <button type="button" :aria-pressed="resTab === 'body'" @click="resTab = 'body'">Body</button>
            <button type="button" :aria-pressed="resTab === 'headers'" @click="resTab = 'headers'">Headers<span v-if="resHeaders.length" class="ml-1 text-ink-400">{{ resHeaders.length }}</span></button>
          </div>
          <div class="ml-auto flex items-center gap-3 font-mono text-xs text-ink-400">
            <span class="badge px-2 py-1 text-xs" :class="statusClass(x.status_code)">{{ x.status_code || 'No response' }} {{ statusText(x.status_code) }}</span>
            <span title="Time">{{ duration(x.duration_ms) }}</span><span title="Size of the body">{{ bytes(x.response_size) }}</span>
          </div>
        </div>
        <HeaderTable v-if="resTab === 'headers'" :rows="resHeaders" empty="No response headers were stored." />
        <div v-else-if="lost" class="flex gap-2 rounded-lg border border-amber-500/30 bg-amber-500/5 p-3 text-sm text-amber-100">
          <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-amber-300" />
          <div>The worker lost this response: the service answered {{ x.status_code }}, but neither headers nor body were stored. Run the test again.</div>
        </div>
        <div v-else-if="x.response_damaged" class="flex gap-2 rounded-lg border border-amber-500/30 bg-amber-500/5 p-3 text-sm text-amber-100">
          <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-amber-300" />
          <div>This {{ resType || 'binary' }} response cannot be shown: the run used a worker older than 2.13, which did not keep binary content.</div>
        </div>
        <p v-else-if="!x.response_size" class="py-3 text-sm text-ink-400">The response has no body.</p>
        <FilePreview v-else-if="hasPreview" :src="src" :size="x.response_size" :content-type="resType || 'application/octet-stream'" :text="x.response_binary ? undefined : x.response_body" />
        <CodeView v-else :text="x.response_body" :content-type="resType" :download-url="`${src}?download=1`" />
      </section>
    </div>
  </div>
</template>
