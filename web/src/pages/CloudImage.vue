<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { AlertTriangle, Check, Circle, Hammer, Loader2, Settings, Trash2, X } from 'lucide-vue-next'
import { api } from '../api'
import { refreshOn } from '../live'
import { dateTime } from '../format'
import { offset, providerLabel } from '../cloud'
import PageHeader from '../components/PageHeader.vue'
import CloudTabs from '../components/CloudTabs.vue'
import Spinner from '../components/Spinner.vue'
import Modal from '../components/Modal.vue'
import { toast, toastError } from '../components/toast'

const data = ref(null)
const contents = ref(null) // what a build now would put in
const contentsError = ref('')
const opened = ref(null)   // build whose log is shown
const removing = ref(null)
const busy = ref(false)
const time = ref('')
const now = ref(Date.now())
const clock = setInterval(() => (now.value = Date.now()), 1000)
onBeforeUnmount(() => clearInterval(clock))

async function load() {
  data.value = await api.get('/api/cloud/images')
  time.value = data.value.build_at
  const id = running.value?.id || opened.value?.id
  if (id) opened.value = await api.get(`/api/cloud/images/${id}`)
}
async function loadContents() {
  contentsError.value = ''
  try { contents.value = await api.get('/api/cloud/images/contents') } catch (e) { contentsError.value = e.message }
}
onMounted(() => { load().catch(toastError); loadContents() })
refreshOn(['cloud'], () => load().catch(() => {}), 500)

const active = ['collecting', 'building', 'saving', 'checking']
const running = computed(() => data.value?.builds.find((b) => active.includes(b.status)))
const current = computed(() => data.value?.builds.find((b) => b.id === data.value.current))
const newest = computed(() => data.value?.builds.find((b) => b.status === 'ready' && b.provider === data.value.provider))
const last = computed(() => data.value?.builds.find((b) => !active.includes(b.status)))

const steps = [
  { status: 'collecting', label: 'Find the images' },
  { status: 'building', label: 'Pull them on a server' },
  { status: 'saving', label: 'Save its disk' },
  { status: 'checking', label: 'Try a server from it' },
]
const badge = {
  ready: 'bg-emerald-500/15 text-emerald-300', failed: 'bg-red-500/15 text-red-300',
  cancelled: 'bg-ink-700 text-ink-300', deleted: 'bg-ink-700 text-ink-400',
}

const source = computed(() => {
  const d = data.value
  if (!d) return {}
  return {
    hub: { title: current.value ? `Image from ${dateTime(current.value.created_at)}` : 'An image the hub built', text: 'Built and checked by the hub.' },
    fixed: { title: 'The image set in the settings', text: 'It wins over the image the hub builds.' },
    prepared: { title: 'An image made outside the hub', text: 'The newest one from “chiperka-hub cloud build-image”.' },
    stock: { title: 'Plain Ubuntu', text: 'Each server installs Docker and pulls every image when it starts.' },
  }[d.starts_from] || {}
})

async function put(patch, message) {
  try {
    await api.put('/api/cloud/settings', patch)
    toast(message)
    await load()
  } catch (e) { toastError(e); load() }
}
function saveTime() { if (time.value && time.value !== data.value.build_at) put({ image_build_at: time.value }, `Builds start at ${time.value}`) }

async function build() {
  busy.value = true
  try { opened.value = await api.post('/api/cloud/images', {}); await load() } catch (e) { toastError(e) } finally { busy.value = false }
}
async function cancel() {
  try { await api.post(`/api/cloud/images/${running.value.id}/cancel`, {}); toast('Cancelling the build') } catch (e) { toastError(e) }
}
async function remove() {
  try { await api.del(`/api/cloud/images/${removing.value.id}`); toast('Image deleted') } catch (e) { toastError(e) } finally { removing.value = null; load() }
}
async function show(b) { opened.value = opened.value?.id === b.id ? null : await api.get(`/api/cloud/images/${b.id}`) }
</script>

