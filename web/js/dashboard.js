function renderDashboard(){
 const runs=state.Runs,activePlans=state.Plans.filter(p=>p.Enabled)
 const p=activePlans[0]
 $('plan').textContent=(!p?t('定时计划未开启','Schedules off'):activePlans.length===1?p.Name+' · '+scheduleLabel(p.Start,p.End,p.Interval,p.DurationMinutes,p.Unlimited,p.StartDate):t(activePlans.length+' 个计划已启用',activePlans.length+' schedules enabled'))+' · '+(state.Settings.TimeZone||defaultZone)
 const r=runs.find(run=>run.ID===selectedRunID)||runs[0]
 selectedRunID=r?.ID||''
 $('emptyRun').hidden=!!r
 $('runPanel').hidden=!r
 renderSteps(r)
 if(!r)return
 const n=r.Steps.filter(s=>!['running','waiting','skipped','interrupted','canceled'].includes(s.Status)).length
 let html='<div class=row><h2>'+stamp(r)+'　'+badge(r.Status)+'</h2><div>'+n+' / '+r.Steps.length+t(' 项已结束 ',' tests finished ')+(r.Status=='running'?'<button onclick="cancelRun()">'+t('停止','Stop')+'</button>':'')+'</div></div><div class=bar><div style="width:'+100*n/r.Steps.length+'%"></div></div>'
 html+='<div class=row><p>'+displayClock.offset(new Date(r.Start))+' · '+policy(r.Settings)+'</p>'+(r.Status==='running'?'':'<button class="link danger" onclick="openCleanup(selectedRunID)">'+t('删除本次数据','Delete run data')+'</button>')+'</div>'
 if(r.Triggers?.length)html+='<p class=triggerSource>'+t('触发计划','Schedules')+' · '+r.Triggers.map(ref=>escapeHTML(ref.Name)+' ('+ref.Items.map(k=>names[k]).join(', ')+')').join(' + ')+'</p>'
 if(r.FilesCleared)html+='<p>'+t('本次报告和日志已清理，仅保留测评摘要。','Reports and logs removed. Only the summary remains.')+'</p>'
 const metricNote=parameters.metricNote(r)
 if(metricNote)html+='<p>'+metricNote+'</p>'
 if(r.Speed)html+='<p>'+historyView.speedLabel(r.Speed)+'</p>'
 if(r.Success)html+='<p>'+t('TCP 目标握手成功率','TCP handshake success')+'　<b>'+r.Success+'</b></p>'
 if(r.Ping)html+='<div class=cards>'+ops.map((o,i)=>{
 const s=r.Ping[o];return '<div class=card><b style="color:'+colors[i]+'">'+carrier(o)+'</b><div class=big>'+(s?.Count?s.P50+' ms':'—')+'</div><small>P95 '+(s?.Count?s.P95+' ms':'—')+'<br>'+t('有效 ','Valid ')+(s?.Count||0)+t(' · 无读数 ',' · Missing ')+(s?.Missing||0)+'</small></div>'
 }).join('')+'</div><p>'+t('按各运营商的节点延迟计算 P50 和 P95。9999 不计入分位数，无读数不等同于丢包。','P50 and P95 across nodes per carrier exclude 9999. Missing readings do not measure packet loss.')+'</p>'
 $('runOverview').innerHTML=html
}
async function cancelRun(){try{await api('stop?id='+selectedRunID,{});refresh()}catch(e){$('notice').textContent=e.message}}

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
  const reason=step.Reason?'<small class=reason>'+escapeHTML(step.Reason)+'</small>':''
  const label=arrow+'<b>'+names[key]+'</b>'+badge(step.Status)+'<small>'+(step.Seconds?step.Seconds+t(' 秒',' s'):'')+'</small>'+(note?'<small class=reason>'+note+'</small>':'')+reason
  if(lastLabel!==label){head.innerHTML=label;lastLabel=label}
  if(!interactive)return
  hasReport=available
  reportButton.hidden=!hasReport
  reportButton.textContent=t('测评报告','Report')
  logButton.textContent=t('运行日志','Log')
  wrap.textContent=t('自动换行','Wrap lines')
  reload.textContent=t('刷新','Refresh')
  download.querySelector('span').textContent=t('下载原文件','Download original')
 }
 function dispose(){
  controller?.abort()
  if(objectURL)URL.revokeObjectURL(objectURL)
  if(!interactive)return
  download.removeAttribute('href')
  download.hidden=true
  raw.textContent=''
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
  raw.textContent=t('正在读取…','Loading…')
  raw.setAttribute('aria-busy','true')
  controller=new AbortController()
  const signal=controller.signal
  try{
   const query=new URLSearchParams({id:runID,key,file})
   if(variant)query.set('variant',variant)
   const data=await api('file?'+query,undefined,signal)
   if(signal.aborted||!root.open||!root.isConnected)return
   const text=isReport?JSON.parse(data).text:data
   raw.textContent=text?.replace(/\x1b\[[0-9;?]*[A-Za-z]/g,'')||t('暂无输出','No output')
   objectURL=URL.createObjectURL(new Blob([data],{type:isReport?'application/json':'text/plain'}))
   download.href=objectURL
   download.download=runID+'-'+key+(variant?'-'+variant:'')+'-'+file
   download.hidden=false
  }catch(e){
   if(signal.aborted)return
   raw.classList.add('error')
   raw.textContent=t('暂时无法读取文件，请点击刷新重试。','File unavailable. Select Refresh to retry.')
  }finally{
   if(!signal.aborted)raw.setAttribute('aria-busy','false')
  }
 }
 return {root,interactive,update,dispose}
}
