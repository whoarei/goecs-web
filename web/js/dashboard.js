function renderDashboard(){
 const runs=state.Runs,activePlans=state.Plans.filter(p=>p.Enabled)
 const p=activePlans[0]
 $('plan').textContent=(!p?t('board.off'):activePlans.length===1?p.Name+' · '+scheduleLabel(p.Start,p.End,p.Interval,p.DurationMinutes,p.Unlimited,p.StartDate):t('board.enabled',{count:activePlans.length}))+' · '+(state.Settings.TimeZone||defaultZone)
 const r=runs.find(run=>run.ID===selectedRunID)||runs[0]
 selectedRunID=r?.ID||''
 $('emptyRun').hidden=!!r
 $('runPanel').hidden=!r
 renderSteps(r)
 if(!r)return
 const n=r.Steps.filter(s=>!['running','waiting','skipped','interrupted','canceled'].includes(s.Status)).length
 let html='<div class=row><h2>'+stamp(r)+'　'+badge(r.Status)+'</h2><div>'+t('board.progress',{done:n,count:r.Steps.length})+' '+(r.Status=='running'?'<button onclick="cancelRun()">'+t('board.stop')+'</button>':'')+'</div></div><div class=bar><div style="width:'+100*n/r.Steps.length+'%"></div></div>'
 html+='<div class=row><p>'+displayClock.offset(new Date(r.Start))+' · '+policy(r.Settings)+'</p>'+(r.Status==='running'?'':'<button class="link danger" onclick="openCleanup(selectedRunID)">'+t('board.delete')+'</button>')+'</div>'
 if(r.Triggers?.length)html+='<p class=triggerSource>'+t('board.plans')+' · '+r.Triggers.map(ref=>escapeHTML(ref.Name)+' ('+ref.Items.map(k=>names[k]).join(', ')+')').join(' + ')+'</p>'
 if(r.FilesCleared)html+='<p>'+t('board.cleared')+'</p>'
 const metricNote=parameters.metricNote(r)
 if(metricNote)html+='<p>'+metricNote+'</p>'
 html+=speedView.overview(r)
 if(r.Success)html+='<p>'+t('board.tcp')+'　<b>'+r.Success+'</b></p>'
 if(r.Ping)html+='<div class=cards>'+ops.map((o,i)=>{
 const s=r.Ping[o];return '<div class=card><b style="color:'+colors[i]+'">'+carrier(o)+'</b><div class=big>'+(s?.Count?s.P50+' ms':'—')+'</div><small>P95 '+(s?.Count?s.P95+' ms':'—')+'<br>'+t('board.readings',{valid:s?.Count||0,missing:s?.Missing||0})+'</small></div>'
 }).join('')+'</div><p>'+t('board.pingHint')+'</p>'
 $('runOverview').innerHTML=html
}
async function cancelRun(){try{await api('stop?id='+selectedRunID,{});refresh()}catch(e){ui.message($('notice'),()=>apiError(e))}}

