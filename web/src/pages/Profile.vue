<script setup>
import { onMounted, ref } from 'vue'
import { api, loadSession } from '../api'
import PageHeader from '../components/PageHeader.vue'
import Spinner from '../components/Spinner.vue'
import { toast, toastError } from '../components/toast'

const user = ref(null)
const name = ref('')
const loaded = ref(false)

onMounted(async () => {
  try { user.value = (await api.get('/api/me')).user; name.value = user.value?.name || '' } catch (e) { toastError(e) }
  loaded.value = true
})
async function save() {
  try { user.value = await api.put('/api/me', { name: name.value }); name.value = user.value.name; await loadSession(); toast('Saved') } catch (e) { toastError(e) }
}
</script>

<template>
  <PageHeader title="Profile" />
  <Spinner v-if="!loaded" />
  <p v-else-if="!user" class="text-sm text-ink-400">You are not signed in, so there is no profile.</p>
  <form v-else class="card max-w-xl" @submit.prevent="save">
    <div class="space-y-4 p-4">
      <div><label class="label" for="u-name">Name</label><input id="u-name" v-model="name" class="input" maxlength="100" autocomplete="name" :placeholder="user.email" /><p class="mt-1.5 text-xs text-ink-400">Shown to members of your organizations and at the runs you start.</p></div>
      <div><span class="label">Email</span><div class="py-1 text-sm text-ink-200">{{ user.email }}</div></div>
    </div>
    <div class="flex justify-end border-t border-ink-700/70 px-4 py-3"><button class="btn btn-primary">Save</button></div>
  </form>
</template>
