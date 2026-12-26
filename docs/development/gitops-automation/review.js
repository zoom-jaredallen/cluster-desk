// Interactive study only. There is no API, storage, external link or background polling.
const view = location.pathname.split('/').pop().split('.')[0]
const names = {
  a: 'Deployment inspector',
  b: 'Source comparison',
  c: 'Delivery timeline',
}
const main = document.querySelector('main')
const header = document.querySelector('header')
const esc = (value) =>
  String(value)
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
const icon = (key) => icons[key].replace('<svg', '<svg aria-hidden="true"')
const button = (id, label, symbol, primary = false) =>
  `<button data-action="${id}" class="${primary ? 'primary' : ''}">${symbol ? icon(symbol) : ''}${label}</button>`
const row = (key, value) => `<div><dt>${key}</dt><dd>${value}</dd></div>`
const note = (text, kind = '') =>
  `<div role="${kind ? 'alert' : 'status'}" class="note ${kind}">${text}</div>`
const section = (heading, symbol, content) =>
  `<section class="surface"><h2>${icon(symbol)}${heading}</h2>${content}</section>`
const options = () =>
  Object.keys(names)
    .map(
      (k) =>
        `<a href="${k}.html" ${view === k ? 'aria-current="page"' : ''}>${k.toUpperCase()}</a>`,
    )
    .join('')
function controls() {
  const dark = document.documentElement.classList.contains('vm-dark')
  header.innerHTML = `<span class="brand">${icon('Boxes')}Cluster Desk</span><nav aria-label="Prototype"><a href="index.html" ${!names[view] ? 'aria-current="page"' : ''}>Compare</a>${options()}</nav>
  <div class="tools">${button('theme', dark ? 'Light' : 'Dark', dark ? 'Sun' : 'Moon')}${button('reset', 'Reset', 'Undo2')}</div>`
}
const examples = [
  'Start in Workloads. Check who controls replicas and change the image from the selected Deployment.',
  'Start in the Git source. Compare the intended image with the live Deployment and inspect the exact field change.',
  'Start with delivery status. Follow a change from review through reconciliation to healthy endpoints.',
]
function comparison() {
  return `<div class="title"><div><h1>GitOps and automation</h1><p>Compare the running and proposed images, then follow one change through delivery.</p></div><a class="btn" href="compare.html">Open revised comparison</a></div>
  <section class="surface"><h2>Original design studies</h2>
  <p>Update <b>garden/fieldnotes</b> to 1.8. Find the CPU target, explain why only six replicas fit and review the exact digest. Simulate a new commit on main, recover the draft and confirm that a merge alone leaves the rollout pending.</p>
  <p>Use <b>Next event</b> to play the simulated GitHub and Flux observations. Try a failed rollout or check the independent CPU policy for <b>garden/thumbnailer</b>. Reset clears the simulation.</p>
  <div class="comparison">${Object.entries(names)
    .map(
      ([k, label], i) =>
        `<article><h2>${k.toUpperCase()} · ${label}</h2><p>${examples[i]}</p><a class="btn" href="${k}.html">Open ${k.toUpperCase()} ${icon('ArrowRight')}</a></article>`,
    )
    .join('')}</div></section>`
}
const images = ['1.7', '1.8', '1.9']
const digest = (index) =>
  'sha256:' + ['47ca196f', 'b807af31', 'a774d015'][index].repeat(8)
