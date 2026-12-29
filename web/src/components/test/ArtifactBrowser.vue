<script setup>
import { computed, watch } from 'vue'
import { ArrowDownToLine, ArrowLeft, LayoutGrid, List } from 'lucide-vue-next'
import EmptyState from '../EmptyState.vue'
import FilePreview from '../FilePreview.vue'
import { bytes } from '../../format'
import { baseName, fileKind, groupArtifacts } from '../../lib/files'

const props = defineProps({ artifacts: Array, services: Array, url: Function, changed: Object, selected: String, layout: String })
const emit = defineEmits(['select', 'layout'])

const saved = localStorage.getItem('chiperka.artifacts')
const grid = computed(() => (props.layout || saved) === 'grid')
function setLayout(name) {
  localStorage.setItem('chiperka.artifacts', name)
  emit('layout', name)
}

const groups = computed(() => groupArtifacts(props.artifacts, props.services))
const files = computed(() => groups.value.flatMap((g) => g.files))
const current = computed(() => files.value.find((f) => f.name === props.selected) || null)
function firstFile() {
  const { files } = groups.value.find((g) => g.key === 'out') || groups.value[0]
  return files.find((f) => !['unknown', 'binary'].includes(fileKind(f.name).kind)) || files[0]
}
// The list opens with what the test produced itself rather than with a service log.
watch([files, grid], ([f, g]) => {
  if (!g && !current.value && f.length) emit('select', firstFile().name, true)
}, { immediate: true })

const THUMBNAIL = 5 * 1024 * 1024
const hasThumbnail = (f) => fileKind(f.name).kind === 'image' && f.size < THUMBNAIL
const note = (f) => (props.changed[f.name] === false ? 'no change' : bytes(f.size))
</script>

<template>
  <EmptyState v-if="!artifacts.length" title="No artifacts" text="Service logs and files that the test declares as artifacts appear here." />
  <div v-else>
    <div class="flex items-center gap-3 border-b border-ink-700/70 px-4 py-2">
      <button v-if="grid && current" type="button" class="btn btn-sm" @click="emit('select', '')"><ArrowLeft class="h-3.5 w-3.5" />All files</button>
      <span v-else class="text-xs text-ink-400">{{ files.length }} {{ files.length === 1 ? 'file' : 'files' }}</span>
      <div class="seg ml-auto" role="group" aria-label="Layout">
        <button type="button" class="flex items-center gap-1" :aria-pressed="!grid" @click="setLayout('list')"><List class="h-3.5 w-3.5" />List</button>
        <button type="button" class="flex items-center gap-1" :aria-pressed="grid" @click="setLayout('grid')"><LayoutGrid class="h-3.5 w-3.5" />Grid</button>
      </div>
    </div>

    <div v-if="grid && !current" class="space-y-6 p-4">
      <section v-for="g in groups" :key="g.key">
        <h3 class="mb-2 text-xs text-ink-400">{{ g.title }}</h3>
        <div class="grid grid-cols-[repeat(auto-fill,minmax(11rem,1fr))] gap-3">
          <div v-for="f in g.files" :key="f.name" class="group relative">
            <button type="button" class="block w-full overflow-hidden rounded-lg border border-ink-700/70 bg-ink-950 text-left transition hover:border-ink-500" :title="f.name" @click="emit('select', f.name)">
              <span class="flex h-24 items-center justify-center overflow-hidden" :class="hasThumbnail(f) && 'checkerboard'">
                <img v-if="hasThumbnail(f)" :src="url(f)" alt="" loading="lazy" class="h-full w-full object-contain" />
                <component :is="fileKind(f.name).icon" v-else class="h-9 w-9" :class="fileKind(f.name).color" :stroke-width="1.5" />
              </span>
              <span class="block border-t border-ink-700/70 bg-ink-900 px-3 py-2">
                <span class="block truncate font-mono text-xs text-ink-100">{{ baseName(f.name) }}</span>
                <span class="mt-1 flex h-4 items-center"><span v-if="changed[f.name] === true" class="badge badge-amber">changed</span><span v-else class="font-mono text-[11px] text-ink-400">{{ note(f) }}</span></span>
              </span>
            </button>
            <a class="icon-btn absolute right-1.5 top-1.5 bg-ink-800 opacity-0 focus:opacity-100 group-hover:opacity-100" :href="url(f, true)" :aria-label="`Download ${baseName(f.name)}`" title="Download"><ArrowDownToLine class="h-3.5 w-3.5" /></a>
          </div>
        </div>
      </section>
    </div>

    <div v-else :class="!grid && 'grid lg:grid-cols-[17rem_minmax(0,1fr)]'">
      <nav v-if="!grid" class="border-b border-ink-700/70 p-2 lg:border-b-0 lg:border-r" aria-label="Artifacts">
        <div v-for="g in groups" :key="g.key" class="mb-3 last:mb-0">
          <div class="px-2 pb-1 text-xs text-ink-400">{{ g.title }}</div>
          <div v-for="f in g.files" :key="f.name" class="group flex items-center rounded-md" :class="current?.name === f.name ? 'bg-ink-700' : 'hover:bg-ink-850'">
            <button type="button" class="flex min-w-0 flex-1 items-center gap-2 px-2 py-1.5 text-left" :aria-current="current?.name === f.name" :title="f.name" @click="emit('select', f.name)">
              <component :is="fileKind(f.name).icon" class="h-4 w-4 shrink-0" :class="fileKind(f.name).color" />
              <span class="min-w-0 flex-1 truncate font-mono text-xs text-ink-100">{{ baseName(f.name) }}</span>
              <span v-if="changed[f.name] === true" class="badge badge-amber">changed</span>
              <span v-else class="shrink-0 font-mono text-[11px] text-ink-400">{{ note(f) }}</span>
            </button>
            <a class="icon-btn mr-1 opacity-0 focus:opacity-100 group-hover:opacity-100" :href="url(f, true)" :aria-label="`Download ${baseName(f.name)}`" title="Download"><ArrowDownToLine class="h-3.5 w-3.5" /></a>
          </div>
        </div>
      </nav>
      <div class="min-w-0 p-4">
        <template v-if="current">
          <div class="mb-3 flex items-center gap-2">
            <component :is="fileKind(current.name).icon" class="h-4 w-4 shrink-0" :class="fileKind(current.name).color" />
            <h3 class="min-w-0 truncate font-mono text-sm text-ink-100">{{ current.name }}</h3>
            <span class="ml-auto shrink-0 font-mono text-xs text-ink-400">{{ bytes(current.size) }}</span>
          </div>
          <FilePreview :key="current.name" :src="url(current)" :name="current.name" :size="current.size" />
        </template>
      </div>
    </div>
  </div>
</template>