<template>
  <PageHeader title="Cloud" subtitle="Servers rented from the cloud for big runs, returned when the queue is empty.">
    <button v-if="data" class="btn" :disabled="busy || data.building" @click="build"><Hammer class="h-4 w-4" />Build now</button>
    <router-link to="/admin/cloud/settings" class="btn btn-primary"><Settings class="h-4 w-4" />Settings</router-link>
  </PageHeader>
  <CloudTabs />

  <Spinner v-if="!data" />
  <div v-else class="space-y-6">
    <div v-if="last?.status === 'failed' && !running" class="flex items-start gap-3 rounded-xl border border-red-500/30 bg-red-500/10 p-4 text-sm">
      <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-red-300" />
      <div class="min-w-0">
        <div class="font-medium text-red-200">The last build failed{{ newest && data.use ? '; servers keep starting from the previous image' : '' }}</div>
        <div class="mt-0.5 break-words text-ink-300">{{ last.error }}</div>
      </div>
    </div>

    <div class="grid gap-6 lg:grid-cols-2">
      <div class="card">
        <div class="card-header"><h3 class="card-title">New servers start from</h3><span class="text-xs text-ink-400">{{ providerLabel[data.provider] }}</span></div>
        <div class="space-y-1 p-4 text-sm">
          <div class="text-base font-semibold text-ink-100">{{ source.title }}</div>
          <div class="text-ink-400">{{ source.text }}</div>
          <div v-if="data.image" class="font-mono text-xs text-ink-400">{{ data.image }}</div>
          <div v-if="current?.start_ms" class="text-ink-400">Its worker signed in {{ Math.round(current.start_ms / 1000) }} s after the server was created.</div>
          <div v-if="data.image_error" class="text-amber-300">The provider did not say which images it has: {{ data.image_error }}</div>
        </div>
      </div>

      <div class="card">
        <div class="card-header"><h3 class="card-title">Image built by the hub</h3></div>
        <div class="space-y-4 p-4 text-sm">
          <label class="flex items-start gap-3">
            <input type="checkbox" class="mt-1" :checked="data.use" @change="put({ image_use: $event.target.checked }, $event.target.checked ? 'New servers start from the hub’s image' : 'New servers start as before')" />
            <span><span class="font-medium text-ink-100">Start servers from it</span>
              <span class="block text-xs text-ink-400">{{ data.use && !newest ? 'There is none yet, so servers start as before.' : 'Switch it off to go back at once; running servers are not affected.' }}</span></span>
          </label>
          <label class="flex items-start gap-3">
            <input type="checkbox" class="mt-1" :checked="data.auto" @change="put({ image_auto: $event.target.checked }, $event.target.checked ? 'Nightly builds are on' : 'Nightly builds are off')" />
            <span><span class="font-medium text-ink-100">Build it every night</span>
              <span class="block text-xs text-ink-400">Only when no tests run and the images changed, or after a week.</span></span>
          </label>
          <div v-if="data.auto" class="flex items-center gap-2 pl-7 text-xs text-ink-400">
            <span>from</span><input v-model="time" type="time" class="input w-28 py-1 text-xs" @change="saveTime" /><span>hub time</span>
          </div>
        </div>
      </div>
    </div>

    <div v-if="running" class="card">
      <div class="card-header">
        <h3 class="card-title">Building <span class="ml-2 font-mono text-xs font-normal text-ink-400">{{ offset(running.created_at, now) }}</span></h3>
        <button class="btn btn-ghost btn-sm" @click="cancel"><X class="h-3.5 w-3.5" />Cancel</button>
      </div>
      <ol class="grid gap-3 p-4 sm:grid-cols-4">
        <li v-for="(s, i) in steps" :key="s.status" class="flex items-center gap-2 text-sm" :class="i <= active.indexOf(running.status) ? 'text-ink-100' : 'text-ink-500'">
          <Check v-if="i < active.indexOf(running.status)" class="h-4 w-4 text-emerald-400" />
          <Loader2 v-else-if="s.status === running.status" class="h-4 w-4 animate-spin text-sky-300" />
          <Circle v-else class="h-4 w-4" />{{ s.label }}
        </li>
      </ol>
      <pre v-if="opened?.id === running.id && opened.log" class="max-h-72 overflow-auto whitespace-pre-wrap break-words border-t border-ink-800 p-4 font-mono text-xs text-ink-300">{{ opened.log }}</pre>
    </div>

    <div class="card">
      <div class="card-header"><h3 class="card-title">What a build now would put in</h3></div>
      <div class="p-4 text-sm">
        <p v-if="contentsError" class="text-red-300">{{ contentsError }}</p>
        <p v-else-if="!contents" class="text-ink-400">Asking GitLab and the registries…</p>
        <template v-else>
          <ul class="space-y-1.5">
            <li v-for="i in contents.images" :key="i.image" class="flex flex-wrap items-baseline gap-x-3"><span class="min-w-0 break-all font-mono text-xs text-ink-200">{{ i.image }}</span><span class="text-xs text-ink-500">{{ i.from }}</span></li>
          </ul>
          <ul v-if="contents.notes.length" class="mt-4 space-y-1 border-t border-ink-800 pt-3 text-xs text-amber-200">
            <li v-for="n in contents.notes" :key="n" class="break-words">{{ n }}</li>
          </ul>
        </template>
      </div>
    </div>

    <div class="card overflow-x-auto">
      <div class="card-header"><h3 class="card-title">Builds</h3><span class="text-xs text-ink-400">the two newest images are kept</span></div>
      <p v-if="!data.builds.length" class="px-4 py-8 text-center text-sm text-ink-400">No image has been built yet. A build runs two servers for a few minutes; you pay them by the usual price, and the provider for storing the image.</p>
      <table v-else class="table">
        <thead><tr><th>Started</th><th>State</th><th>Took</th><th>Server start</th><th>Image</th><th></th></tr></thead>
        <tbody>
          <template v-for="b in data.builds" :key="b.id">
            <tr class="clickable" @click="show(b)">
              <td class="whitespace-nowrap text-xs">{{ dateTime(b.created_at) }}<div class="text-ink-500">{{ b.trigger }}</div></td>
              <td><span class="rounded px-1.5 py-0.5 text-[10px] font-medium uppercase" :class="badge[b.status] || 'bg-sky-500/15 text-sky-300'">{{ b.status }}</span>
                <span v-if="b.id === data.current" class="ml-2 text-xs text-emerald-300">in use</span></td>
              <td class="font-mono text-xs">{{ b.finished_at ? offset(b.created_at, b.finished_at) : '—' }}</td>
              <td class="font-mono text-xs">{{ b.start_ms ? Math.round(b.start_ms / 1000) + ' s' : '—' }}</td>
              <td class="font-mono text-xs text-ink-300">{{ b.image_id || '—' }}<template v-if="b.error"><div class="max-w-md truncate font-sans text-red-300" :title="b.error">{{ b.error }}</div></template></td>
              <td class="text-right"><button v-if="b.status === 'ready'" class="btn btn-ghost btn-sm" title="Delete the image" @click.stop="removing = b"><Trash2 class="h-3.5 w-3.5" /></button></td>
            </tr>
            <tr v-if="opened?.id === b.id && b.id !== running?.id"><td colspan="6"><pre class="max-h-72 overflow-auto whitespace-pre-wrap break-words font-mono text-xs text-ink-300">{{ opened.log || 'No log.' }}</pre></td></tr>
          </template>
        </tbody>
      </table>
    </div>
  </div>

  <Modal v-if="removing" title="Delete image" @close="removing = null">
    <p class="text-sm text-ink-300">Delete <b class="font-mono">{{ removing.image_id }}</b> at {{ providerLabel[removing.provider] }}? This cannot be undone. New servers then start from the previous image, or as before when there is none.</p>
    <template #footer>
      <button class="btn" @click="removing = null">Keep it</button>
      <button class="btn btn-danger" @click="remove">Delete</button>
    </template>
  </Modal>
</template>