const image = (index) => 'registry.example/garden/fieldnotes@' + digest(index)
const model = () => ({
  stage: 'home',
  head: '8fa31be',
  current: 0,
  target: 1,
  event: 0,
  failed: false,
  reverse: false,
  mode: 'git',
  policy: { min: 2, max: 8, cpu: 70 },
  saved: { min: 2, max: 8, cpu: 70 },
  editPolicy: false,
  error: '',
  notice: '',
})
let state = model()
function source(expanded = false) {
  return `<details ${expanded ? 'open' : ''}><summary>${icon('ChevronDown')}View source at ${state.event >= 3 ? commit() : state.head}</summary>
  <div class="source"><strong>example / garden-config · main</strong><code>apps/garden/kustomization.yaml</code>
  <b>apps/garden/fieldnotes.yaml</b><code>spec.template.spec.containers[web].image</code>
  <small>Flux tracks one plain Deployment. No image transforms.</small></div></details>`
}
function capacity(policy) {
  const max = Number(policy.max)
  return `<div><div class="row"><strong>3 running</strong><span class="end">${max} maximum</span></div>
    <div class="range" aria-hidden="true">${Array.from({ length: Math.min(max, 32) }, (_, i) => `<i class="${i < 3 ? 'running' : i >= 6 ? 'short' : ''}"></i>`).join('')}</div>
    <small>Estimated capacity · 6 total replicas. Eligible workers have 750m CPU free for 3 more Pods at 250m each.</small></div>
    ${max > 6 ? note(`Capacity falls short by ${max - 6}. Replicas above six may stay pending. The maximum stays at ${max}.`, 'warn') : ''}`
}
function owner() {
  return section(
    'Replica ownership',
    'Scale',
    `<div><strong>Horizontal Pod Autoscaler</strong>
    <p>Flux manages the policy. The autoscaler sets replicas. Manual scaling is locked.</p></div>
    <dl>${row('CPU use / target', '64% / 70%') + row('Replica range', '2 to 8') + row('Current / desired', '3 / 3')}</dl>
    ${capacity({ max: 8 })}<details><summary>${icon('ChevronDown')}Inspect scaling policy</summary>
    <p><code>apps/garden/fieldnotes-hpa.yaml</code></p><p>CPU measured 20 seconds ago. The last scale from 2 to 3 was 14 minutes ago.</p></details>
    ${button('scaling', 'Inspect independent policy', 'ChartNoAxesCombined')}`,
  )
}
function policy() {
  const p = state.policy
  const fields = [
    ['min', 'Minimum replicas'],
    ['max', 'Maximum replicas'],
    ['cpu', 'CPU target (%)'],
  ]
  return `<div class="title"><h1 tabindex="-1">Thumbnailer autoscaling</h1>${button('return', 'Back to fieldnotes', 'ArrowLeft')}</div>
  <div class="stripe"><strong>garden / thumbnailer</strong><span>Independent Deployment · CPU policy</span></div>
  <div class="grid">${section(
    state.editPolicy ? 'Review policy change' : 'CPU policy',
    'Scale',
    `
   ${state.notice ? note(state.notice) : ''}${state.error ? note(state.error, 'error') : ''}
   ${
     state.editPolicy
       ? `<dl>${fields.map(([k, label]) => row(label, state.saved[k] + ' to ' + p[k])).join('')}</dl>
     ${capacity(p)}<p>The autoscaler can adjust replicas within these bounds after the next metric sample.</p>`
       : `<div class="fields">${fields.map(([k, label]) => `<label>${label}<input type="number" min="1" step="1" name="${k}" value="${esc(p[k])}"></label>`).join('')}</div>
     <p>All containers declare CPU requests. Sample age 20 seconds.</p>`
   }
   <div class="actions">${button('return', 'Cancel')}${state.editPolicy ? button('policy-edit', 'Back', 'ArrowLeft') + button('policy-save', 'Apply policy', 'Check', true) : button('policy-review', 'Review policy', 'ArrowRight', true)}</div>`,
  )}
   ${section('Observed policy', 'Activity', `<dl>${row('Target', 'garden/thumbnailer') + row('CPU use / target', '64% / ' + state.saved.cpu + '%') + row('Minimum', state.saved.min) + row('Current / desired', '3 / 3')}</dl>${capacity(state.saved)}`)}
   </div>`
}
function change() {
  const s = state
  return `<div class="diff"><strong>fieldnotes.yaml · web.image</strong>
    <code class="old">${image(s.current)}</code><code class="new">${image(s.target)}</code></div>`
}
function picker() {
  return `<label>New image for web<select name="target">${images.map((v, i) => (i === state.current ? '' : `<option value="${i}" ${state.target === i ? 'selected' : ''}>Fieldnotes ${v} · ${digest(i).slice(7, 15)}</option>`)).join('')}</select></label>
   <small>ARM64 and AMD64 · Pinned by digest</small>`
}
const commit = () => (state.reverse ? 'a1f93d2' : '9cd15ae')
const ticket = () => (state.reverse ? '#43' : '#42')
function timeline() {
  const n = state.event,
    failed = state.failed
  const stages = [
    ['Draft created', 'PR ' + ticket(), 1],
    ['Required checks', '2 checks passed', 2],
    ['Approval and merge', 'Merged at ' + commit(), 3],
    ['Flux reconciliation', 'Applied ' + commit(), 4],
    ['Deployment rollout', '3 of 3 ready', 5],
    ['Service endpoints', '3 ready addresses', 6],
  ]
  return section(
    n ? 'Delivery status' : 'Next delivery',
    'Activity',
    `<ol class="timeline">${stages
      .map(([name, proof, step]) => {
        const bad = failed && step === 5,
          ok = n >= step && !bad
        const pending =
          step === 1 ? 'No proposal' : n === step - 1 ? 'Waiting' : 'Pending'
        return `<li><span class="${ok ? 'good' : bad ? 'wait' : ''}">${icon(ok ? 'CircleCheck' : bad ? 'CircleAlert' : 'Clock3')}</span><strong>${name}</strong>
     <small class="${ok ? 'good' : bad ? 'wait' : ''}">${ok ? proof : bad ? '1 of 3 ready' : pending}</small></li>`
      })
      .join('')}</ol>`,
  )
}
function tracker() {
  const n = state.event
  const labels = [
    '',
    'Draft created',
    'Checks passed',
    'Merged in GitHub',
    'Flux applied the commit',
    'Deployment ready',
    'Rollout verified',
  ]
  const hints = [
    '',
    'A reviewer must approve the change in GitHub. Existing Pods still use the previous image.',
    'The author marked the draft ready for review. GitHub approval and merge remain pending.',
    `Flux has yet to apply commit ${commit()}.`,
    'Check the actual replica count and Service endpoints.',
    'Ready Pods alone do not prove the Service has ready endpoints.',
    `Flux applied commit ${commit()}. All three Pods and Service endpoints are ready.`,
  ]
  return section(
    state.failed ? 'Rollout blocked' : labels[n],
    state.failed ? 'CircleAlert' : n === 6 ? 'CircleCheck' : 'Clock3',
    `
    <strong>Pull request ${ticket()} · Fieldnotes ${images[state.target]}</strong>
    ${state.failed ? note('Two Pods failed readiness. The merge is complete, but service recovery remains unverified.', 'error') : `<p>${hints[n]}</p>`}
    ${source()}
    <div class="actions">${button('deployment', 'View deployment', 'Boxes')}
    ${state.failed || n === 6 ? (state.reverse ? button('reset', 'Restart study', 'Undo2', true) : button('reverse', 'Review reverse proposal', 'Undo2', true)) : button('advance', 'Next event', 'ArrowRight', true)}</div>
    ${n === 4 && !state.failed ? button('fail', 'Simulate failed rollout', 'CircleAlert') : ''}
    <small>Offline events simulate an independent GitHub reviewer and Flux. Cluster Desk cannot approve or merge.</small>`,
  )
}

