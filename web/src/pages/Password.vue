<script setup>
import { ref } from 'vue'
import { api } from '../api'
import PageHeader from '../components/PageHeader.vue'
import { toast, toastError } from '../components/toast'

const pw = ref({ current: '', new: '' })
async function save() {
  try { await api.post('/api/me/password', pw.value); pw.value = { current: '', new: '' }; toast('Password changed') } catch (e) { toastError(e) }
}
</script>

<template>
  <PageHeader title="Password" />
  <form class="card max-w-xl" @submit.prevent="save">
    <div class="space-y-4 p-4">
      <div><label class="label" for="pw-current">Current password</label><input id="pw-current" v-model="pw.current" type="password" class="input" autocomplete="current-password" required /></div>
      <div><label class="label" for="pw-new">New password</label><input id="pw-new" v-model="pw.new" type="password" class="input" minlength="8" autocomplete="new-password" required /></div>
    </div>
    <div class="flex justify-end border-t border-ink-700/70 px-4 py-3"><button class="btn btn-primary">Change password</button></div>
  </form>
</template>
