<script setup>
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { UserPlus, Users } from 'lucide-vue-next'
import { api, session } from '../api'
import { ago } from '../format'
import { currentOrg, loadOrgs, loadProjects } from '../lib/project'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import Spinner from '../components/Spinner.vue'
import Modal from '../components/Modal.vue'
import { toast, toastError } from '../components/toast'

const props = defineProps({ org: String })
const router = useRouter()
const members = ref(null)
const adding = ref(false)
const removing = ref(null)
const newAccount = ref(false) // the email has no account yet, so ask for a name and a password
const form = ref({})
const url = `/api/orgs/${props.org}/members`

async function load() {
  try { members.value = await api.get(url) } catch (e) { if (e.status === 404) router.replace('/orgs'); else toastError(e) }
}
onMounted(load)

function open() {
  form.value = { email: '', name: '', password: '' }
  newAccount.value = false
  adding.value = true
}
async function add() {
  try {
    await api.post(url, newAccount.value ? form.value : { email: form.value.email })
    adding.value = false
    toast(newAccount.value ? 'Account created and added' : 'Member added')
    load()
    loadOrgs()
  } catch (e) {
    if (e.body?.code === 'no_account' && !newAccount.value) newAccount.value = true
    else toastError(e)
  }
}
const isMe = (m) => m.email === session.principal?.email
async function remove() {
  const m = removing.value
  try {
    await api.del(`${url}/${m.id}`)
    removing.value = null
    await Promise.all([loadOrgs(), loadProjects()])
    if (isMe(m)) router.push('/orgs')
    else { toast('Member removed'); load() }
  } catch (e) { removing.value = null; toastError(e) }
}
</script>

<template>
  <PageHeader title="Members" subtitle="Every member has the same rights: all projects, runs, tokens and members of the organization.">
    <button class="btn btn-primary" @click="open"><UserPlus class="h-4 w-4" />Add member</button>
  </PageHeader>
  <Spinner v-if="!members" />
  <div v-else class="card">
    <EmptyState v-if="!members.length" :icon="Users" title="No members" text="Login is off, so everyone who reaches the hub sees this organization." />
    <ul v-else class="divide-y divide-ink-800">
      <li v-for="m in members" :key="m.id" class="flex items-center gap-3 px-4 py-3">
        <div class="grid h-9 w-9 shrink-0 place-items-center rounded-full bg-ink-700 text-sm font-semibold uppercase">{{ (m.name || m.email)[0] }}</div>
        <div class="min-w-0 flex-1">
          <div class="truncate text-sm font-medium text-ink-100">{{ m.name || m.email }}<span v-if="isMe(m)" class="ml-2 rounded bg-ink-800 px-1.5 py-0.5 text-[11px] font-normal text-ink-300">you</span></div>
          <div class="truncate text-xs text-ink-400"><template v-if="m.name">{{ m.email }} · </template>added {{ ago(m.added_at) }}</div>
        </div>
        <button v-if="members.length > 1" class="btn btn-ghost btn-sm" @click="removing = m">{{ isMe(m) ? 'Leave' : 'Remove' }}</button>
      </li>
    </ul>
  </div>

  <Modal v-if="adding" title="Add member" @close="adding = false">
    <form id="add-member" class="space-y-3" autocomplete="off" @submit.prevent="add">
      <div><label class="label" for="m-email">Email</label><input id="m-email" v-model="form.email" class="input" type="email" autocomplete="off" required autofocus @input="newAccount = false" /></div>
      <template v-if="newAccount">
        <p class="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-sm text-amber-100">This person has no account yet. Create it here and pass the password on yourself; the hub sends no emails.</p>
        <div><label class="label" for="m-name">Name</label><input id="m-name" v-model="form.name" class="input" maxlength="100" autocomplete="off" /></div>
        <div><label class="label" for="m-password">Initial password</label><input id="m-password" v-model="form.password" class="input" type="password" minlength="8" autocomplete="new-password" required /><p class="mt-1.5 text-xs text-ink-400">At least 8 characters. They can change it in their profile.</p></div>
      </template>
    </form>
    <template #footer><button class="btn" @click="adding = false">Cancel</button><button class="btn btn-primary" form="add-member">{{ newAccount ? 'Create account and add' : 'Add' }}</button></template>
  </Modal>
  <Modal v-if="removing" :title="isMe(removing) ? 'Leave organization' : 'Remove member'" @close="removing = null">
    <p class="text-sm text-ink-300"><template v-if="isMe(removing)">Leave <b>{{ currentOrg?.name }}</b>? You will no longer see its projects and runs until someone adds you back.</template><template v-else>Remove <b>{{ removing.name || removing.email }}</b> from <b>{{ currentOrg?.name }}</b>? The account stays. API tokens belong to the organization and keep working.</template></p>
    <template #footer><button class="btn" @click="removing = null">Cancel</button><button class="btn btn-danger" @click="remove">{{ isMe(removing) ? 'Leave' : 'Remove' }}</button></template>
  </Modal>
</template>
