<script setup>
import { useRoute } from 'vue-router'
const route = useRoute()
const tabs = [
  { to: '/admin/cloud', label: 'Servers' },
  { to: '/admin/cloud/image', label: 'Server image' },
]
</script>

<template>
  <nav class="mb-6 flex gap-1 border-b border-ink-700/70">
    <router-link v-for="t in tabs" :key="t.to" :to="t.to" class="tab" :class="route.path === t.to && 'tab-active'">{{ t.label }}</router-link>
  </nav>
</template>
