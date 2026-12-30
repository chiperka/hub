<script setup>
import { ExternalLink, Play } from 'lucide-vue-next'
import { duration } from '../../format'
import StatusIcon from '../StatusIcon.vue'

// The content of a row; `pick` selects and runs tests, see Collection.vue.
defineProps({ test: Object, pick: Object })
</script>

<template>
  <input type="checkbox" class="h-4 w-4 shrink-0 accent-indigo-500" :aria-label="`Select ${test.name}`" :checked="pick.has(test)" @change="pick.toggle([test])" />
  <StatusIcon v-if="test.last" :status="test.last.status" /><span v-else class="grid h-4 w-4 shrink-0 place-items-center" title="Not run on this branch yet"><span class="h-2 w-2 rounded-full border border-ink-500" /></span>
  <component :is="test.last ? 'router-link' : 'div'" :to="test.last ? `/tests/${test.last.test_id}` : undefined" class="min-w-0 flex-1">
    <span class="block truncate text-sm text-ink-100">{{ test.name }}<span v-if="test.skipped" class="badge badge-neutral ml-2">skipped</span></span>
    <span class="block truncate text-xs text-ink-400" :title="test.file">{{ test.description || test.file.split('/').pop() }}</span>
  </component>
  <span v-if="test.last?.duration_ms" class="hidden shrink-0 font-mono text-xs text-ink-400 sm:inline">{{ duration(test.last.duration_ms) }}</span>
  <a v-if="pick.file(test.file)" :href="pick.file(test.file)" target="_blank" rel="noopener noreferrer" class="btn btn-ghost btn-sm shrink-0" title="Open the file in GitLab" :aria-label="`Open ${test.file} in GitLab`"><ExternalLink class="h-3.5 w-3.5" /></a>
  <button type="button" class="btn btn-ghost btn-sm shrink-0" :disabled="pick.disabled" title="Run this test" :aria-label="`Run ${test.name}`" @click="pick.run([test])"><Play class="h-3.5 w-3.5" /></button>
</template>
