<script setup>
import { computed } from 'vue'
const props = defineProps({ name: String, rows: { type: Array, default: () => [] }, total: Number, maxHeight: String })
const columns = computed(() => props.rows.reduce((n, r) => Math.max(n, r.length), 0))
</script>

<template>
  <div class="overflow-hidden rounded-lg border border-ink-700/70 bg-ink-950">
    <div class="overflow-auto" :style="{ maxHeight }">
      <div v-if="!rows.length" class="p-6 text-center text-sm text-ink-400">The table is empty.</div>
      <table v-else class="w-max min-w-full border-collapse text-xs">
        <tbody>
          <tr v-for="(r, i) in rows" :key="i" :class="i === 0 ? 'sticky top-0 bg-ink-800 font-medium text-ink-100' : 'text-ink-200 hover:bg-ink-900'">
            <td class="select-none border-r border-ink-700/70 px-2 py-1 text-right font-mono text-ink-500">{{ i + 1 }}</td>
            <td v-for="c in columns" :key="c" class="max-w-md truncate border-b border-r border-ink-800 px-2 py-1" :title="r[c - 1]">{{ r[c - 1] }}</td>
          </tr>
        </tbody>
      </table>
    </div>
    <div v-if="total > rows.length" class="border-t border-ink-700/70 px-3 py-1.5 text-xs text-ink-400">First {{ rows.length }} of {{ total }} rows. Download the file to see all.</div>
  </div>
</template>
