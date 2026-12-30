<script setup>
import { onMounted, ref } from 'vue'
import { Info } from 'lucide-vue-next'
import { api } from '../api'
import PageHeader from '../components/PageHeader.vue'

const info = ref(null)
onMounted(async () => { info.value = await api.get('/api/connect') })
</script>

<template>
  <PageHeader title="Hub settings" />
  <div class="grid gap-4 xl:grid-cols-2">
    <div v-if="info" class="card p-5">
      <div class="mb-3 flex items-center gap-2"><Info class="h-4 w-4 text-ink-400" /><h2 class="card-title">About this server</h2></div>
      <dl class="grid grid-cols-[10rem_1fr] gap-y-2 text-sm">
        <dt class="text-ink-400">Version</dt><dd class="font-mono">{{ info.version }}</dd>
        <dt class="text-ink-400">Public URL</dt><dd class="font-mono">{{ info.server_url }}</dd>
        <dt class="text-ink-400">Authentication</dt><dd>{{ info.auth_disabled ? 'disabled (local mode)' : 'enabled' }}</dd>
        <dt class="text-ink-400">Worker image</dt><dd class="break-all font-mono text-xs">{{ info.worker_image || 'not set (CHIPERKA_WORKER_IMAGE)' }}</dd>
      </dl>
      <p class="mt-4 text-xs text-ink-400">Configuration is done with environment variables (<span class="kbd">CHIPERKA_PUBLIC_URL</span>, <span class="kbd">CHIPERKA_RETENTION_DAYS</span>, <span class="kbd">CHIPERKA_WORKER_JOIN_TOKEN</span>, …) — see the README.</p>
    </div>
  </div>
</template>
