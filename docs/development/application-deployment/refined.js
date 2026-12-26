// Offline interaction study. Every check and response is simulated.
const root = document.querySelector('main')
const topbar = document.querySelector('header')
const notebook = `<svg class="mark" aria-hidden="true" viewBox="0 0 58 62" fill="none">
  <rect x="5" y="4" width="49" height="56" rx="7" fill="#145c56"/>
  <rect x="9" y="48" width="43" height="10" rx="4" fill="#fff8e5"/>
  <path d="M11 55h39" stroke="#c9bfa6"/>
  <rect x="5" y="1" width="49" height="53" rx="6" fill="#198274"/>
  <path d="M12 1v53" stroke="#145c56" stroke-width="2"/>
  <path d="M42 52v10l4-3 4 3V52" fill="#e7ae42"/>
  <g stroke="#f6eed1" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
    <path d="M21 40 40 17M30 30Q30 14 46 12Q47 27 30 30ZM27 33Q16 29 19 19Q29 20 27 33ZM26 34Q36 30 41 37Q34 44 26 34Z"/>
  </g>
</svg>`
const init = () => ({ns:'garden', tag:'1.8', replicas:'2', arch:'Automatic', port:'8080',
  claim:'garden-data', config:'garden-settings', deny:false, advanced:false, bindings:false})
let draft = init(), installed = [], stage = 'edit', moved = false, updated = false
let template, fromTemplate = false
const el = key => icons[key]
const escapeText = value => String(value).replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('"','&quot;')
const btn = (key,label,icon,primary=false) =>
  `<button type="button" data-action="${key}" class="${primary?'primary':''}">${el(icon)||''}${label}</button>`
function controls(back,label,next,go,icon='ArrowRight'){
  return `<div class="actions">${btn(back,label)}${btn(next,go,icon,true)}</div>`
}
const select = (field,label,choices) =>
  `<label>${label}<select required name="${field}">${choices.map(value=>
     `<option value="${value}" ${draft[field]===value?'selected':''}>${value||'Choose in '+draft.ns}</option>`).join('')}</select></label>`
const number = (field,label,max) =>
  `<label>${label}<input type="number" required name="${field}" min="1" max="${max}" value="${escapeText(draft[field])}"></label>`
const facts = items => '<dl>'+items.map(([key,value])=>`<div><dt>${key}</dt><dd>${escapeText(value)}</dd></div>`).join('')+'</dl>'
const heading = (text,sub) => `<div class="identity">${notebook}<div><h1 tabindex="-1">${text}</h1><p>${sub}</p></div></div>`
const row = (icon,title,summary) =>
  `<summary class="setting">${el(icon)}<span>${title}<small>${summary}</small></span>${el('ChevronRight')}</summary>`
