<script setup>
import { Boxes, ExternalLink } from 'lucide-vue-next'
import EmptyState from '../EmptyState.vue'

const props = defineProps({ services: Array, total: Number, tests: Number, images: Array, pick: Object })
const missing = (s) => props.images.some((i) => i.image === s.image && i.status === 'missing')
const env = (s) => Object.entries(s.environment || {}).sort(([a], [b]) => a.localeCompare(b))
</script>

<template>
  <div v-if="!services.length" class="card">
    <EmptyState v-if="total" title="No services match" text="Change the filter or the branch." />
    <EmptyState v-else :icon="Boxes" title="No services described" text="Add files with kind: Service for the containers that tests start." />
  </div>
  <div v-else class="grid items-start gap-4 lg:grid-cols-2">
    <section v-for="s in services" :key="s.name" class="card min-w-0">
      <div class="card-header">
        <div class="flex min-w-0 items-center gap-2"><Boxes class="h-4 w-4 shrink-0 text-indigo-300" /><h2 class="card-title truncate">{{ s.name }}</h2></div>
        <div class="flex shrink-0 items-center gap-2 text-xs text-ink-400">
          <span v-if="s.tests">{{ s.tests }} of {{ tests }} tests</span><span v-else class="badge bg-amber-500/15 text-amber-300">not used</span>
          <a v-if="pick.file(s.file)" :href="pick.file(s.file)" target="_blank" rel="noopener noreferrer" class="btn btn-ghost btn-sm" title="Open the file in GitLab" :aria-label="`Open ${s.file} in GitLab`"><ExternalLink class="h-3.5 w-3.5" /></a>
        </div>
      </div>
      <p v-if="s.description" class="px-4 pt-3 text-sm text-ink-300">{{ s.description }}</p>
      <dl class="grid grid-cols-[6rem_minmax(0,1fr)] gap-x-4 gap-y-2 p-4 text-xs">
        <dt class="text-ink-400">Image</dt>
        <dd class="font-mono text-ink-200 [overflow-wrap:anywhere]">{{ s.image || 'Without a value' }}<span v-if="missing(s)" class="badge ml-2 bg-amber-500/15 font-sans text-amber-300">not built</span></dd>
        <template v-if="s.command"><dt class="text-ink-400">Command</dt><dd class="font-mono text-ink-200 [overflow-wrap:anywhere]">{{ s.command }}</dd></template>
        <dt class="text-ink-400">Weight</dt><dd class="text-ink-200">{{ s.weight || 'default' }}</dd>
        <dt class="text-ink-400">Health check</dt><dd class="text-ink-200">{{ s.healthcheck ? 'yes' : 'none' }}</dd>
        <template v-if="env(s).length">
          <dt class="text-ink-400">Environment</dt>
          <dd><details><summary class="cursor-pointer text-ink-200">{{ env(s).length }} {{ env(s).length === 1 ? 'variable' : 'variables' }}</summary><div v-for="[k, v] in env(s)" :key="k" class="mt-1 font-mono text-ink-300 [overflow-wrap:anywhere]"><span class="text-ink-100">{{ k }}</span>={{ v }}</div></details></dd>
        </template>
      </dl>
    </section>
  </div>
</template>
