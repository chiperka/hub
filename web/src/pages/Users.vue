<script setup>
import { onMounted, ref } from 'vue'
import { Plus, Trash2 } from 'lucide-vue-next'
import { api, session } from '../api'
import { ago } from '../format'
import PageHeader from '../components/PageHeader.vue'
import Spinner from '../components/Spinner.vue'
import Modal from '../components/Modal.vue'
import { toast, toastError } from '../components/toast'

const users = ref(null)
const adding = ref(false)
const removing = ref(null)
const form = ref({ email: '', name: '', password: '' })

async function load() {
  try { users.value = await api.get('/api/users') } catch (e) { toastError(e) }
}
onMounted(load)
async function add() {
  try { await api.post('/api/users', form.value); adding.value = false; form.value = { email: '', name: '', password: '' }; load(); toast('Account created') } catch (e) { toastError(e) }
}
async function remove() {
  const u = removing.value
  removing.value = null
  try { await api.del(`/api/users/${u.id}`); load(); toast('Account deleted') } catch (e) { toastError(e) }
}
</script>

<template>
  <PageHeader title="Users" subtitle="All accounts of the hub. What they see depends on the organizations they are members of.">
    <button class="btn btn-primary" @click="adding = true"><Plus class="h-4 w-4" />New account</button>
  </PageHeader>
  <Spinner v-if="!users" />
  <ul v-else class="card divide-y divide-ink-800">
    <li v-for="u in users" :key="u.id" class="flex items-center gap-3 px-4 py-3">
      <div class="grid h-9 w-9 shrink-0 place-items-center rounded-full bg-ink-700 text-sm font-semibold uppercase">{{ (u.name || u.email)[0] }}</div>
      <div class="min-w-0 flex-1">
        <div class="truncate text-sm font-medium text-ink-100">{{ u.name || u.email }}</div>
        <div class="truncate text-xs text-ink-400"><template v-if="u.name">{{ u.email }} · </template>created {{ ago(u.created_at) }}</div>
      </div>
      <button v-if="u.email !== session.principal?.email" class="btn btn-ghost btn-sm" :aria-label="`Delete ${u.email}`" @click="removing = u"><Trash2 class="h-3.5 w-3.5" /></button>
    </li>
  </ul>

  <Modal v-if="adding" title="New account" @close="adding = false">
    <form id="new-user" class="space-y-3" autocomplete="off" @submit.prevent="add">
      <div><label class="label" for="u-email">Email</label><input id="u-email" v-model="form.email" class="input" type="email" autocomplete="off" required autofocus /></div>
      <div><label class="label" for="u-name">Name</label><input id="u-name" v-model="form.name" class="input" maxlength="100" autocomplete="off" /></div>
      <div><label class="label" for="u-password">Initial password</label><input id="u-password" v-model="form.password" class="input" type="password" minlength="8" autocomplete="new-password" required /></div>
      <p class="text-xs text-ink-400">The account sees no projects until someone adds it to an organization.</p>
    </form>
    <template #footer><button class="btn" @click="adding = false">Cancel</button><button class="btn btn-primary" form="new-user">Create</button></template>
  </Modal>
  <Modal v-if="removing" title="Delete account" @close="removing = null">
    <p class="text-sm text-ink-300">Delete the account of <b>{{ removing.name || removing.email }}</b>? It is signed out and removed from all organizations. This cannot be undone.</p>
    <template #footer><button class="btn" @click="removing = null">Cancel</button><button class="btn btn-danger" @click="remove">Delete account</button></template>
  </Modal>
</template>
