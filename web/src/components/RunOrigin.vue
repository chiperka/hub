<script setup>
import { computed } from 'vue'
import { GitBranch, GitCommitHorizontal, GitPullRequest, Workflow } from 'lucide-vue-next'
import { gitlabLinks } from '../lib/gitlab'

// Without `links` it is plain text, for rows that are links themselves.
const props = defineProps({ origin: Object, links: { type: Boolean, default: true }, title: Boolean })
const to = computed(() => gitlabLinks(props.origin))
const parts = computed(() => {
  const o = props.origin || {}
  return [
    o.branch && { icon: GitBranch, text: o.branch, href: to.value.branch, label: o.guessed ? 'Branch, read from the image name' : 'Branch' },
    o.commit && { icon: GitCommitHorizontal, text: o.commit.slice(0, 8), href: to.value.commit, label: o.commit_title || 'Commit', mono: true },
    o.merge_request && { icon: GitPullRequest, text: `!${o.merge_request}`, href: to.value.mergeRequest, label: 'Merge request' },
    props.links && (o.job_url || o.pipeline_url) && { icon: Workflow, text: 'CI job', href: o.job_url || o.pipeline_url, label: 'The CI job that started the run' },
  ].filter(Boolean)
})
</script>

<template>
  <span v-if="parts.length" class="inline-flex min-w-0 max-w-full flex-wrap items-center gap-x-3 gap-y-1">
    <component
      :is="links && p.href ? 'a' : 'span'" v-for="p in parts" :key="p.label" :title="p.label"
      :href="links && p.href ? p.href : undefined" :target="links && p.href ? '_blank' : undefined" :rel="links && p.href ? 'noopener noreferrer' : undefined"
      class="inline-flex min-w-0 items-center gap-1" :class="links && p.href ? 'text-ink-200 hover:text-white hover:underline' : ''"
    ><component :is="p.icon" class="h-3.5 w-3.5 shrink-0 text-ink-400" /><span class="truncate" :class="p.mono && 'font-mono'">{{ p.text }}</span></component>
    <span v-if="title && origin.commit_title" class="truncate text-ink-300">{{ origin.commit_title }}</span>
  </span>
</template>