const fingerprint = () => draft.tag==='1.7'?'114e9f…51d0':updated?'6ec31b…418a':'85ab1d…301c'
const image = () => 'team/fieldnotes:'+draft.tag
const copies = () => draft.replicas+(draft.replicas==='1'?' replica':' replicas')
const destination = () => 'Fieldnotes in '+draft.ns
function edit(){
  const d=draft
  const conflict=d.tag==='1.7'&&d.arch==='ARM64'
  const exists=installed.some(x=>x.ns===d.ns)
  return heading('Deploy Fieldnotes',fromTemplate?'From your private template · Choose fresh bindings.':'Private notebook · Accessible inside your cluster')
    +`<form class="sheet">
    <div class="grid">
      ${select('ns','Namespace',['garden','studio'])}
      ${select('tag','Image · Lab registry',['1.8','1.7']).replace('>1.8<','>team/fieldnotes:1.8<').replace('>1.7<','>team/fieldnotes:1.7<')}
    </div>
    ${exists?'<div id="blocked" role="alert">Fieldnotes already exists here. Choose the other namespace.</div>':''}
    <div>
      <h2>${conflict?'Change the image or architecture':d.tag==='1.8'?'Supports ARM64 and AMD64':'Supports AMD64 only'}</h2>
      ${conflict?'<small id="blocked" role="alert">Version 1.7 cannot run on ARM64. Choose 1.8 or change placement below.</small>':
        '<div class="check">'+el('CircleCheck')+'<span>'+ (d.tag==='1.7'||d.arch==='AMD64'?'1 worker matches':d.arch==='ARM64'?'3 workers match':'4 workers match')+' the architecture. Placement still depends on capacity.</span></div>'}
    </div>
    <details data-section="bindings" ${d.bindings||!d.claim||!d.config?'open':''}>
      ${row('Database','Storage and configuration',d.claim&&d.config?d.claim+' at /data · '+d.config:'Choose both resources in '+d.ns)}
      <div class="grid">${select('claim','Shared claim · /data',['',d.ns+'-data'])}${select('config','ConfigMap · settings.json',['',d.ns+'-settings'])}</div>
    </details>
    <details data-section="advanced" ${d.advanced||conflict?'open':''}>
      ${row('SlidersHorizontal','Runtime settings',escapeText(copies())+' · '+d.arch+' · Private port '+escapeText(d.port))}
      <div class="grid">${number('replicas','Replicas',4)}${select('arch','Architecture',['Automatic','ARM64','AMD64'])}${number('port','HTTP port',65535)}</div>
      <small>Each replica requests 250 mCPU and 256 MiB. No public address will be created.</small>
    </details>
    <div class="actions">${btn('cancel','Cancel')}<button type="submit" class="primary" data-action="review" ${conflict||exists?'disabled':''}>Review deployment ${el('ArrowRight')}</button></div>
    </form><div class="scenario"><label><input name="deny" type="checkbox" ${d.deny?'checked':''}> Test a Service permission failure</label></div>`
}
function review(){
  const d=draft
  if(stage==='stale')return heading('The image changed','Nothing was created. Your settings are intact.')+
    `<section class="sheet"><div class="warn"><h2>${image()} now points to a different build.</h2><p>Both builds support ARM64 and AMD64. The contents may differ.</p></div>
    ${facts([['Reviewed digest','sha256:85ab1d…301c'],['New digest','sha256:6ec31b…418a'],['Unchanged',destination()+' · '+copies()+' · private']])}
    ${controls('back','Edit settings','accept','Review new build')}</section>`
  return heading('Deploy '+destination()+'?',copies()+' · Private access only')+
    `<section class="sheet"><div><h2>${image()}</h2><small>${updated?'Updated build · ':''}sha256:${fingerprint()} · ${d.arch} placement</small>
    <div class="check">${el('CircleCheck')}Admission and shared storage checks passed</div></div>
    ${facts([['Create','1 Deployment and 1 private Service'],['Use existing data',d.claim+' at /data'],['Read configuration',d.config+' · settings.json'],['Request',250*d.replicas+' mCPU and '+256*d.replicas+' MiB'],['Access','Inside the cluster on port '+d.port]])}
    ${controls('back','Edit settings','deploy','Deploy to '+d.ns,'Check')}</section>`
}
function receipt(){
  const d=draft
  const denied=stage==='partial'||stage==='retry'
  const verified=stage==='verified'
  const title=denied?'Fieldnotes is running privately without a Service':verified?'Fieldnotes responded in '+d.ns:'Fieldnotes is running in '+d.ns
  const message=denied?'The app and its data are intact. Service creation was denied.':verified?'Private HTTP check passed from inside the sample cluster.':'Ready endpoints are available. HTTP access is still unchecked.'
  return heading(title,message)+`<section class="sheet">
  ${verified?'<div class="evidence"><h2>HTTP 200 · Fieldnotes</h2><p>GET http://fieldnotes.'+d.ns+'.svc:'+d.port+'/</p></div>':''}
  ${facts([['Application',destination()],['Deployment',copies()+' ready'],['Private Service',denied?'Not created':d.replicas+' ready endpoints'],['Storage',d.claim+' at /data']])}
  ${denied?'<p>'+(stage==='retry'?'Permission restored in this example. The Deployment identity still matches. Only the missing Service will be created.':'Restore permission, then check the existing Deployment before retrying.')+'</p>':''}
  ${stage==='retry'?controls('partial','Back','resume','Create Service only','Check'):denied?controls('list','Applications','retry','Review Service'):verified?controls('save','Save as template','list','View applications','Boxes'):controls('list','Applications','verify','Check private access','Globe')}
  </section>`
}
function overview(){
  return '<h1 tabindex="-1">Applications</h1><section class="sheet">'+
    installed.map((x,i)=>`<div class="line"><div><b>Fieldnotes</b><small>${x.ns} · ${x.replicas} replicas · Private</small></div>
    ${btn('open-'+i,x.stage==='verified'?'HTTP 200':x.stage==='ready'?'Check access':'Resume','ArrowRight')}</div>`).join('')+
    '<div class="line"><div>Weather<small>garden · 1 replica · Private</small></div><span class="status">Ready</span></div>'+
    `<div class="actions">${template?btn('saved','Use template','Copy'):''}${btn('new','Deploy application','Plus',true)}</div></section>`
}
function saveView(){
  const t=template
  return heading('Fieldnotes template saved','Only reusable settings were saved.')+
    `<section class="sheet">${facts([['Image','team/fieldnotes:'+t.tag+' · '+t.digest],['Runtime',t.replicas+' replicas · '+t.arch],['Access','Private · '+t.port],['Choose again','Namespace, claim and configuration']])}
    ${controls('list','Applications','reuse','Use in '+t.next)}</section>`
}
function render(focus=true){
  const dark=document.documentElement.classList.contains('vm-dark')
  topbar.innerHTML=`<div class="brand">${el('Boxes')}Cluster Desk</div><div class="right line">${btn('theme',dark?'Light':'Dark',dark?'Sun':'Moon')}${btn('reset','Reset','Undo2')}</div>`
  root.innerHTML='<div class="crumb"><a href="index.html#b">'+el('ArrowLeft')+' Original B</a><span>Prototype · Sample data</span></div>'+
    (stage==='list'?overview():stage==='edit'?edit():stage==='saved'?saveView():['review','stale'].includes(stage)?review():receipt())
  if(focus){root.querySelector('h1').focus({preventScroll:true});scrollTo(0,0)}
}
function record(){
  installed=installed.filter(x=>x.ns!==draft.ns)
  installed.push({...draft,stage,updated})
}
document.addEventListener('input',e=>{
  const {name,value,checked}=e.target
  if(name)draft[name]=name==='deny'?checked:value
  if(name==='replicas'||name==='port')root.querySelector('[data-section="advanced"] small').textContent=copies()+' · '+draft.arch+' · Private port '+draft.port
})
document.addEventListener('change',e=>{
  const key=e.target.name
  if(!['ns','tag','arch','claim','config'].includes(key))return
  if(key==='ns'){draft.claim='';draft.config='';draft.bindings=true}
  if(key==='tag')updated=moved
  for(const detail of root.querySelectorAll('details'))draft[detail.dataset.section]=detail.open
  render(false)
  root.querySelector('[name="'+key+'"]').focus({preventScroll:true})
})
document.addEventListener('submit',e=>{e.preventDefault();stage='review';render()})
document.addEventListener('click',e=>{
  const action=e.target.closest('button')?.dataset.action
  if(!action||action==='review')return
  switch(action){
    case 'theme':
      document.documentElement.classList.toggle('vm-dark')
      render(false);topbar.querySelector('[data-action=theme]').focus();return
    case 'reset':installed=[];template=undefined;moved=false
    // fall through
    case 'new':draft=init();updated=moved;fromTemplate=false;stage='edit';break
    case 'cancel':case 'list':stage='list';break
    case 'back':stage='edit';break
    case 'deploy':
      if(draft.tag==='1.8'&&!updated){stage='stale';moved=true;break}
      stage=draft.deny?'partial':'ready';record();break
    case 'accept':updated=true;stage='review';break
    case 'partial':case 'retry':stage=action;break
    case 'resume':stage='ready';record();break
    case 'verify':stage='verified';record();break
    case 'save':{
      const {replicas,port,arch,tag,ns}=draft
      template={replicas,port,arch,tag,digest:fingerprint(),updated,next:ns==='garden'?'studio':'garden'}
      stage='saved';break
    }
    case 'saved':stage='saved';break
    case 'reuse':{
      const {replicas,port,arch,tag,next}=template
      draft={...init(),replicas,port,arch,tag,ns:next,claim:'',config:'',bindings:true}
      updated=template.updated;fromTemplate=true;stage='edit';break
    }
    default:{
      const stored=installed[Number(action.split('-')[1])]
      draft={...stored};stage=stored.stage;updated=stored.updated
    }
  }
  render()
})
render()
