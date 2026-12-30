<script setup>
import { computed, ref, watch } from 'vue'
import { ChevronRight, ExternalLink, Play, SquareTerminal, Unlink, Waypoints } from 'lucide-vue-next'
import { groupEndpoints, ownDescription } from '../../lib/endpoints'
import EmptyState from '../EmptyState.vue'
import CollectionTest from './CollectionTest.vue'

const props = defineProps({ endpoints: Array, loose: Array, total: Number, narrowed: Boolean, pick: Object })
const groups = computed(() => groupEndpoints(props.endpoints))

// Resources start folded when there are many; a filter opens what it left.
const unfold = computed(() => props.endpoints.length <= (props.narrowed ? 100 : 30))
const flipped = ref(new Set())
watch(unfold, () => { flipped.value = new Set() })
const isOpen = (g) => unfold.value !== flipped.value.has(g.id)
const opened = ref(new Set()) // endpoints, and the tests without one
function flip(set, id) {
  const s = new Set(set)
  s.has(id) ? s.delete(id) : s.add(id)
  return s
}
const methods = { GET: 'text-sky-300 bg-sky-500/10', POST: 'text-emerald-300 bg-emerald-500/10', PUT: 'text-amber-300 bg-amber-500/10', PATCH: 'text-amber-300 bg-amber-500/10', DELETE: 'text-red-300 bg-red-500/10' }
const LOOSE = 'tests without an endpoint'
const plural = (n, one) => `${n} ${one}${n === 1 ? '' : 's'}`
</script>

