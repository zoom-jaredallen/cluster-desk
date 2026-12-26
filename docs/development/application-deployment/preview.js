// Self-contained synthetic review. Nothing is persisted or sent to a cluster.
const main = document.querySelector('main')
const variants = {a:'A · Images', b:'B · Application form', c:'C · Templates'}
const fresh = () => ({
  page:'home', ns:'garden', name:'fieldnotes', replicas:'2', tag:'1.8', arch:'Automatic',
  claim:'garden-data', config:'garden-settings', port:'8080', revision:'2',
  updated:false, reused:false, failService:false, saved:false
})
let model = fresh()
let variant, original, saved
const icon = key => icons[key] || ''
const esc = v => String(v).replaceAll('&','&amp;').replaceAll('"','&quot;').replaceAll('<','&lt;').replaceAll('>','&gt;')
const button = (action,label,symbol='',primary=false) =>
  `<button type="button" data-act="${action}" class="${primary?'primary':''}">${icon(symbol)}${label}</button>`
const select = (key,label,values) =>
  `<label>${label}<select name="${key}" required>${values.map(v=>`<option value="${v}" ${v===model[key]?'selected':''}>${v||'Choose in '+model.ns}</option>`).join('')}</select></label>`
const input = (key,label,attrs) =>
  `<label>${label}<input name="${key}" value="${esc(model[key])}" ${attrs} required></label>`
const facts = rows => '<dl>'+rows.map(([k,v])=>`<div><dt>${k}</dt><dd>${esc(v)}</dd></div>`).join('')+'</dl>'
const note = (message,warn=false) =>
  `<div class="note ${warn?'warn':''}" role="status">${icon(warn?'CircleAlert':'Lock')}<div>${message}</div></div>`
const title = (heading,copy) => `<h1 tabindex="-1">${heading}</h1><p>${copy}</p>`
const status = msg => `<span class="status">${icon('CircleCheck')}${msg}</span>`
const intro = () => title('Deploy a private application','Compare three ways to deploy Fieldnotes. All changes stay in this tab and use sample data.')+
  `<div class="options">${[
    ['a','Layers','Images','Inspect tags and platform support before choosing a target.'],
    ['b','Boxes','Application form','Choose a namespace and configure the app in one form.'],
    ['c','Copy','Private templates','Compare revisions and bind the selected defaults to a new namespace.']
  ].map(([key,symbol,name,desc])=>`<a href="#${key}">${icon(symbol)}<h2>${key.toUpperCase()} · ${name}</h2><p>${desc}</p><span>Try this design →</span></a>`).join('')}</div>
  <section class="panel"><h2>Try the same task in each design</h2><ol>
  <li>Deploy two replicas of Fieldnotes 1.8 in <b>garden</b>. Keep the private Service and the two existing bindings.</li>
  <li>Apply the review. The sample tag moves. Compare the digests, review again and confirm the target.</li>
  <li>Verify HTTP access, save a private template and reuse it in <b>studio</b>. Choose a fresh claim and configuration.</li>
  </ol><a href="refined.html">Try the revised application form →</a><small>Reset restores the sample. Switching designs also resets your draft.</small></section>`
const tag = () => model.tag==='1.8' ? (model.updated?'sha256:6ec31b…418a':'sha256:85ab1d…301c') : 'sha256:114e9f…51d0'
const platforms = () => model.tag==='1.8'?'ARM64 and AMD64':'AMD64 only'
const evidence = () => `<aside class="panel"><h2>Image evidence</h2><small>Lab registry · checked just now</small>
  ${facts([['Image','team/fieldnotes:'+model.tag],['Digest',tag()],['Linux',platforms()],['Image support',model.tag==='1.8'?'4 of 4 workers':'1 of 4 workers']])}
  <details><summary>Node cache coverage</summary><p>Seen in one node cache. Other caches are unknown. A pull can still fail.</p></details></aside>`