// Retain open panels and their scroll positions across background polls.
// Bind requests and filenames to the run that created the row.
const panels=new Map()
let panelRunID=''
function renderSteps(run){
 const runID=run?.ID||''
 if(panelRunID!==runID){
  for(const panel of panels.values())panel.dispose()
  panels.clear()
  $('steps').replaceChildren()
  panelRunID=runID
 }
 if(!run)return
 run.Steps.forEach((step,index)=>{
  const report=!run.FilesCleared&&['ok','partial','unavailable'].includes(step.Status)
  const log=!run.FilesCleared&&!['waiting','skipped'].includes(step.Status)
  const key=step.Key
  let panel=panels.get(index)
  if(!panel||panel.interactive!==log){
   panel?.dispose()
   const next=createPanel(runID,key,step.Variant,log)
   if(panel)panel.root.replaceWith(next.root)
   else $('steps').append(next.root)
   panels.set(index,next)
   panel=next
  }
  panel.update(step,report,parameters.stepNote(run,step,index))
 })
}
function createPanel(runID,key,variant,interactive){
 const root=document.createElement(interactive?'details':'div')
 root.className='step'
 const head=document.createElement(interactive?'summary':'div')
 head.className='stepHead'
 root.append(head)
 let hasReport=false,mode='',objectURL,controller,lastLabel
 let body,reportButton,logButton,reload,wrap,download,raw
 if(interactive){
  body=document.createElement('div')
  body.className='stepBody'
  body.innerHTML='<div class="row tools"><div class="cluster modes"><button></button><button></button></div><div class="cluster options"><button></button><button></button><a class="link" hidden><svg class="icon" aria-hidden="true"><use href="#i-save"/></svg><span></span></a></div></div><pre tabindex="0" dir="ltr"></pre>'
  root.append(body)
  const buttons=body.querySelectorAll('button')
  reportButton=buttons[0]
  logButton=buttons[1]
  wrap=buttons[2]
  reload=buttons[3]
  download=body.querySelector('a')
  raw=body.querySelector('pre')
  reportButton.onclick=()=>load('report')
  logButton.onclick=()=>load('log')
  reload.onclick=()=>load(mode)
  wrap.setAttribute('aria-pressed','false')
  wrap.onclick=()=>wrap.setAttribute('aria-pressed',String(raw.classList.toggle('wrap')))
  root.ontoggle=()=>{
   if(!root.open){dispose();return}
   const bringIntoView=head.getBoundingClientRect().bottom>window.innerHeight*0.6
   load(hasReport?'report':'log').then(()=>{
    if(bringIntoView&&root.open&&root.isConnected&&head.getBoundingClientRect().bottom>window.innerHeight*0.6){
     root.scrollIntoView({block:'start'})
    }
   })
  }
 }
 function update(step,available,note){
  const arrow=interactive?'<svg class="icon" aria-hidden="true"><use href="#i-arrow"/></svg>':''
  const detail=[stepDiagnostic(step),retryNote(step)].filter(Boolean).join(' · ')
  const reason=detail?'<small class=reason>'+escapeHTML(detail)+'</small>':''
  const label=arrow+'<b>'+names[key]+'</b>'+badge(step.Status)+'<small>'+(step.Seconds?t('time.seconds',{value:step.Seconds}):'')+'</small>'+(note?'<small class=reason>'+note+'</small>':'')+reason
  if(lastLabel!==label){head.innerHTML=label;lastLabel=label}
  if(!interactive)return
  hasReport=available
  reportButton.hidden=!hasReport
  reportButton.textContent=t('board.report')
  logButton.textContent=t('board.log')
  wrap.textContent=t('board.wrap')
  reload.textContent=t('board.refresh')
  download.querySelector('span').textContent=t('board.download')
 }
 function dispose(){
  controller?.abort()
  if(objectURL)URL.revokeObjectURL(objectURL)
  if(!interactive)return
  download.removeAttribute('href')
  download.hidden=true
  ui.message(raw)
  objectURL=undefined
 }
 async function load(next){
  if(!root.open||!root.isConnected)return
  dispose()
  mode=next
  const isReport=mode==='report'
  const file=isReport?'report.json':'output.log'
  reportButton.setAttribute('aria-pressed',String(isReport))
  logButton.setAttribute('aria-pressed',String(!isReport))
  raw.classList.remove('error')
  ui.message(raw,()=>t('board.loading'))
  raw.setAttribute('aria-busy','true')
  controller=new AbortController()
  const signal=controller.signal
  try{
   const query=new URLSearchParams({id:runID,key,file})
   if(variant)query.set('variant',variant)
   const data=await api('file?'+query,undefined,signal)
   if(signal.aborted||!root.open||!root.isConnected)return
   const text=isReport?JSON.parse(data).text:data
   const content=text?.replace(/\x1b\[[0-9;?]*[A-Za-z]/g,'')
   ui.message(raw,content?null:()=>t('board.empty'))
   if(content)raw.textContent=content
   objectURL=URL.createObjectURL(new Blob([data],{type:isReport?'application/json':'text/plain'}))
   download.href=objectURL
   download.download=runID+'-'+key+(variant?'-'+variant:'')+'-'+file
   download.hidden=false
  }catch(e){
   if(signal.aborted)return
   raw.classList.add('error')
   ui.message(raw,()=>t('board.unavailable'))
  }finally{
   if(!signal.aborted)raw.setAttribute('aria-busy','false')
  }
 }
 return {root,interactive,update,dispose}
}
