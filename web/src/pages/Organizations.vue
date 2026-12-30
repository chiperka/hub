<script setup>
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { Building2, Plus } from 'lucide-vue-next'
import { api } from '../api'
import { loadOrgs, orgs } from '../lib/project'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import Spinner from '../components/Spinner.vue'
import Modal from '../components/Modal.vue'
import { toastError } from '../components/toast'

const router = useRouter()
const adding = ref(false)
const form = ref({ name: '', slug: '' })
const count = (n, one, many) => `${n} ${n === 1 ? one : many}`
loadOrgs().catch(toastError)

async function create() {
  try {
    const o = await api.post('/api/orgs', form.value)
    await loadOrgs()
    router.push(`/orgs/${o.slug}`)
  } catch (e) { toastError(e) }
}
</script>

<template>
  <PageHeader title="Organizations" subtitle="An organization owns projects. Its members see and manage all of them.">
    <button class="btn btn-primary" @click="adding = true"><Plus class="h-4 w-4" />New organization</button>
  </PageHeader>
  <Spinner v-if="!orgs.list" />
  <div v-else-if="!orgs.list.length" class="card"><EmptyState :icon="Building2" title="You are not in any organization" text="Create one, or ask a member of an existing one to add you." /></div>
  <div v-else class="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
    <router-link v-for="o in orgs.list" :key="o.id" :to="`/orgs/${o.slug}`" class="card flex items-center gap-3 p-4 transition hover:border-ink-500">
      <div class="grid h-10 w-10 shrink-0 place-items-center rounded-lg bg-emerald-500/15 text-emerald-300"><Building2 class="h-5 w-5" /></div>
      <div class="min-w-0">
        <div class="truncate font-medium text-ink-100">{{ o.name }}</div>
        <div class="text-xs text-ink-400">{{ count(o.project_count, 'project', 'projects') }} · {{ count(o.member_count, 'member', 'members') }}</div>
      </div>
    </router-link>
  </div>

  <Modal v-if="adding" title="New organization" @close="adding = false">
    <form id="new-org" class="space-y-3" @submit.prevent="create">
      <div><label class="label" for="o-name">Name</label><input id="o-name" v-model="form.name" class="input" maxlength="100" required autofocus /></div>
      <div><label class="label" for="o-slug">Slug</label><input id="o-slug" v-model="form.slug" class="input font-mono" placeholder="Made from the name" /><p class="mt-1.5 text-xs text-ink-400">Used in addresses. It cannot be changed later.</p></div>
    </form>
    <template #footer><button class="btn" @click="adding = false">Cancel</button><button class="btn btn-primary" form="new-org">Create</button></template>
  </Modal>
</template>
