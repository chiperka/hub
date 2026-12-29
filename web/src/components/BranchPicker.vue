<script setup>
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Check, ChevronDown, GitBranch, Search } from 'lucide-vue-next'
import { api } from '../api'
import { ago } from '../format'

const props = defineProps({ slug: String, modelValue: String })
const emit = defineEmits(['update:modelValue'])
const open = ref(false)
const q = ref('')
const branches = ref(null)
const error = ref('')
const root = ref(null)
const input = ref(null)
let asked = 0

async function load() {
  const n = ++asked
  try {
    const list = await api.get(`/api/projects/${props.slug}/branches?q=${encodeURIComponent(q.value)}`)
    if (n === asked) { branches.value = list; error.value = '' }
  } catch (e) { if (n === asked) { branches.value = []; error.value = e.message } }
}
let timer
watch(q, () => { clearTimeout(timer); timer = setTimeout(load, 250) })
async function toggle() {
  open.value = !open.value
  if (!open.value) return
  if (!branches.value || q.value) { q.value = ''; load() }
  await nextTick()
  input.value?.focus()
}
function pick(name) { open.value = false; emit('update:modelValue', name) }
const outside = (e) => { if (!root.value?.contains(e.target)) open.value = false }
onMounted(() => window.addEventListener('mousedown', outside))
onBeforeUnmount(() => { window.removeEventListener('mousedown', outside); clearTimeout(timer) })
</script>

<template>
  <div ref="root" class="relative min-w-0" @keydown.esc="open = false">
    <button type="button" class="btn max-w-full" aria-haspopup="listbox" :aria-expanded="open" @click="toggle">
      <GitBranch class="h-4 w-4 shrink-0 text-indigo-300" /><span class="truncate">{{ modelValue || 'Branch' }}</span><ChevronDown class="h-4 w-4 shrink-0 text-ink-400" />
    </button>
    <div v-if="open" class="absolute left-0 z-30 mt-1 w-[min(26rem,calc(100vw-2rem))] rounded-lg border border-ink-600 bg-ink-850 shadow-2xl">
      <div class="relative border-b border-ink-700 p-2">
        <Search class="pointer-events-none absolute left-4 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-500" />
        <input ref="input" v-model="q" class="input py-1.5 pl-9" placeholder="Find a branch…" aria-label="Find a branch" @keydown.enter="branches?.[0] && pick(branches[0].name)" />
      </div>
      <ul class="max-h-80 overflow-y-auto p-1" role="listbox">
        <li v-if="error" class="px-3 py-2 text-sm text-red-300">{{ error }}</li>
        <li v-else-if="!branches" class="px-3 py-2 text-sm text-ink-400">Loading…</li>
        <li v-else-if="!branches.length" class="px-3 py-2 text-sm text-ink-400">No branch matches.</li>
        <li v-for="b in branches" :key="b.name" role="option" :aria-selected="b.name === modelValue">
          <button type="button" class="flex w-full items-start gap-2 rounded-md px-3 py-2 text-left hover:bg-ink-700" @click="pick(b.name)">
            <Check class="mt-0.5 h-4 w-4 shrink-0" :class="b.name === modelValue ? 'text-indigo-300' : 'invisible'" />
            <span class="min-w-0 flex-1"><span class="block truncate text-sm text-ink-100">{{ b.name }}<span v-if="b.default" class="badge badge-neutral ml-2">default</span></span><span class="block truncate text-xs text-ink-400">{{ b.commit.title }}</span></span>
            <span class="shrink-0 text-xs text-ink-400">{{ ago(Date.parse(b.commit.committed_date)) }}</span>
          </button>
        </li>
      </ul>
    </div>
  </div>
</template>
