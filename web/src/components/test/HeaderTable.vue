<script setup>
import { ref } from 'vue'
import { Eye, EyeOff } from 'lucide-vue-next'
import CopyButton from '../CopyButton.vue'
import { isSecret, mask } from '../../lib/http'
defineProps({ rows: Array, empty: String })
const shown = ref(new Set())
function toggle(i) {
  const s = new Set(shown.value)
  s.has(i) ? s.delete(i) : s.add(i)
  shown.value = s
}
</script>

<template>
  <p v-if="!rows.length" class="py-3 text-sm text-ink-400">{{ empty }}</p>
  <div v-else class="overflow-hidden rounded-lg border border-ink-700/70 bg-ink-950 font-mono text-xs">
    <div v-for="([k, val], i) in rows" :key="i" class="group flex items-start gap-3 border-b border-ink-800 px-3 py-1.5 last:border-b-0">
      <span class="w-48 shrink-0 break-words text-sky-300">{{ k }}</span>
      <span class="min-w-0 flex-1 text-ink-200 [overflow-wrap:anywhere]">{{ isSecret(k) && !shown.has(i) ? mask(val) : val }}</span>
      <button v-if="isSecret(k)" type="button" class="icon-btn" :aria-label="shown.has(i) ? 'Hide value' : 'Show value'" :title="shown.has(i) ? 'Hide value' : 'Show value'" @click="toggle(i)">
        <EyeOff v-if="shown.has(i)" class="h-3.5 w-3.5" /><Eye v-else class="h-3.5 w-3.5" />
      </button>
      <CopyButton icon :text="val" class="opacity-0 focus:opacity-100 group-hover:opacity-100" />
    </div>
  </div>
</template>