function home(){
  if(variant==='a')return title('Images','Check Linux support before deployment.')+
    `<div class="split"><section class="panel"><h2>team/fieldnotes</h2><small>Lab registry · 2 tags</small>
    ${['1.8','1.7'].map(t=>`<div class="row"><div><h3>${t}</h3><small>${t==='1.8'?'Linux · ARM64 and AMD64':'Linux · AMD64 only'}</small></div>
      ${t===model.tag?status('Selected'):button('tag','Inspect '+t,'ScanEye')}</div>`).join('')}
    <div class="row"><div>Used by <b>notes-preview</b><small>Existing deployment in sandbox</small></div>
    </div></section>${evidence()}</div><div class="actions">${button('start','Configure new deployment','Plus',true)}</div>`
  if(variant==='b')return title('Applications','Start with a form to deploy a container to your cluster.')+
    `<section class="panel"><div class="bar">${select('ns','Namespace',['garden','studio'])}${button('start','Add with form','Plus',true)}</div>

    <div class="row"><div><h2>${model.ns==='garden'?'weather':'sketchbook'}</h2><small>Deployment · ${model.ns}</small></div>${status('1 of 1 replicas ready')}<span>Private</span></div></section>`
  return title('Private templates','Start from a version you trust. Each deployment needs its own storage and configuration.')+
    `<div class="split"><section class="panel"><div class="bar"><h2>Fieldnotes</h2>${select('revision','Revision',['2','1'])}</div>
    <p>Private notebook with shared storage and an HTTP readiness check.</p>
    ${facts([['Image','team/fieldnotes:'+model.tag],['Linux',platforms()],['Default replicas',model.replicas],['Mount','/data'],['Access','Private · port 8080']])}
    ${button('start','Use revision '+model.revision,'Copy',true)}</section>
    <aside class="panel"><h2>Revision 1 → 2</h2>${facts([['Image','1.7 → 1.8'],['Linux','Adds ARM64'],['Replicas','1 → 2']])}
    <p>Both revisions remain available. Existing apps keep their settings.</p></aside></div>`
}
function edit(){
  const m=model
  const dest=select('ns','Namespace',['garden','studio'])
  const name=input('name','Application name','maxlength="63" pattern="[a-z0-9]([a-z0-9\\-]*[a-z0-9])?"')
  const image=select('tag','Image tag · team/fieldnotes',['1.8','1.7']).replace('</label>','<small>Linux · '+platforms()+'</small></label>')
  const binding=select('claim','Existing claim · /data',['',m.ns+'-data'])+select('config','ConfigMap · settings.json',['',m.ns+'-settings'])
  const mismatch=m.tag==='1.7'&&m.arch==='ARM64'
  const scale=input('replicas','Replicas','type="number" min="1" max="4"')+select('arch','Architecture',['Automatic','ARM64','AMD64']).replace('<select',mismatch?'<select aria-invalid="true" aria-describedby="arch-error"':'<select').replace('</label>',mismatch?'<small id="arch-error" role="alert">Tag 1.7 needs AMD64. Change the tag or architecture.</small></label>':'</label>')
  const network=input('port','Private HTTP port','type="number" min="1" max="65535"')
  const sections=variant==='b'?
    [['Application',[dest,name,'<div><b>Registry</b><small>Lab registry · team/fieldnotes</small></div>',image]],['Configuration and storage',[binding]],['Resources and networking',[scale,network]]]:
    variant==='a'?[['Target',[dest,name,image]],['Placement',[scale]],['Configuration and storage',[binding,network]]]:
    [['Bind in '+m.ns,[dest,name,binding]],['Template defaults',[image,scale,network]]]
  return title(m.reused?'Reuse Fieldnotes':({a:'Deploy from image',b:'Add application',c:'Use Fieldnotes · revision '+m.revision})[variant],
    m.reused?'Choose new bindings. The template kept no claim or configuration names.':'Use an existing shared claim and configuration in the selected namespace.')+
    `<form><div class="split"><div>${sections.map(([label,fields])=>`<section class="panel"><h2>${label}</h2><div class="grid">${fields.join('')}</div></section>`).join('')}</div>
    <div>${evidence()}
    <section class="panel"><h2>Requested capacity</h2><small>Per replica · 250 mCPU and 256 MiB</small>
    <meter aria-label="CPU quota" min="0" max="2000" value="${Number(m.replicas)*250}"></meter><small id="cpu">${Number(m.replicas)*250} mCPU requested · 2,000 mCPU available</small>
    ${note('ClusterIP only. No external address will be created.')}</section></div></div>
    <div class="actions">${button('back','Back','ArrowLeft')}${button('cancel','Cancel')}<button class="primary" data-act="review" ${mismatch?'disabled':''}>Review deployment ${icon('ArrowRight')}</button></div></form>`
}
function review(stale){
  const m=model
  const choices={a:'Compare and review image',b:'Review updated application',c:'Review updated copy'}
  return title(stale?'Image tag changed':'Review deployment',stale?'Nothing was created. Your settings are still here.':'Create a Deployment first. Only add the private Service once the replicas are ready.')+
    (stale?note(`<b>team/fieldnotes:1.8</b> moved from <code>${tag()}</code> to <code>sha256:6ec31b…418a</code>. Both support ARM64 and AMD64. ${variant==='c'?'The original template stays pinned.':''}`,true):'')+
    `<div class="split"><section class="panel"><h2>${esc(m.ns+'/'+m.name)}</h2>
    ${facts([['Image','team/fieldnotes:'+m.tag],['Pinned digest',tag()],['Replicas',m.replicas+' · '+m.arch],['Configuration',m.config],['Claim',m.claim+' at /data'],['Service','ClusterIP · TCP '+m.port]])}
    <details><summary>Full sample digest</summary><code>${tag().replace('…','0'.repeat(54))}</code></details></section>
    <aside class="panel"><h2>Before creation</h2><div class="row">${status('Admission dry run passed')}</div>
    <div class="row">${status('Shared claim supports replicas')}</div>
    ${note('Readiness and HTTP access are checked after creation.')}
    <div class="row"><label><input style="display:inline;width:auto" type="checkbox" name="failService" ${m.failService?'checked':''}> Simulate denied Service creation</label></div></aside></div>
    <div class="actions">${button('back','Back','ArrowLeft')}${button('cancel','Cancel')}${stale?button('refresh',choices[variant],'RefreshCw',true):button('apply','Deploy to '+m.ns,'Check',true)}</div>`
}
function receipt(){
  const m=model,denied=m.page==='partial',done=m.page==='verified'
  return title(denied?'Private Service denied':done?'Private access verified':'Replicas ready',esc(m.ns+'/'+m.name)+' · '+tag())+
    `<section class="panel"><h2>Deployment receipt</h2>
    <div class="row"><div>Deployment</div>${status(m.replicas+' of '+m.replicas+' ready')}</div>
    <div class="row"><div>Service · ClusterIP</div>${denied?'Permission required':m.page==='retry'?'Not created':status(m.replicas+' ready endpoints')}</div>
    <div class="row"><div>HTTP · port ${esc(m.port)}</div>${done?status('HTTP 200 · private'):'Unchecked'}</div>
    ${denied?note('The Deployment is running. Restore permission and review only the missing Service. Existing data stays in place.',true):''}
    ${m.page==='retry'?note('The Deployment identity still matches. Create only the private Service on port '+esc(m.port)+'.'):''}
    <div class="actions">${button('home','Return to list')}${denied?button('retry','Review Service','RefreshCw',true):m.page==='retry'?button('retryBack','Back')+button('resume','Create Service only','Check',true):done?button('save','Save as private template','Copy',true):button('verify','Verify HTTP access','Globe',true)}</div></section>`
}
function render(focus=true){
  const m=model,active=!!variants[variant]
  document.querySelector('header').innerHTML=`<div class="brand">${icon('Boxes')}Cluster Desk</div>
  <nav aria-label="Compare designs">${Object.entries({'':'Compare',...variants}).map(([k,v])=>`<a href="#${k}" ${variant===k?'aria-current="page"':''}>${v}</a>`).join('')}</nav>
  <div class="right actions" style="margin:0 0 0 auto;padding:0">${button('theme',document.documentElement.classList.contains('vm-dark')?'Light':'Dark',document.documentElement.classList.contains('vm-dark')?'Sun':'Moon')}${button('reset','Reset','Undo2')}</div>`
  const content=()=> {
    switch(m.page){
      case 'home':return home()
      case 'edit':return edit()
      case 'review':case 'stale':return review(m.page==='stale')
      case 'saved':return title('Private template saved','Fieldnotes · personal copy · revision 1')+
        `<section class="panel"><h2>Reusable defaults</h2>${facts([['Image',tag()],['Replicas',m.replicas],['Port',m.port],['Mount','/data']])}
        ${note('Namespace, claim, configuration, credentials and operation history were removed.')}
        <div class="actions">${button('back','Back')}${button('reuse','Use in '+(m.ns==='garden'?'studio':'garden'),'ArrowRight',true)}</div></section>`
      default:return receipt()
    }
  }
  const index=['home','edit','review','stale'].includes(m.page)?({home:0,edit:1,review:2,stale:2})[m.page]:3
  main.innerHTML=active?`<div class="bar"><span class="sub">Sample cluster · No live changes</span>${m.page!=='home'?'<b>'+m.ns+'</b>':''}</div>`+content()+
    `<div class="steps">${[({a:'Image',b:'Applications',c:'Template'})[variant],'Configure','Review','Verify'].map((name,i)=>i===index?'<b>'+name+'</b>':name).join(icon('ChevronRight'))}</div>`:intro()
  if(focus){main.querySelector('h1').focus({preventScroll:true});scrollTo(0,0)}
}
function restart(){
  variant=location.hash.slice(1);model=fresh();original=saved=undefined;render()
}
window.addEventListener('hashchange',restart)
document.addEventListener('input',e=>{
  const el=e.target
  if(el.name==='replicas'){
    const cpu=el.valueAsNumber*250
    main.querySelector('meter').value=el.validity.valid?cpu:0
    main.querySelector('#cpu').textContent=el.validity.valid?cpu+' mCPU requested · 2,000 mCPU available':'Choose 1 to 4 replicas.'
  }
  if(el.name)model[el.name]=el.type==='checkbox'?el.checked:el.value
})
document.addEventListener('change',e=>{
  const {name}=e.target
  if(!['ns','tag','arch','revision'].includes(name))return
  if(name==='ns'){model.claim='';model.config=''}
  if(name==='revision'){model.tag=model.revision==='1'?'1.7':'1.8';model.replicas=model.revision}
  render(false);main.querySelector('[name="'+name+'"]').focus({preventScroll:true})
})
document.addEventListener('submit',e=>{e.preventDefault();model.page='review';render()})
document.addEventListener('click',e=>{
  const act=e.target.closest('button')?.dataset.act
  if(!act||act==='review')return
  const m=model
  switch(act){
    case 'theme':document.documentElement.classList.toggle('vm-dark');render(false);document.querySelector('[data-act=theme]').focus({preventScroll:true});return
    case 'cancel':case 'home':case 'reset':restart();return
    case 'tag':m.tag=m.tag==='1.8'?'1.7':'1.8';break
    case 'start':original={...m};m.page='edit';break
    case 'back':
      if(m.page==='edit')model={...(m.reused?saved:original)}
      else m.page=m.page==='saved'?'verified':'edit'
      break
    case 'apply':m.page=!m.updated&&m.tag==='1.8'?'stale':m.failService?'partial':'ready';break
    case 'refresh':m.updated=true;m.page='review';break
    case 'retryBack':m.page='partial';break
    case 'retry':m.page='retry';break
    case 'resume':m.failService=false;m.page='ready';break
    case 'verify':m.page='verified';break
    case 'save':m.page='saved';saved={...m};break
    case 'reuse':m.name='fieldnotes';m.ns=m.ns==='garden'?'studio':'garden';m.claim='';m.config='';m.reused=true;m.page='edit';break
  }
  render()
})
restart()
