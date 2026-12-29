const $=id=>document.getElementById(id)
let names={},statuses={},carriers={},reasons={}
function policy(s){
 return (s.Language==='en'?t('settings.reportEn'):t('settings.reportZh'))+' · '+(s.Upload?t('settings.uploadOn'):t('settings.uploadOff'))
}
// The URL identifies the right-hand page. The dashboard stays mounted so
// switching to a form does not discard expanded reports.
const navButtons=[...document.querySelectorAll('nav [data-page]')]
const formPages={new:$('newPage'),schedule:$('schedulePage'),settings:$('settingsPage')}
function currentRoute(){
 const target=location.hash.slice(1)
 return navButtons.some(button=>button.dataset.page===target)?target:'dashboard'
}
let page=currentRoute(),dashboardY=0,historyY=0
function navigate(next,{push=true,detail=false}={}){
 hideDrawer()
 if(page!==next&&formPages[page])feedback(formPages[page])
 if(page==='dashboard'&&next!=='dashboard')dashboardY=window.scrollY
 if(page==='history'&&next!=='history')historyY=window.scrollY
 if(push&&next!==page)history.pushState(null,'','#'+next)
 page=next
 if(!state.Settings)return
 render()
 if(detail)$('detail').scrollIntoView({block:'start'})
 else window.scrollTo(0,page==='dashboard'?dashboardY:page==='history'?historyY:0)
}
function syncPage(){
 for(const button of navButtons){
  button.disabled=false
  if(button.dataset.page===page){
   button.setAttribute('aria-current','page')
   $('pageTitle').textContent=button.querySelector('span').textContent
   document.title='GoECS Web · '+$('pageTitle').textContent
  }else button.removeAttribute('aria-current')
 }
 $('dashboardPage').hidden=page!=='dashboard'
 $('historyPage').hidden=page!=='history'
 $('analysisPage').hidden=page!=='analysis'
 $('librespeedPage').hidden=page!=='librespeed'
 document.querySelector('footer').hidden=page==='librespeed'
 $('aboutPage').hidden=page!=='about'
 $('formArea').hidden=!formPages[page]
 const editing=page==='schedule'&&!!planDraft
 $('backToBoard').hidden=editing
 $('backToSchedules').hidden=!editing
 $('scheduleOverview').hidden=$('planZone').hidden=page!=='schedule'||editing
 for(const [key,form] of Object.entries(formPages))form.hidden=key!==page||(key==='schedule'&&!editing)
}
for(const button of navButtons)button.onclick=()=>navigate(button.dataset.page)
history.scrollRestoration='manual'
window.addEventListener('popstate',()=>navigate(currentRoute(),{push:false}))
const statusLabel=status=>Object.hasOwn(statuses,status)?statuses[status]:status
const carrier=o=>carriers[o]
// Older state and exported files used Chinese messages. Unknown reasons
// belong to the engine or OS and are shown verbatim as escaped text.
const legacyReasons=new Map([['超过 15 分钟','step_timeout'],['未生成有效 JSON 报告','invalid_report'],['未找到对应测评结果','missing_result']])
function stepReason(reason){
 if(reason?.trim().toLowerCase()==='network unavailable')return t('reason.network_unavailable')
 const key=legacyReasons.get(reason)||reason
 return Object.hasOwn(reasons,key)?reasons[key]:reason||''
}
function stepDiagnostic(step){
 const dns=step.Failure?.DNS
 const detail=dns==='dns_unreachable'||dns==='dns_unavailable'?stepReason(dns):''
 return [stepReason(step.Reason),detail].filter(Boolean).join(' · ')
}
function retryNote(step){
 if(step.RetryPending)return t('retry.wait',{number:(step.Retries||0)+1})
 if(!step.Retries)return ''
 if(step.Status==='running')return t('retry.running',{number:step.Retries})
 return t(step.Status==='ok'?'retry.recovered':'retry.done',{number:step.Retries})
}
function apiError(e){
 const code=e.message.trim()
 const errors=t('error',{returnObjects:true})
 return Object.hasOwn(errors,code)?errors[code]:errors.request
}
const ops=['电信','联通','移动'],colors=['#008877','#426bd8','#b76a15']
let state={Runs:[]},selectedRunID='',prev='',request=0
const narrow=matchMedia('(max-width:800px)')
let collapsed=false
try{collapsed=localStorage.getItem('goecs.sidebar')==='collapsed'}catch{}
function updateNavLabels(){
 const label=$('sidebar').hidden?t('nav.open'):t('nav.collapse')
 $('toggleNav').title=label
 $('toggleNav').setAttribute('aria-label',label)
 $('closeNav').setAttribute('aria-label',t('nav.close'))
}
function setSidebar(open){
 const modal=open&&narrow.matches
 $('sidebar').hidden=!open
 $('workspace').inert=modal
 $('toggleNav').setAttribute('aria-expanded',String(open))
 document.body.classList.toggle('drawer',modal)
 updateNavLabels()
 if(modal)$('closeNav').focus()
}
function toggleNavPanel(){
 const open=$('sidebar').hidden
 if(!narrow.matches){
  collapsed=!open
  try{localStorage.setItem('goecs.sidebar',open?'expanded':'collapsed')}catch{}
 }
 setSidebar(open)
}
function hideDrawer(){
 if(narrow.matches&&!$('sidebar').hidden){
  setSidebar(false)
  $('toggleNav').focus({preventScroll:true})
 }
}
function syncLayout(){setSidebar(!narrow.matches&&!collapsed)}
narrow.addEventListener('change',syncLayout)
document.addEventListener('keydown',e=>{if(e.key==='Escape')hideDrawer()})
const defaultZone='Asia/Shanghai'
const deviceZone=Intl.DateTimeFormat().resolvedOptions().timeZone
const commonZones=[defaultZone,'UTC','Asia/Hong_Kong','Asia/Tokyo','Asia/Singapore','Asia/Seoul','Asia/Kolkata','Europe/London','Europe/Berlin','America/New_York','America/Los_Angeles','Australia/Sydney']
const zoneOptions=new Set([...commonZones,...(Intl.supportedValuesOf?.('timeZone')||[])])
if(deviceZone)zoneOptions.add(deviceZone)
const clocks=new Map()
function clockFor(zone){
 if(!clocks.has(zone)){
  const options={timeZone:zone,year:'numeric',month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit',hourCycle:'h23'}
  let clock
  try{clock=new Intl.DateTimeFormat('sv-SE',options)}
  catch{return clockFor('UTC')}
  const offset=new Intl.DateTimeFormat('en',{timeZone:zone,timeZoneName:'longOffset'})
  clocks.set(zone,{
   zone,
   time:date=>clock.format(date),
   offset:date=>offset.formatToParts(date).find(part=>part.type==='timeZoneName').value.replace('GMT','UTC')
  })
 }
 return clocks.get(zone)
}
let displayClock=clockFor(defaultZone)
const stamp=r=>displayClock.time(new Date(r.Start)).slice(5,16)
function zoneLabel(zone){
 return zone===defaultZone?t('settings.beijing'):zone
}
function syncZones(){
 const zone=state.Settings.TimeZone||defaultZone
 displayClock=clockFor(zone)
 zoneOptions.add(zone)
 const select=$('settingsZone'),value=select.value
 if(select.options.length!==zoneOptions.size||lastSaved.language!==ui.language){
  select.replaceChildren(...Array.from(zoneOptions,name=>new Option(zoneLabel(name),name)))
 }
 select.value=dirty.has('settings')&&value&&value!==lastSaved.zone?value:zone
 lastSaved.zone=zone
 updateZoneClock()
}
function updateZoneClock(){
 const now=new Date()
 $('zoneName').textContent=displayClock.zone+' · '+displayClock.offset(now)
 if(!state.Settings||!['settings','schedule'].includes(page))return
 if(page==='schedule'){
  if(!planDraft){renderSchedules(now);return}
  const minute=displayClock.time(now).slice(0,16)
  if(!formPages.schedule.querySelector('fieldset').disabled&&minute!==previewMinute){
   if(followStart)$('start').value=minute.slice(11)
   updateWindowPreview()
  }
  return
 }
 const form=formPages.settings,zone=$('settingsZone').value,clock=clockFor(zone)
 const live=clock.zone===zone?t('settings.current'):t('settings.unsupported')
 form.querySelector('.zonePreview').textContent=live+' · '+clock.time(now)+' · '+clock.offset(now)
 const warning=form.querySelector('.zoneChanged')
 warning.hidden=zone===lastSaved.zone
 warning.textContent=t('settings.change',{from:lastSaved.zone,to:zone})
}
setInterval(updateZoneClock,1000)
const escapeHTML=s=>String(s).replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;')
const badge=s=>'<span class="pill '+(['ok','running','waiting'].includes(s)?'':'warn')+'">'+escapeHTML(statusLabel(s))+'</span>'
async function api(url,body,signal){
 const res=await fetch('/'+url,{method:body?'POST':'GET',headers:{'X-Goecs':'1'},body:JSON.stringify(body),signal})
 if(res.status===401){
  location.reload()
  throw Error('login_required')
 }
 if(!res.ok)throw Error(await res.text())
 return res.text()
}

// Recheck the session after restoring a page from the back/forward cache.
window.addEventListener('pageshow',event=>{if(event.persisted)location.reload()})

function render(){
 if(lastSaved.language!==ui.language){
  names=Object.fromEntries(presets.all.map(k=>[k,t('test.'+k)]))
  statuses=t('status',{returnObjects:true})
  reasons=t('reason',{returnObjects:true})
  carriers={'电信':t('carrier.telecom'),'联通':t('carrier.unicom'),'移动':t('carrier.mobile')}
  parameters.localize()
  if(!$('planQuestion').hidden)askPlan($('planQuestion').dataset.remove==='true',false)
 }
 updateNavLabels()
 syncPage()
 syncForms()
 $('policy').textContent=policy(state.Settings)
 $('policy').className=state.Settings.Upload?'pill warn':'muted'
 historyView.render()
 analysisView.render()
 libreView.render()
 renderDashboard()
}

async function refresh(){
 const ticket=++request
 try{let data=await api('state');if(ticket!=request)return
 ui.message($('notice'))
 if(data!==prev){state=JSON.parse(data);state.Runs??=[];render();prev=data}
 }catch(e){ui.message($('notice'),()=>t('error.load'))}
}

async function start(){
 initForms()
 try{await ui.init()}catch{
  $('languageError').textContent='GoECS Web · Language files unavailable. Reload to retry.'
  return
 }
 syncLayout()
 initCleanup()
 initSchedules()
 historyView.init()
 analysisView.init()
 libreView.init()
 refresh()
 setInterval(refresh,2000)
}
start()
