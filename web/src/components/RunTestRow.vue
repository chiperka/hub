<script setup>
import StatusIcon from './StatusIcon.vue'
import { duration } from '../format'

// `before` is the result on the default branch: undefined when it is not known.
defineProps({ test: Object, selected: Boolean, compact: Boolean, message: Boolean, before: Object, branch: String, ms: Number })
defineEmits(['open'])
</script>

<template>
  <a
    :href="`/tests/${test.id}`" :data-test="test.id" :aria-current="selected ? 'true' : undefined"
    class="flex items-start gap-3 border-t border-ink-800 px-4 py-2 transition"
    :class="selected ? 'bg-indigo-500/15 shadow-[inset_2px_0_0] shadow-indigo-400' : 'hover:bg-ink-850'"
    @click.exact.prevent="$emit('open', test)"
  >
    <StatusIcon :status="test.status" class="mt-0.5" />
    <div class="min-w-0 flex-1">
      <div class="truncate text-sm text-ink-100" :title="test.name">{{ test.name }}</div>
      <div class="truncate text-xs text-ink-400" :title="test.suite_file">{{ test.suite }}</div>
      <div v-if="message && test.error_message" class="mt-0.5 line-clamp-2 font-mono text-xs text-red-300/90 [overflow-wrap:anywhere]">{{ test.error_message }}</div>
    </div>
    <span v-if="before?.status === 'passed'" class="badge badge-red mt-0.5 shrink-0" :title="`Passed the last time on ${branch}`">new</span>
    <span v-else-if="before && !compact" class="mt-0.5 shrink-0 text-xs text-ink-400">also on {{ branch }}</span>
    <span v-if="!compact" class="mt-0.5 w-16 shrink-0 text-right font-mono text-xs text-ink-400">{{ duration(ms ?? (test.duration_ms || null)) }}</span>
  </a>
</template>