<template>
  <div v-if="!endpoints.length && !loose.length" class="card">
    <EmptyState v-if="total" title="No endpoints match" text="Change the filter or the branch." />
    <EmptyState v-else :icon="Waypoints" title="No endpoints described" text="Add files with kind: Endpoint to describe what the project can do over HTTP and on the command line." />
  </div>
  <div v-else class="space-y-3">
    <div v-if="groups.length" class="card overflow-hidden">
    <section v-for="g in groups" :key="g.id" class="border-b border-ink-800 last:border-b-0">
      <div class="flex items-center gap-3 px-4 py-2 hover:bg-ink-850">
        <input type="checkbox" class="h-4 w-4 shrink-0 accent-indigo-500" :aria-label="`Select tests of ${g.name}`" :disabled="!g.tests.length" :checked="pick.state(g.tests) === 'all'" :indeterminate="pick.state(g.tests) === 'some'" @change="pick.toggle(g.tests)" />
        <button type="button" class="flex min-w-0 flex-1 items-center gap-2 text-left" :aria-expanded="isOpen(g)" @click="flipped = flip(flipped, g.id)">
          <ChevronRight class="h-4 w-4 shrink-0 text-ink-400 transition-transform" :class="isOpen(g) && 'rotate-90'" />
          <component :is="g.cli ? SquareTerminal : Waypoints" class="h-4 w-4 shrink-0 text-indigo-300" />
          <span class="truncate text-sm font-medium text-ink-100">{{ g.name }}</span>
          <span class="shrink-0 text-xs text-ink-400">{{ g.endpoints.length }}</span>
        </button>
        <span class="flex shrink-0 gap-2 text-xs"><span v-if="pick.counts(g.tests).failed" class="text-red-300">{{ pick.counts(g.tests).failed }} failed</span><span class="hidden text-ink-400 sm:inline">{{ plural(g.tests.length, 'test') }}</span></span>
        <button type="button" class="btn btn-ghost btn-sm shrink-0" :disabled="pick.disabled || !g.tests.length" :title="`Run ${plural(g.tests.length, 'test')}`" :aria-label="`Run tests of ${g.name}`" @click="pick.run(g.tests)"><Play class="h-3.5 w-3.5" /></button>
      </div>
      <template v-for="e in isOpen(g) ? g.endpoints : []" :key="e.name">
        <div class="flex items-center gap-3 border-t border-ink-800 px-4 py-2 hover:bg-ink-850 sm:pl-8">
          <input type="checkbox" class="h-4 w-4 shrink-0 accent-indigo-500" :aria-label="`Select tests of ${e.name}`" :disabled="!e.tests.length" :checked="pick.state(e.tests) === 'all'" :indeterminate="pick.state(e.tests) === 'some'" @change="pick.toggle(e.tests)" />
          <button type="button" class="flex min-w-0 flex-1 items-center gap-2 text-left" :aria-expanded="opened.has(e.name)" @click="opened = flip(opened, e.name)">
            <ChevronRight class="h-4 w-4 shrink-0 text-ink-400 transition-transform" :class="opened.has(e.name) && 'rotate-90'" />
            <span v-if="e.method" class="w-14 shrink-0 rounded py-0.5 text-center font-mono text-[11px] font-semibold" :class="methods[e.method] || 'bg-ink-800 text-ink-300'">{{ e.method }}</span>
            <span class="min-w-0">
              <span class="block truncate font-mono text-[13px] text-ink-100" :title="e.url || e.command">{{ e.url || e.command || e.name }}</span>
              <span v-if="ownDescription(e)" class="block truncate text-xs text-ink-400">{{ ownDescription(e) }}</span>
            </span>
          </button>
          <span class="shrink-0 text-xs">
            <span v-if="!e.tests.length" class="badge bg-amber-500/15 text-amber-300">no test</span>
            <template v-else><span v-if="pick.counts(e.tests).failed" class="mr-2 text-red-300">{{ pick.counts(e.tests).failed }} failed</span><span class="hidden text-ink-400 sm:inline">{{ plural(e.tests.length, 'test') }}</span></template>
          </span>
          <a v-if="pick.file(e.file)" :href="pick.file(e.file)" target="_blank" rel="noopener noreferrer" class="btn btn-ghost btn-sm hidden shrink-0 sm:inline-flex" title="Open the file in GitLab" :aria-label="`Open ${e.file} in GitLab`"><ExternalLink class="h-3.5 w-3.5" /></a>
          <button type="button" class="btn btn-ghost btn-sm shrink-0" :disabled="pick.disabled || !e.tests.length" :title="`Run ${plural(e.tests.length, 'test')}`" :aria-label="`Run tests of ${e.name}`" @click="pick.run(e.tests)"><Play class="h-3.5 w-3.5" /></button>
        </div>
        <div v-if="opened.has(e.name)" class="border-t border-ink-800 bg-ink-950/40">
          <dl class="grid gap-x-6 gap-y-1.5 px-4 py-3 text-xs sm:grid-cols-[8rem_minmax(0,1fr)] sm:pl-20">
            <dt class="text-ink-400">Name</dt><dd class="font-mono text-ink-200 [overflow-wrap:anywhere]">{{ e.name }}</dd>
            <template v-if="e.service"><dt class="text-ink-400">Service</dt><dd class="font-mono text-ink-200">{{ e.service }}</dd></template>
            <template v-if="e.args?.length"><dt class="text-ink-400">Arguments</dt><dd><div v-for="a in e.args" :key="a.name" class="text-ink-300"><span class="font-mono text-ink-100">{{ a.name }}</span><template v-if="a.values?.length"> {{ a.values.join(' | ') }}</template><template v-if="a.default"> (default {{ a.default }})</template><template v-if="a.description"> – {{ a.description }}</template></div></dd></template>
            <template v-if="e.status_code"><dt class="text-ink-400">Returns</dt><dd class="font-mono text-ink-200">{{ e.status_code }}</dd></template>
            <template v-if="e.response?.length"><dt class="text-ink-400">Response</dt><dd><div v-for="p in e.response" :key="p.path" class="text-ink-300"><span class="font-mono text-ink-100">{{ p.path }}</span><template v-if="p.description"> – {{ p.description }}</template></div></dd></template>
          </dl>
          <div v-for="t in e.tests" :key="t.key" class="flex items-center gap-3 border-t border-ink-800 px-4 py-2 hover:bg-ink-850 sm:pl-20"><CollectionTest :test="t" :pick="pick" /></div>
        </div>
      </template>
    </section>
    </div>

    <section v-if="loose.length" class="card overflow-hidden">
      <button type="button" class="flex w-full items-center gap-2 px-4 py-2.5 text-left hover:bg-ink-850" :aria-expanded="opened.has(LOOSE)" @click="opened = flip(opened, LOOSE)">
        <ChevronRight class="h-4 w-4 shrink-0 text-ink-400 transition-transform" :class="opened.has(LOOSE) && 'rotate-90'" />
        <Unlink class="h-4 w-4 shrink-0 text-amber-300" />
        <span class="text-sm font-medium text-ink-100">Tests without an endpoint</span><span class="text-xs text-ink-400">{{ loose.length }}</span>
      </button>
      <template v-if="opened.has(LOOSE)"><div v-for="t in loose" :key="t.key" class="flex items-center gap-3 border-t border-ink-800 px-4 py-2 hover:bg-ink-850 sm:pl-8"><CollectionTest :test="t" :pick="pick" /><span v-if="t.endpoint" class="badge hidden bg-amber-500/15 text-amber-300 sm:inline-flex" title="The endpoint it names is not described">{{ t.endpoint }}?</span></div></template>
    </section>
  </div>
</template>