function deployment() {
  const current = state.event >= 4 ? state.target : state.current
  return section(
    'Live Deployment',
    'Boxes',
    `<dl>${
      row('Namespace', 'garden') +
      row('Container', 'web') +
      row('Image', 'Fieldnotes ' + images[current]) +
      row(
        'Ready replicas',
        state.failed ? '1 of 3' : state.event === 4 ? 'Checking' : '3 of 3',
      ) +
      row('Managed by', 'Flux · garden-apps')
    }</dl>${view === 'b' && state.stage !== 'detail' ? '' : source()}
    ${state.stage === 'detail' ? button('track', 'Back to delivery', 'ArrowLeft') : ''}`,
  )
}
function proposal() {
  const s = state
  if (s.stage === 'track') return tracker()
  if (s.stage === 'detail') return deployment()
  const stale = s.stage === 'stale',
    review = s.stage === 'review' || stale
  const start = s.stage === 'home'
  if (start && view === 'a')
    return section(
      'Deployment image',
      'Box',
      `<div><h3>Fieldnotes 1.7 · web</h3><code>${image(s.current)}</code></div>
    <p>Flux restores this Deployment from Git. Propose an image change in the source repository.</p>
    ${source()}<div class="actions"><span class="status good">${icon('CircleCheck')}3 of 3 ready</span>${button('edit', 'Propose change in Git', 'Pencil', true)}</div>`,
    )
  if (start && view === 'c')
    return section(
      'Last rollout verified',
      'CircleCheck',
      `<p>Flux applied ${s.head}. All three fieldnotes Pods have ready endpoints. Start a new change to follow its progress here.</p>
    <dl>${row('Deployment', 'garden/fieldnotes') + row('Container', 'web') + row('Current image', 'Fieldnotes 1.7')}</dl>
    ${button('edit', 'Start image change', 'Plus', true)}`,
    )
  const help = {
    a: 'Refresh the Deployment and source before reviewing again.',
    b: 'Compare the file at the new commit and confirm the single field again.',
    c: 'Repeat source verification. The selected digest is preserved.',
  }
  const recover = {
    a: 'Refresh source',
    b: 'Compare latest file',
    c: 'Repeat source check',
  }
  return section(
    stale
      ? 'Source changed'
      : review
        ? s.reverse
          ? 'Reverse image change'
          : 'Review image change'
        : view === 'b'
          ? 'fieldnotes.yaml'
          : 'Change container image',
    'FileText',
    `
    ${s.notice ? note(s.notice) : ''}
    ${stale ? note(`The branch moved from ${s.head} to 7ac26d9. No draft was created. ${help[view]}`, 'warn') : ''}
    <p><strong>garden/fieldnotes · web</strong> · main at <code>${s.head}</code></p>
    ${review ? '' : picker()}
    ${view === 'b' || review ? change() : `<p>Current image · Fieldnotes ${images[s.current]}</p>`}
    ${view === 'b' ? '' : source()}
    <p>Only the image digest changes. GitHub approval is required. The autoscaler retains control of replicas.</p>
    <div class="actions">${button('cancel', 'Cancel')}
    ${review || view !== 'b' ? button('back', 'Back', 'ArrowLeft') : ''}
    ${stale ? button('refresh', recover[view], 'RefreshCw', true) : review ? button('create', 'Create draft PR', 'ArrowRight', true) : button('review', 'Review diff', 'ArrowRight', true)}</div>
    ${review && !stale && s.head !== '7ac26d9' ? button('stale', 'Simulate new commit on main', 'History') : ''}`,
  )
}
function render(focus = true) {
  controls()
  const s = state
  if (!names[view]) main.innerHTML = comparison()
  else if (s.mode === 'scaling') main.innerHTML = policy()
  else {
    const tracking = s.stage === 'track'
    const title = {
      a: 'Fieldnotes',
      b: 'Review Git source',
      c: 'Fieldnotes delivery',
    }
    const subtitle = {
      a: 'Workloads · garden / fieldnotes',
      b: 'GitOps · example / garden-config',
      c: 'Activity · garden / fieldnotes',
    }
    const stripe = {
      a: 'Deployment · web',
      b: 'apps/garden/fieldnotes.yaml',
      c: 'Flux Kustomization · garden-apps',
    }
    const heading = `<div class="title"><div><h1 tabindex="-1">${title[view]}</h1><p>${subtitle[view]}</p></div>
    <span class="status">${icon('Lock')}Autoscaler controls replicas</span></div>
    <div class="stripe"><strong>${stripe[view]}</strong><span>${icon('FolderOpen')}main · ${s.event >= 3 ? commit() : s.head}</span></div>`
    const primary = proposal()
    const scale = owner()
    const left =
      view === 'b'
        ? section(
            'Source file',
            'Folders',
            source(true) +
              `<p>Deployment · garden/fieldnotes</p><small>Flux · garden-apps</small>`,
          )
        : timeline()
    const secondary = tracking ? timeline() : scale
    const panel =
      view === 'a' || tracking || s.stage === 'detail'
        ? primary + secondary
        : view === 'b'
          ? `<div class="stack">${primary}${deployment()}</div><div class="stack">${left}${scale}</div>`
          : `${left}<div class="stack">${primary}${scale}</div>`
    main.innerHTML =
      heading +
      `<div class="grid ${tracking || s.stage === 'detail' ? 'a' : view}">${panel}</div>`
  }
  if (focus) {
    const heading = main.querySelector('h1')
    heading.tabIndex = -1
    heading.focus({ preventScroll: true })
    window.scrollTo(0, 0)
  }
}
document.addEventListener('change', (event) => {
  if (event.target.name === 'target') {
    state.target = Number(event.target.value)
    if (view === 'b') main.querySelector('.diff').outerHTML = change()
  }
})
document.addEventListener('click', (event) => {
  const action = event.target.closest('button')?.dataset.action
  if (!action) return
  const s = state
  s.notice = ''
  s.error = ''
  switch (action) {
    case 'theme':
      document.documentElement.classList.toggle('vm-dark')
      controls()
      header.querySelector('[data-action=theme]').focus()
      return
    case 'cancel':
      state = {
        ...(s.beforeReverse || model()),
        saved: s.saved,
        head: s.beforeReverse?.head || s.head,
      }
      if (!s.reverse && s.stage === 'stale') state.head = '7ac26d9'
      break
    case 'reset':
      state = model()
      break
    case 'edit':
      s.stage = 'edit'
      break
    case 'review':
      s.stage = 'review'
      break
    case 'stale':
      s.stage = 'stale'
      break
    case 'refresh':
      s.head = '7ac26d9'
      s.stage = 'edit'
      s.notice =
        'Source refreshed. The owner and current image still match. Review the proposed digest again.'
      break
    case 'back':
      if (s.stage === 'stale') {
        s.head = '7ac26d9'
        s.notice =
          'Refreshed the source while returning to the draft. Review the digest again.'
      }
      if (s.reverse && s.stage === 'edit')
        state = { ...s.beforeReverse, saved: s.saved }
      else s.stage = s.stage === 'edit' ? 'home' : 'edit'
      break
    case 'create':
      s.event = 1
      s.stage = 'track'
      break
    case 'advance':
      s.event++
      break
    case 'fail':
      s.failed = true
      break
    case 'track':
      s.stage = 'track'
      break
    case 'deployment':
      s.stage = 'detail'
      break
    case 'reverse':
      s.beforeReverse = { ...s }
      s.head = '9cd15ae'
      ;[s.current, s.target] = [s.target, s.current]
      s.stage = 'review'
      s.reverse = true
      s.event = 0
      s.failed = false
      s.notice =
        'Fresh comparison with the merged source. Reverting also needs approval.'
      break
    case 'scaling':
      s.mode = 'scaling'
      s.policy = { ...s.saved }
      s.editPolicy = false
      break
    case 'return':
      s.mode = 'git'
      break
    case 'policy-edit':
      s.editPolicy = false
      break
    case 'policy-review':
      s.policy = Object.fromEntries(
        [...main.querySelectorAll('input')].map((i) => [i.name, i.value]),
      )
      if (
        Object.values(s.policy).some(
          (n) => !Number.isSafeInteger(+n) || +n < 1,
        ) ||
        +s.policy.min > +s.policy.max
      )
        s.error =
          'Use positive whole numbers. Minimum replicas cannot exceed maximum replicas.'
      else {
        for (const key of Object.keys(s.policy))
          s.policy[key] = Number(s.policy[key])
        s.editPolicy = true
      }
      break
    case 'policy-save':
      s.saved = { ...s.policy }
      s.editPolicy = false
      s.notice =
        'Policy updated in the simulation. Replica changes depend on controller observations.'
      break
  }
  render()
})
render(false)
