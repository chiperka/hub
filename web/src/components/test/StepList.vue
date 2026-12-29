<script setup>
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { ChevronRight, Link2 } from 'lucide-vue-next'
import CodeView from '../CodeView.vue'
import EmptyState from '../EmptyState.vue'
import StatusIcon from '../StatusIcon.vue'
import HttpExchange from './HttpExchange.vue'
import { toast } from '../toast'
import { duration } from '../../format'
import { stripANSI } from '../../lib/ansi'

const props = defineProps({ steps: Array, testId: [String, Number], selected: String, empty: String })
const emit = defineEmits(['select'])

const open = ref(new Set(props.steps.filter((s) => s.status === 'failed' || s.exit > 0 || s.name === props.selected || props.steps.length === 1).map((s) => s.name)))
watch(() => props.steps.filter((s) => s.status === 'failed').map((s) => s.name).join(), (names) => { if (names) open.value = new Set([...open.value, ...names.split(',')]) })
const slowest = computed(() => Math.max(1, ...props.steps.map((s) => s.duration_ms || 0)))
function toggle(s) {
  const n = new Set(open.value)
  if (n.has(s.name)) n.delete(s.name)
  else { n.add(s.name); emit('select', s.name) }
  open.value = n
}
async function link(s) {
  const u = new URL(location.href)
  u.searchParams.set('step', s.name)
  try { await navigator.clipboard.writeText(u.href); toast('Link to the step copied') } catch { emit('select', s.name); toast('The link is in the address bar') }
}
const root = ref(null)
onMounted(async () => {
  if (!props.selected || props.steps.length === 1) return
  await nextTick()
  root.value?.querySelector(`[data-step="${CSS.escape(props.selected)}"]`)?.scrollIntoView({ block: 'center' })
})
const blank = (s) => !stripANSI(s || '').trim()
</script>

<template>
  <EmptyState v-if="!steps.length" :title="empty || 'No steps'" />
  <div v-else ref="root" class="divide-y divide-ink-800">
    <div v-for="s in steps" :key="s.name" :data-step="s.name">
      <div class="group flex items-center gap-2 px-4 transition hover:bg-ink-850" :class="open.has(s.name) && 'bg-ink-850/60'">
        <button type="button" class="flex min-w-0 flex-1 items-center gap-2.5 py-2.5 text-left" :aria-expanded="open.has(s.name)" @click="toggle(s)">
          <ChevronRight class="h-4 w-4 shrink-0 text-ink-500 transition-transform" :class="open.has(s.name) && 'rotate-90'" />
          <StatusIcon :status="s.exit > 0 && s.status === 'completed' ? 'error' : s.status" />
          <span class="min-w-0 truncate font-mono text-xs" :class="s.status === 'failed' ? 'text-red-200' : s.status === 'skipped' ? 'text-ink-500' : 'text-ink-100'" :title="s.title">{{ s.title }}</span>
          <span v-if="s.service" class="badge badge-violet shrink-0">{{ s.service }}</span>
          <span v-if="s.exit" class="badge badge-red shrink-0">exit {{ s.exit }}</span>
        </button>
        <button type="button" class="icon-btn opacity-0 focus:opacity-100 group-hover:opacity-100" title="Copy link to the step" aria-label="Copy link to the step" @click="link(s)"><Link2 class="h-3.5 w-3.5" /></button>
        <span class="hidden h-1.5 w-20 overflow-hidden rounded-full bg-ink-800 sm:block"><span class="block h-full rounded-full" :class="s.status === 'failed' ? 'bg-red-400' : 'bg-ink-400'" :style="{ width: ((s.duration_ms || 0) / slowest) * 100 + '%' }" /></span>
        <span class="w-14 shrink-0 text-right font-mono text-xs text-ink-400">{{ s.duration_ms != null && s.status !== 'pending' && s.status !== 'skipped' ? duration(s.duration_ms) : '' }}</span>
      </div>
      <div v-if="open.has(s.name)" class="space-y-3 px-4 pb-4 pt-1 sm:pl-11">
        <div v-if="s.error" class="rounded-lg border border-red-500/30 bg-red-500/5 p-3 font-mono text-xs text-red-200 whitespace-pre-wrap">{{ s.error }}</div>
        <p v-if="s.exit > 0 && s.status === 'completed'" class="text-sm text-amber-200">The command failed with exit code {{ s.exit }}, but the test went on.</p>
        <HttpExchange v-if="s.http" :exchange="s.http" :test-id="testId" />
        <template v-else-if="s.command">
          <div>
            <div class="mb-1 flex gap-3 text-xs text-ink-400"><span>Command</span><span v-if="s.cwd">in <span class="font-mono text-ink-300">{{ s.cwd }}</span></span><span v-if="s.exit != null">exit code <span class="font-mono" :class="s.exit ? 'text-red-300' : 'text-emerald-300'">{{ s.exit }}</span></span></div>
            <CodeView :text="s.command" lang="bash" max-height="16rem" />
          </div>
          <div v-if="!blank(s.stdout)"><div class="mb-1 text-xs text-ink-400">Output</div><CodeView :text="s.stdout" ansi max-height="28rem" /></div>
          <div v-if="!blank(s.stderr)"><div class="mb-1 text-xs text-ink-400">Error output (stderr)</div><CodeView :text="s.stderr" ansi max-height="28rem" /></div>
          <p v-if="s.status !== 'pending' && s.status !== 'running' && blank(s.stdout) && blank(s.stderr)" class="text-xs text-ink-400">The command printed nothing.</p>
        </template>
        <CodeView v-else-if="s.params && Object.keys(s.params).length" :text="JSON.stringify(s.params)" lang="json" max-height="20rem" />
        <p v-else class="text-xs text-ink-400">This step has no details.</p>
      </div>
    </div>
  </div>
</template>
