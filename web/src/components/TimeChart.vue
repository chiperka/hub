<script setup>
import { computed } from 'vue'

// A small line chart over time. series: [{ label, color, values: [{ ts, v }] }]
const props = defineProps({
  title: String,
  unit: { type: String, default: '' },
  series: { type: Array, default: () => [] },
  min: { type: Number, default: 0 },
  digits: { type: Number, default: 1 },
})

const W = 600
const H = 120

const chart = computed(() => {
  const all = props.series.flatMap((s) => s.values)
  if (all.length < 2) return null
  const from = Math.min(...all.map((p) => p.ts))
  const to = Math.max(...all.map((p) => p.ts))
  const max = Math.max(props.min, ...all.map((p) => p.v)) * 1.1 || 1
  const x = (ts) => ((ts - from) / Math.max(1, to - from)) * W
  const y = (v) => H - (v / max) * H
  const lines = props.series.map((s) => ({
    ...s,
    d: s.values.map((p, i) => `${i ? 'L' : 'M'}${x(p.ts).toFixed(1)},${y(p.v).toFixed(1)}`).join(''),
    last: s.values.length ? s.values[s.values.length - 1].v : 0,
  }))
  const ticks = []
  const step = 10 * 60_000
  for (let t = Math.ceil(from / step) * step; t <= to; t += step) {
    const d = new Date(t)
    ticks.push({ x: x(t), label: `${d.getHours()}:${String(d.getMinutes()).padStart(2, '0')}` })
  }
  return { lines, max: max / 1.1, ticks }
})

const fmt = (v) => (v == null ? '–' : Number(v).toFixed(props.digits))
</script>

<template>
  <div class="card p-4">
    <div class="mb-2 flex items-baseline justify-between gap-3">
      <div class="text-xs font-medium uppercase tracking-wide text-ink-400">{{ title }}</div>
      <div class="flex flex-wrap justify-end gap-x-3 text-xs">
        <span v-for="l in chart?.lines || []" :key="l.label" class="whitespace-nowrap">
          <span class="mr-1 inline-block h-2 w-2 rounded-full" :style="{ background: l.color }" />
          <span class="text-ink-400">{{ l.label }}</span>
          <span class="ml-1 font-semibold text-ink-100">{{ fmt(l.last) }}{{ unit }}</span>
        </span>
      </div>
    </div>
    <div v-if="!chart" class="grid h-[120px] place-items-center text-xs text-ink-500">collecting data…</div>
    <svg v-else :viewBox="`0 0 ${W} ${H + 14}`" class="h-[134px] w-full" preserveAspectRatio="none">
      <line x1="0" :x2="W" :y1="0" :y2="0" stroke="var(--color-ink-700)" stroke-dasharray="3 3" vector-effect="non-scaling-stroke" />
      <line x1="0" :x2="W" :y1="H" :y2="H" stroke="var(--color-ink-700)" vector-effect="non-scaling-stroke" />
      <text x="2" y="10" font-size="9" fill="var(--color-ink-500)">{{ fmt(chart.max) }}{{ unit }}</text>
      <path v-for="l in chart.lines" :key="l.label" :d="l.d" fill="none" :stroke="l.color" stroke-width="1.5" vector-effect="non-scaling-stroke" />
      <text v-for="t in chart.ticks" :key="t.x" :x="t.x" :y="H + 12" font-size="9" text-anchor="middle" fill="var(--color-ink-500)">{{ t.label }}</text>
    </svg>
  </div>
</template>
