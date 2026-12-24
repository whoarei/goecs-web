const $=id=>document.getElementById(id),namesZH={basic:'基础信息',cpu:'CPU 性能',memory:'内存性能',disk:'磁盘读写',ping:'三网 Ping',tcp:'TCP 握手',backtrace:'三网回程',nt3:'路由追踪',speed:'带宽测速',security:'IP 质量',ut:'流媒体',email:'邮件端口',web:'网站访问',tgdc:'Telegram DC'}
const namesEN={basic:'System',cpu:'CPU',memory:'Memory',disk:'Disk I/O',ping:'Ping',tcp:'TCP handshake',backtrace:'Return paths',nt3:'Traceroute',speed:'Bandwidth',security:'IP reputation',ut:'Streaming',email:'Mail ports',web:'Websites',tgdc:'Telegram DC'}
let names=namesZH
const t=(zh,en)=>state.Settings?.Language==='en'?en:zh
function localize(){
 names=t(namesZH,namesEN)
 document.documentElement.lang=t('zh-CN','en')
 for(const el of document.querySelectorAll('[data-en]')){
  const node=[...el.childNodes].find(n=>n.nodeType===3&&n.textContent.trim())
  if(!node)continue
  el.dataset.zh??=node.textContent
  node.textContent=t(el.dataset.zh,el.dataset.en)
 }
}
function policy(s){
 return (s.Language==='en'?'English':'简体中文')+' · '+(s.Upload?t('已允许上传报告','Report uploads enabled'):t('不上传报告','Report uploads off'))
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
const labels={ok:'完成',running:'进行中',partial:'部分完成',skipped:'跳过',waiting:'等待',error:'失败',timeout:'超时',unavailable:'不可用',interrupted:'已中断',canceled:'已取消'}
const carrier=o=>t(o,({'电信':'Telecom','联通':'Unicom','移动':'Mobile'})[o])
const ops=['电信','联通','移动'],colors=['#008877','#426bd8','#b76a15']
let state={Runs:[]},selectedRunID='',prev='',request=0
const narrow=matchMedia('(max-width:800px)')
let collapsed=false
try{collapsed=localStorage.getItem('goecs.sidebar')==='collapsed'}catch{}
function updateNavLabels(){
 const label=$('sidebar').hidden?t('展开侧栏','Open sidebar'):t('收起侧栏','Collapse sidebar')
 $('toggleNav').title=label
 $('toggleNav').setAttribute('aria-label',label)
 $('closeNav').setAttribute('aria-label',t('关闭侧栏','Close sidebar'))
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
syncLayout()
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
 return zone===defaultZone?t('北京时间 · Asia/Shanghai','Beijing · Asia/Shanghai'):zone
}
function syncZones(){
 const zone=state.Settings.TimeZone||defaultZone
 displayClock=clockFor(zone)
 zoneOptions.add(zone)
 const select=$('settingsZone'),value=select.value
 if(select.options.length!==zoneOptions.size||lastSaved.language!==state.Settings.Language){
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
 const live=clock.zone===zone?t('当前时间','Current time'):t('浏览器不支持此时区，显示 UTC','Time zone unsupported by browser. Showing UTC')
 form.querySelector('.zonePreview').textContent=live+' · '+clock.time(now)+' · '+clock.offset(now)
 const warning=form.querySelector('.zoneChanged')
 warning.hidden=zone===lastSaved.zone
 warning.textContent=t('保存后所有计划、历史和图表都将从 '+lastSaved.zone+' 切换至 '+zone+'，各计划钟点不变。','Saving switches from '+lastSaved.zone+' to '+zone+' for all schedules, history and charts. Scheduled hours stay unchanged.')
}
setInterval(updateZoneClock,1000)
const escapeHTML=s=>String(s).replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;')
const badge=s=>'<span class="pill '+(['ok','running','waiting'].includes(s)?'':'warn')+'">'+(t(labels[s],s)||escapeHTML(s))+'</span>'
async function api(url,body,signal){
 const res=await fetch('/'+url,{method:body?'POST':'GET',headers:{'X-Goecs':'1'},body:JSON.stringify(body),signal})
 if(!res.ok)throw Error(await res.text())
 return res.text()
}

function render(){
 localize()
 updateNavLabels()
 syncPage()
 syncForms()
 $('policy').textContent=policy(state.Settings)
 $('policy').className=state.Settings.Upload?'pill warn':'muted'
 historyView.render()
 analysisView.render()
 renderDashboard()
}

async function refresh(){
 const ticket=++request
 try{let data=await api('state');if(ticket!=request)return
 $('notice').textContent=''
 if(data!==prev){state=JSON.parse(data);state.Runs??=[];render();prev=data}
 }catch(e){$('notice').textContent=t('读取失败 ','Could not load ')+e.message}
}

initCleanup()
initForms()
initSchedules()
historyView.init()
analysisView.init()
refresh();setInterval(refresh,2000)
