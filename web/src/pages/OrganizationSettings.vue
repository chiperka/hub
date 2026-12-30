<script setup>
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Trash2 } from 'lucide-vue-next'
import { api } from '../api'
import { loadOrgs } from '../lib/project'
import PageHeader from '../components/PageHeader.vue'
import Spinner from '../components/Spinner.vue'
import Modal from '../components/Modal.vue'
import { toast, toastError } from '../components/toast'

const props = defineProps({ org: String })
const router = useRouter()
const saved = ref(null)
const name = ref('')
const removing = ref(false)
const url = `/api/orgs/${props.org}`

onMounted(async () => {
  try { saved.value = await api.get(url); name.value = saved.value.name } catch (e) { if (e.status === 404) router.replace('/orgs'); else toastError(e) }
})
async function save() {
  try { saved.value = await api.patch(url, { name: name.value }); name.value = saved.value.name; loadOrgs(); toast('Saved') } catch (e) { toastError(e) }
}
async function remove() {
  try { await api.del(url); await loadOrgs(); router.push('/orgs') } catch (e) { removing.value = false; toastError(e) }
}
</script>

<template>
  <PageHeader title="Organization settings" />
  <Spinner v-if="!saved" />
  <div v-else class="max-w-3xl space-y-4">
    <form class="card" @submit.prevent="save">
      <div class="grid gap-4 p-4 sm:grid-cols-2">
        <div><label class="label" for="o-name">Name</label><input id="o-name" v-model="name" class="input" maxlength="100" required /></div>
        <div><span class="label">Slug</span><div class="py-2 font-mono text-sm text-ink-200">{{ saved.slug }}</div></div>
      </div>
      <div class="flex justify-end border-t border-ink-700/70 px-4 py-3"><button class="btn btn-primary">Save</button></div>
    </form>
    <div class="card flex flex-wrap items-center gap-4 p-4">
      <p class="min-w-0 flex-1 basis-64 text-sm text-ink-300">{{ saved.project_count ? 'An organization can be deleted once it has no projects.' : 'Deletes the organization and its API tokens. This cannot be undone.' }}</p>
      <button class="btn btn-danger" :disabled="saved.project_count > 0" @click="removing = true"><Trash2 class="h-4 w-4" />Delete organization</button>
    </div>
  </div>
  <Modal v-if="removing" title="Delete organization" @close="removing = false">
    <p class="text-sm text-ink-300">Delete <b>{{ saved.name }}</b> with its API tokens? This cannot be undone.</p>
    <template #footer><button class="btn" @click="removing = false">Cancel</button><button class="btn btn-danger" @click="remove">Delete organization</button></template>
  </Modal>
</template>
