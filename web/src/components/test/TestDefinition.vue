<script setup>
import { computed } from 'vue'
import { ChevronRight, Container, ExternalLink } from 'lucide-vue-next'
import CodeView from '../CodeView.vue'
import CopyButton from '../CopyButton.vue'
import FilePreview from '../FilePreview.vue'
import { bytes, dateTime } from '../../format'
import { baseName, fileKind } from '../../lib/files'
import { parseImage } from '../../lib/image'
import { gitlabLinks } from '../../lib/gitlab'
import { useQuery } from '../../lib/query'

const props = defineProps({ view: Object })
const tab = useQuery('definition', 'overview')
const file = useQuery('file')
const definition = computed(() => props.view.test.definition || {})

// The definition knows every service, the results only those that have started.
const services = computed(() => {
  const ran = Object.fromEntries(props.view.services.map((s) => [s.name, s]))
  return (definition.value.services || props.view.services).map((s) => {
    const name = s.name || s.ref
    return { name, ...parseImage(ran[name]?.image || s.image || ''), info: ran[name]?.image_info, env: Object.keys(s.environment || {}) }
  })
})
const hasInfo = computed(() => services.value.some((s) => s.info))
const url = (f) => `/api/runs/${props.view.test.run_id}/snapshots/${f.path.split('/').map(encodeURIComponent).join('/')}`
const links = computed(() => gitlabLinks(props.view.run?.origin))
const words = (list) => (list || []).join(' ')
</script>

<template>
  <div class="p-4">
    <div class="seg mb-4">
      <button type="button" :aria-pressed="tab !== 'source'" @click="tab = 'overview'">Images and files</button>
      <button type="button" :aria-pressed="tab === 'source'" @click="tab = 'source'">Source</button>
    </div>
    <CodeView v-if="tab === 'source'" :text="JSON.stringify(definition)" lang="json" max-height="75vh" />
    <template v-else>
      <h3 class="mb-2 text-sm font-medium text-ink-100">Images <span class="text-ink-400">{{ services.length }}</span></h3>
      <p v-if="!services.length" class="text-sm text-ink-400">The test starts no services.</p>
      <p v-else-if="!hasInfo" class="mb-2 text-xs text-ink-400">Size, digest and platform are known once the services start on a worker 2.13 or newer.</p>
      <div class="grid gap-3 xl:grid-cols-2">
        <article v-for="s in services" :key="s.name" class="rounded-lg border border-ink-700/70 bg-ink-950 p-3">
          <div class="flex items-start gap-3">
            <div class="grid h-9 w-9 shrink-0 place-items-center rounded-lg bg-sky-500/10 text-sky-300"><Container class="h-5 w-5" /></div>
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2"><span class="font-medium text-ink-100">{{ s.name }}</span><span v-if="s.info?.size" class="badge badge-neutral">{{ bytes(s.info.size) }}</span><span v-if="s.info?.platform" class="badge badge-neutral">{{ s.info.platform }}</span></div>
              <div class="mt-0.5 truncate font-mono text-xs text-ink-300" :title="s.repository">{{ s.repository }}</div>
            </div>
            <CopyButton icon label="Copy image name" :text="s.image" />
          </div>
          <dl class="mt-3 grid grid-cols-[5.5rem_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs">
            <dt class="text-ink-400">Registry</dt><dd class="truncate font-mono text-ink-200">{{ s.registry }}</dd>
            <dt class="text-ink-400">Tag</dt><dd class="truncate font-mono text-ink-200" :title="s.tag">{{ s.tag }}</dd>
            <template v-if="s.info">
              <template v-if="s.info.digest"><dt class="text-ink-400">Digest</dt><dd class="truncate font-mono text-ink-200" :title="s.info.digest">{{ s.info.digest }}</dd></template>
              <template v-if="s.info.created"><dt class="text-ink-400">Built</dt><dd class="text-ink-200">{{ dateTime(s.info.created) }}<span v-if="s.info.layers" class="text-ink-400"> · {{ s.info.layers }} layers</span></dd></template>
              <template v-if="words(s.info.entrypoint) || words(s.info.command)"><dt class="text-ink-400">Starts</dt><dd class="truncate font-mono text-ink-200" :title="`${words(s.info.entrypoint)} ${words(s.info.command)}`">{{ words(s.info.entrypoint) }} {{ words(s.info.command) }}</dd></template>
              <template v-if="s.info.exposed_ports?.length"><dt class="text-ink-400">Ports</dt><dd class="font-mono text-ink-200">{{ s.info.exposed_ports.join(', ') }}</dd></template>
            </template>
            <template v-if="s.env.length"><dt class="text-ink-400">Variables</dt><dd class="font-mono text-ink-200 [overflow-wrap:anywhere]">{{ s.env.join(', ') }}</dd></template>
          </dl>
        </article>
      </div>

      <h3 class="mb-2 mt-6 text-sm font-medium text-ink-100">Files the test needs <span class="text-ink-400">{{ view.files?.length || 0 }}</span></h3>
      <p v-if="!view.files?.length" class="text-sm text-ink-400">The test needs no files from the project.</p>
      <div v-else class="divide-y divide-ink-800 overflow-hidden rounded-lg border border-ink-700/70">
        <div v-for="f in view.files" :key="f.path">
          <div class="flex items-center hover:bg-ink-850"><button type="button" class="flex min-w-0 flex-1 items-center gap-2 px-3 py-2 text-left" :disabled="f.missing" :aria-expanded="file === f.path" @click="file = file === f.path ? '' : f.path">
            <ChevronRight class="h-4 w-4 shrink-0 text-ink-500 transition-transform" :class="[file === f.path && 'rotate-90', f.missing && 'invisible']" />
            <component :is="fileKind(f.path).icon" class="h-4 w-4 shrink-0" :class="fileKind(f.path).color" />
            <span class="min-w-0 flex-1"><span class="block font-mono text-xs text-ink-100">{{ baseName(f.path) }}</span><span class="block truncate font-mono text-[11px] text-ink-400" :title="f.path">{{ f.path }}</span></span>
            <span v-if="f.missing" class="badge badge-amber">not uploaded</span><span v-else class="font-mono text-xs text-ink-400">{{ bytes(f.size) }}</span>
          </button><a v-if="links.file?.(f.path)" :href="links.file(f.path)" target="_blank" rel="noopener noreferrer" class="btn btn-ghost btn-sm mr-2 shrink-0" title="Open in GitLab" :aria-label="`Open ${baseName(f.path)} in GitLab`"><ExternalLink class="h-3.5 w-3.5" /></a></div>
          <div v-if="file === f.path && !f.missing" class="border-t border-ink-800 p-3"><FilePreview :src="url(f)" :name="f.path" :size="f.size" /></div>
        </div>
      </div>
    </template>
  </div>
</template>
