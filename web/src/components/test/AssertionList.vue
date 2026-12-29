<script setup>
import { computed, ref } from 'vue'
import { CheckCircle2, ChevronRight, XCircle } from 'lucide-vue-next'
import CodeView from '../CodeView.vue'
import EmptyState from '../EmptyState.vue'
import SnapshotDiff from './SnapshotDiff.vue'
import { pretty } from '../../format'

const props = defineProps({ view: Object, artifactUrl: Function })
// The failed ones first; the order within the groups stays.
const list = computed(() => props.view.assertions.map((a, i) => ({ ...a, i })).sort((a, b) => a.passed - b.passed || a.i - b.i))
const failed = computed(() => list.value.filter((a) => !a.passed).length)
const showPassed = ref(false)
const visible = computed(() => (failed.value && !showPassed.value ? list.value.filter((a) => !a.passed) : list.value))

const names = { 'response.statusCode': 'Status code', 'response.body.snapshot': 'Response snapshot', 'cli.exitCode': 'Exit code', 'cli.stdout.snapshot': 'Output snapshot', 'cli.stderr.snapshot': 'Error output snapshot' }
function title(a) {
  if (a.json_path) return a.json_path
  if (names[a.type]) return names[a.type]
  const m = /^artifact\.(.+)\.(exists|size|snapshot)$/.exec(a.type)
  if (m) return `File ${m[1]}`
  return a.type.replace(/^response\.headers\./, 'Header ').replace(/^response\.body\./, 'Body ').replace(/^cli\./, 'CLI ')
}
const file = (p) => p?.split('/').pop()
const isLong = (s) => (s || '').length > 80 || /\n/.test(s || '')
</script>

<template>
  <EmptyState v-if="!list.length" title="No assertion results" :text="['pending', 'running'].includes(view.test.status) ? 'Results appear when the test finishes.' : 'The assertions were not checked.'" />
  <div v-else>
    <ul class="divide-y divide-ink-800">
      <li v-for="a in visible" :key="a.i" class="px-4 py-3">
        <div class="flex items-start gap-2.5">
          <CheckCircle2 v-if="a.passed" class="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" aria-label="Passed" />
          <XCircle v-else class="mt-0.5 h-4 w-4 shrink-0 text-red-400" aria-label="Failed" />
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-baseline gap-x-2">
              <span class="text-sm font-medium [overflow-wrap:anywhere]" :class="[a.passed ? 'text-ink-100' : 'text-red-200', a.json_path && 'font-mono text-xs']">{{ title(a) }}</span>
              <span v-if="a.snapshot" class="text-xs text-ink-400" :title="a.snapshot">{{ a.passed ? 'matches' : a.actual === '(file missing)' ? 'is missing:' : 'differs from' }} <span class="font-mono">{{ file(a.snapshot) }}</span></span>
              <span v-else class="text-xs text-ink-400 [overflow-wrap:anywhere]">{{ a.message }}</span>
            </div>
            <template v-if="!a.passed">
              <SnapshotDiff v-if="a.snapshot && a.actual === '(differs)'" class="mt-2" :assertion="a" :view="view" :artifact-url="artifactUrl" />
              <div v-else-if="a.snapshot" class="mt-1 text-sm text-ink-300">{{ a.message }}</div>
              <div v-else-if="a.expected || a.actual" class="mt-2 grid gap-2 md:grid-cols-2">
                <div v-for="[label, val, cls] in [['Expected', a.expected, 'text-emerald-300'], ['Actual', a.actual, 'text-red-300']]" :key="label" class="min-w-0">
                  <div class="mb-1 text-xs text-ink-400">{{ label }}</div>
                  <CodeView v-if="isLong(val)" :text="pretty(val)" max-height="16rem" />
                  <div v-else class="rounded-lg border border-ink-700/70 bg-ink-950 px-3 py-2 font-mono text-xs" :class="cls">{{ val || '(empty)' }}</div>
                </div>
              </div>
            </template>
          </div>
        </div>
      </li>
    </ul>
    <button v-if="failed && failed < list.length" type="button" class="flex w-full items-center gap-2 border-t border-ink-800 px-4 py-2.5 text-xs text-ink-400 hover:text-ink-100" :aria-expanded="showPassed" @click="showPassed = !showPassed">
      <ChevronRight class="h-3.5 w-3.5 transition-transform" :class="showPassed && 'rotate-90'" />{{ showPassed ? 'Hide' : 'Show' }} {{ list.length - failed }} passed
    </button>
  </div>
</template>
