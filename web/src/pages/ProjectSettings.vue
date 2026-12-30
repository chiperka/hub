<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { AlertTriangle, CheckCircle2, CircleHelp, Container, ExternalLink, FolderGit2, Trash2, Variable, Wand2 } from 'lucide-vue-next'
import { api } from '../api'
import { loadOrgs, loadProjects } from '../lib/project'
import Modal from '../components/Modal.vue'
import PageHeader from '../components/PageHeader.vue'
import Spinner from '../components/Spinner.vue'
import { toast, toastError } from '../components/toast'

const props = defineProps({ slug: String })
const router = useRouter()
const saved = ref(null)
const f = ref(null)
const tokens = ref({ repository: '', registry: '' })
const check = ref(null)
const busy = ref('')
const found = ref(null)
const removing = ref(false)

function apply(s) {
  saved.value = s
  f.value = { name: s.name, ...JSON.parse(JSON.stringify(s.config)) }
  tokens.value = { repository: '', registry: '' }
}
async function load() {
  try { apply(await api.get(`/api/projects/${props.slug}/settings`)) } catch (e) { if (e.status === 404) router.replace('/projects'); else toastError(e); return }
  if (saved.value.config.repository.url) { runCheck(); loadVariables() }
}
onMounted(load)

const repo = computed(() => /^(https?:\/\/[^/]+)\/(.+?)(?:\.git|\/-\/.*|\/)?$/.exec(f.value?.repository.url.trim() || ''))
const tokenPage = computed(() => (repo.value ? `${repo.value[1]}/${repo.value[2]}/-/settings/access_tokens` : ''))
const gitlabRegistry = computed(() => (repo.value ? `registry.${repo.value[1].replace(/^https?:\/\//, '')}` : ''))

async function runCheck() {
  check.value = null
  busy.value ||= 'check'
  try { check.value = await api.post(`/api/projects/${props.slug}/settings/check`) } catch (e) { toastError(e) } finally { if (busy.value === 'check') busy.value = '' }
}
async function loadVariables() {
  try { found.value = await api.get(`/api/projects/${props.slug}/variables`) } catch { found.value = null }
}
async function save() {
  busy.value = 'save'
  try {
    const { name, ...config } = f.value
    config.variables = Object.fromEntries(Object.entries(config.variables).filter(([, v]) => v.trim()))
    apply(await api.put(`/api/projects/${props.slug}/settings`, { name, config, repository_token: tokens.value.repository, registry_token: tokens.value.registry }))
    toast('Settings saved')
    loadProjects()
    if (saved.value.config.repository.url) { await runCheck(); await loadVariables() } else { check.value = null; found.value = null }
  } catch (e) { toastError(e) } finally { busy.value = '' }
}

const variables = computed(() => {
  const list = found.value?.variables || []
  const names = new Set(list.map((v) => v.name))
  return [...list, ...Object.keys(f.value?.variables || {}).filter((n) => !names.has(n)).map((name) => ({ name, services: [], found: '' }))]
})
const fillable = computed(() => variables.value.filter((v) => v.found && f.value.variables[v.name] !== v.found))
function fill() { for (const v of fillable.value) f.value.variables[v.name] = v.found }

async function remove() {
  try {
    const p = (await loadProjects()).find((x) => x.slug === props.slug)
    await api.del(`/api/projects/${p.id}`)
    await loadProjects()
    toast('Project deleted')
    loadOrgs()
    router.push(`/orgs/${p.organization}`)
  } catch (e) { toastError(e) }
}
const icons = { ok: [CheckCircle2, 'text-emerald-300'], error: [AlertTriangle, 'text-red-300'], unknown: [CircleHelp, 'text-amber-300'] }
</script>

