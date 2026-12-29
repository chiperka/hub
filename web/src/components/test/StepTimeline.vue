<script setup>
import { computed } from 'vue'
import EmptyState from '../EmptyState.vue'
import StatusIcon from '../StatusIcon.vue'
import { duration } from '../../format'
import { phaseOf } from '../../lib/testview'

const props = defineProps({ steps: Array })
const emit = defineEmits(['open'])
const timeline = computed(() => {
  const started = props.steps.filter((s) => s.started_at)
  if (!started.length) return null
  const start = Math.min(...started.map((s) => s.started_at))
  const end = Math.max(...started.map((s) => s.completed_at || Date.now()))
  const span = Math.max(1, end - start)
  return { span, rows: props.steps.map((s) => ({ ...s, left: s.started_at ? ((s.started_at - start) / span) * 100 : 0, width: s.started_at ? Math.max(0.4, (((s.completed_at || Date.now()) - s.started_at) / span) * 100) : 0 })) }
})
const color = (s) => (s.status === 'failed' ? 'bg-red-500' : s.status === 'running' ? 'bg-sky-500 animate-pulse' : { setup: 'bg-amber-400', execute: 'bg-emerald-400', teardown: 'bg-violet-400' }[phaseOf(s.name)] || (s.name === 'start_services' ? 'bg-sky-400' : 'bg-ink-400'))
</script>

<template>
  <EmptyState v-if="!steps.length" title="No steps yet" text="No worker has taken the test yet." />
  <div v-else>
    <div v-for="s in timeline ? timeline.rows : steps" :key="s.name" class="grid grid-cols-[minmax(0,18rem)_1fr_4rem] items-center gap-3 border-b border-ink-800 px-4 py-1.5 last:border-b-0">
      <component :is="phaseOf(s.name) === 'internal' ? 'div' : 'button'" class="flex min-w-0 items-center gap-2 text-left" @click="phaseOf(s.name) !== 'internal' && emit('open', s)">
        <StatusIcon :status="s.status" /><span class="truncate font-mono text-xs text-ink-100" :class="phaseOf(s.name) !== 'internal' && 'hover:underline'" :title="`${s.title} (${s.name})`">{{ s.title }}</span>
      </component>
      <div class="relative h-5 rounded bg-ink-850"><div v-if="s.width" class="absolute top-1 h-3 rounded-sm" :class="color(s)" :style="{ left: s.left + '%', width: s.width + '%' }" /></div>
      <div class="text-right font-mono text-xs text-ink-400">{{ s.duration_ms ? duration(s.duration_ms) : '' }}</div>
    </div>
  </div>
</template>
