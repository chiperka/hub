const path = (p) => p.split('/').map(encodeURIComponent).join('/')

/** Links into GitLab for the commit a run tests. A branch guessed from image names is only its slug, so it has none. */
export function gitlabLinks(origin) {
  const repo = origin?.repository_url
  if (!repo) return {}
  return {
    branch: origin.branch && !origin.guessed ? `${repo}/-/tree/${path(origin.branch)}` : '',
    commit: origin.commit ? `${repo}/-/commit/${origin.commit}` : '',
    mergeRequest: origin.merge_request ? `${repo}/-/merge_requests/${encodeURIComponent(origin.merge_request)}` : '',
    file: (name) => (origin.commit && name ? `${repo}/-/blob/${origin.commit}/${path(name)}` : ''),
  }
}