<template>
  <PageHeader title="Project settings" :subtitle="saved?.name">
    <button v-if="f" class="btn btn-primary" :disabled="!!busy && busy !== 'check'" @click="save">{{ busy === 'save' ? 'Saving…' : 'Save and check' }}</button>
  </PageHeader>
  <Spinner v-if="!f" />
  <form v-else class="max-w-3xl space-y-4" autocomplete="off" @submit.prevent="save">
    <p v-if="saved.error" class="rounded-xl border border-red-500/30 bg-red-500/5 p-4 text-sm text-red-200">{{ saved.error }}</p>

    <section class="card">
      <div class="card-header"><h2 class="card-title">General</h2></div>
      <div class="grid gap-4 p-4 sm:grid-cols-2">
        <div><label class="label" for="p-name">Name</label><input id="p-name" v-model="f.name" class="input" /></div>
        <div><span class="label">Slug used by the CLI</span><div class="py-2 font-mono text-sm text-ink-200">{{ slug }}</div></div>
      </div>
    </section>

    <section class="card">
      <div class="card-header"><h2 class="card-title flex items-center gap-2"><FolderGit2 class="h-4 w-4 text-indigo-300" />GitLab repository</h2></div>
      <div class="space-y-4 p-4">
        <div><label class="label" for="r-url">Address of the project</label><input id="r-url" v-model="f.repository.url" class="input font-mono" placeholder="https://gitlab.com/group/project" /></div>
        <div>
          <label class="label" for="r-token">Access token</label>
          <input id="r-token" v-model="tokens.repository" type="password" autocomplete="new-password" class="input font-mono" :placeholder="saved.repository_token ? 'Saved. Leave empty to keep it' : 'glpat-…'" />
          <p class="mt-1.5 text-xs text-ink-400">Role Reporter, scopes <code>read_api</code>, <code>read_repository</code> and <code>read_registry</code>. The hub only reads; it stores the token encrypted and never shows it again. <a v-if="tokenPage" :href="tokenPage" target="_blank" rel="noopener noreferrer" class="link inline-flex items-center gap-1">Create one in GitLab<ExternalLink class="h-3 w-3" /></a></p>
        </div>
        <div><label class="label" for="r-config">Chiperka configuration file</label><input id="r-config" v-model="f.repository.config_path" class="input font-mono" placeholder=".chiperka/chiperka.yaml" /></div>
        <div v-if="check && icons[check.repository.status]" class="flex items-start gap-2 text-sm" :class="icons[check.repository.status][1]" role="status"><component :is="icons[check.repository.status][0]" class="mt-0.5 h-4 w-4 shrink-0" />{{ check.repository.text }}</div>
        <div v-else-if="busy" class="text-sm text-ink-400">Checking…</div>
      </div>
    </section>

    <section class="card">
      <div class="card-header"><h2 class="card-title flex items-center gap-2"><Container class="h-4 w-4 text-sky-300" />Container registry</h2></div>
      <div class="space-y-4 p-4">
        <p class="text-sm text-ink-400">Workers use this login to pull images for runs started here and for re-runs. Runs from CI bring their own.</p>
        <div>
          <label class="label" for="g-host">Registry</label>
          <div class="flex gap-2"><input id="g-host" v-model="f.registry.host" class="input font-mono" placeholder="registry.gitlab.com" /><button v-if="gitlabRegistry && f.registry.host !== gitlabRegistry" type="button" class="btn shrink-0" @click="f.registry.host = gitlabRegistry; f.registry.same_token = true">Use GitLab's</button></div>
        </div>
        <template v-if="f.registry.host">
          <label class="flex items-center gap-2 text-sm text-ink-200"><input v-model="f.registry.same_token" type="checkbox" class="h-4 w-4 accent-indigo-500" />Log in with the repository's token</label>
          <div v-if="!f.registry.same_token" class="grid gap-4 sm:grid-cols-2">
            <div><label class="label" for="g-user">User name</label><input id="g-user" v-model="f.registry.username" autocomplete="off" class="input font-mono" /></div>
            <div><label class="label" for="g-token">Token</label><input id="g-token" v-model="tokens.registry" type="password" autocomplete="new-password" class="input font-mono" :placeholder="saved.registry_token ? 'Saved. Leave empty to keep it' : ''" /></div>
          </div>
        </template>
        <div v-if="check && icons[check.registry.status]" class="flex items-start gap-2 text-sm" :class="icons[check.registry.status][1]" role="status"><component :is="icons[check.registry.status][0]" class="mt-0.5 h-4 w-4 shrink-0" />{{ check.registry.text }}</div>
      </div>
    </section>

    <section v-if="variables.length" class="card">
      <div class="card-header"><h2 class="card-title flex items-center gap-2"><Variable class="h-4 w-4 text-amber-300" />Test variables</h2><button v-if="fillable.length" type="button" class="btn btn-sm" @click="fill"><Wand2 class="h-3.5 w-3.5" />Fill in from the last CI run</button></div>
      <div class="space-y-4 p-4">
        <p class="text-sm text-ink-400">CI sets these for its runs. For runs started here, <code class="text-ink-200">{commit}</code> becomes the tested commit and <code class="text-ink-200">{branch}</code> the branch as GitLab writes it in image names.</p>
        <div v-for="v in variables" :key="v.name">
          <label class="label" :for="v.name"><span class="font-mono text-ink-200">{{ v.name }}</span><span v-if="v.services?.length" class="ml-2 text-ink-400">image of {{ v.services.join(', ') }}</span></label>
          <input :id="v.name" v-model="f.variables[v.name]" class="input font-mono text-xs" :placeholder="v.found || 'registry.gitlab.com/group/project/{branch}:{commit}-app'" />
        </div>
      </div>
    </section>

    <div class="flex items-center justify-between pt-2">
      <button type="button" class="btn btn-ghost text-red-300" @click="removing = true"><Trash2 class="h-4 w-4" />Delete project</button>
      <button class="btn btn-primary" :disabled="!!busy && busy !== 'check'">{{ busy === 'save' ? 'Saving…' : 'Save and check' }}</button>
    </div>
  </form>
  <Modal v-if="removing" title="Delete project" @close="removing = false">
    <p class="text-sm text-ink-300">Delete <b>{{ saved.name }}</b> with its connections and saved tokens? Its runs are kept but no longer grouped. This cannot be undone.</p>
    <template #footer><button class="btn" @click="removing = false">Cancel</button><button class="btn btn-danger" @click="remove">Delete project</button></template>
  </Modal>
</template>
