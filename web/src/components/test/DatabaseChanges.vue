<script setup>
import { CheckCircle2, Database } from 'lucide-vue-next'
import DiffView from '../DiffView.vue'
import Spinner from '../Spinner.vue'
defineProps({ diffs: Array }) // [{ name, title, text, changed, error }]
</script>

<template>
  <div class="divide-y divide-ink-800">
    <section v-for="d in diffs" :key="d.name" class="p-4">
      <div class="flex items-center gap-2">
        <Database class="h-4 w-4 text-sky-300" />
        <h3 class="font-mono text-sm text-ink-100">{{ d.title }}</h3>
        <span v-if="d.changed" class="badge badge-amber">changed</span>
        <span v-else-if="d.changed === false" class="flex items-center gap-1 text-xs text-ink-400"><CheckCircle2 class="h-3.5 w-3.5 text-emerald-400" />no changes</span>
      </div>
      <p v-if="d.error" class="mt-2 text-sm text-amber-200">{{ d.error }}</p>
      <Spinner v-else-if="d.text == null" />
      <DiffView v-else-if="d.changed" class="mt-3" :patch="d.text" before-label="Before the test" after-label="After the test" />
    </section>
  </div>
</template>
