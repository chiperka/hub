/** Steps people recognise, with what the worker calls them kept as `name`. */
export function describeStep(step, view) {
  const cli = view.cli.find((c) => c.step === step.name)
  const http = view.http.find((h) => h.step === step.name)
  const params = step.params || {}
  const data = step.data || {}
  const out = { ...step, http, service: cli?.service || params.service, command: cli?.command || params.command, stdout: cli?.stdout ?? data.stdout, stderr: cli?.stderr ?? data.stderr, exit: cli?.exit_code ?? data.exit_code, cwd: cli?.working_dir || params.working_dir }
  if (http) out.title = `${http.method || 'GET'} ${http.url.replace(/^[a-z]+:\/\/[^/]+/i, '')}`
  else if (out.command) out.title = shortCommand(out.command)
  else if (step.instruction === 'diff') out.title = `Compare ${params.source} with ${params.target}`
  else out.title = { download_files: 'Download snapshots', start_services: 'Start services', extract_artifacts: 'Collect artifacts', collect_logs: 'Collect service logs', assert: 'Check assertions', upload_files: 'Upload changed snapshots', cleanup: 'Remove containers' }[step.name] || step.name
  return out
}

/** "sh -c '…'" and "php bin/console" say nothing about what a step does. */
export function shortCommand(cmd) {
  const inner = /^(?:ba)?sh -e?c (['"])([\s\S]*)\1$/.exec(cmd.trim())
  return (inner ? inner[2] : cmd).trim().replace(/^php (-d \S+ )*bin\/console /, '').replace(/\s+/g, ' ')
}

export const phaseOf = (name) => (/^(setup_|hook_before_)/.test(name) ? 'setup' : name === 'execute' ? 'execute' : /^(teardown_|hook_after_)/.test(name) ? 'teardown' : 'internal')

/** The most likely reason of a failure, in one sentence, with the view that shows it. */
export function causeOf(view, steps) {
  const t = view.test
  if (t.status !== 'failed' && t.status !== 'error') return null
  const broken = steps.find((s) => s.status === 'failed' && s.name !== 'assert')
  if (broken) {
    const phase = phaseOf(broken.name)
    return { title: `The step “${broken.title}” failed`, text: broken.error || t.error_message, view: phase === 'internal' ? 'timeline' : phase, step: broken.name }
  }
  const failed = view.assertions.filter((a) => !a.passed)
  if (!failed.length) return { title: t.status === 'error' ? 'The test did not finish' : 'The test failed', text: t.error_message, view: 'logs' }

  const res = view.http.find((h) => h.step === 'execute')
  const more = failed.length > 1 ? ` ${failed.length} assertions failed.` : ''
  if (res?.status_code && !res.response_size && !Object.keys(res.response_headers || {}).length) {
    return { title: 'The worker lost the response', text: `The service answered ${res.status_code}, but its headers and body were not stored, so the assertions had nothing to check. This is a fault of the worker, not of the tested application.`, view: 'execute' }
  }
  const status = failed.find((a) => a.type === 'response.statusCode')
  if (status) return { title: `The response has status ${res?.status_code || status.actual} instead of ${status.expected}`, text: messageOf(res) || more.trim(), view: 'execute' }
  if (failed.some((a) => /as JSON/.test(a.message))) {
    return { title: res?.response_size ? 'The response is not valid JSON' : 'The response body is empty', text: `The test expected JSON.${more}`, view: 'execute' }
  }
  const snapshots = failed.filter((a) => a.snapshot)
  if (snapshots.length === failed.length) return { title: snapshots.length > 1 ? `${snapshots.length} snapshots differ` : `The ${label(snapshots[0])} differs from its snapshot`, text: '', view: 'assertions' }
  return { title: failed[0].message, text: more.trim(), view: 'assertions' }
}

const label = (a) => ({ response: 'response', stdout: 'standard output', stderr: 'error output' }[a.snapshot_of] || `file ${a.artifact}`)

function messageOf(res) {
  try {
    const b = JSON.parse(res.response_body)
    const m = b.message || b.detail || b.error
    return typeof m === 'string' ? m : ''
  } catch { return '' }
}
