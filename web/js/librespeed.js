// The client measures from the browser's point of view. Keep this series
// independent of the GoECS CLI's host-to-node measurements.
const libreStats=(()=>{
 function places(sample){
  return [...new Set([sample.Country,sample.Province,sample.City].filter(Boolean))]
 }
 function median(rows,key){
  const sorted=rows.map(r=>r[key]).sort((a,b)=>a-b)
  return (sorted[Math.floor((rows.length-1)/2)]+sorted[Math.floor(rows.length/2)])/2
 }
 function filter(data,settings){
  return data.filter(s=>{
   if(settings.days&&Date.parse(s.At)<settings.now-settings.days*86400000)return false
   if(settings.place&&!places(s).includes(settings.place))return false
   if(settings.isp&&s.ISP!==settings.isp)return false
   if(settings.device&&(s.ClientID||s.Platform||'old')!==settings.device)return false
   if(settings.hours==='all')return true
   const h=Number(settings.time(new Date(s.At)).slice(11,13))
   return (h>=19&&h<23)===(settings.hours==='peak')
  })
 }
 function group(data){
  const grouped=new Map()
  for(const sample of data){
   const key=JSON.stringify([sample.Country,sample.Province,sample.City,sample.ISP])
   if(!grouped.has(key))grouped.set(key,[])
   grouped.get(key).push(sample)
  }
  return [...grouped.values()].map(rows=>{
   const {Country,Province,City,ISP}=rows[0]
   return {Country,Province,City,ISP,Count:rows.length,
    Download:median(rows,'Download'),Upload:median(rows,'Upload'),Ping:median(rows,'Ping'),Jitter:median(rows,'Jitter')}
  })
 }
 return {filter,group,places}
})()
// Mirror preparePlan for the preview. The server recalculates at open time.
function libreWindow(p,now,minutes){
 const offset=p.StartAt?(Date.parse(p.StartAt)-now)/1000:0
 const minInterval=Math.max(p.DownloadSeconds+p.UploadSeconds+9,p.Count>6?100:0)
 if(p.Count>1&&p.IntervalSeconds<minInterval)return {problem:'invalidInterval'}
 if(!Number.isFinite(offset)||offset < -60||offset>86400)return {problem:'invalidStart'}
 const seconds=Math.max(0,offset)+(p.Count-1)*p.IntervalSeconds+p.DownloadSeconds+p.UploadSeconds+6
 const hours=Math.ceil((seconds+30*60)/3600)
 return {seconds,hours,problem:minutes>0&&seconds>minutes*60?'shortWindow':''}
}
if(typeof module!=='undefined')module.exports={...libreStats,libreWindow}

const libreView=(()=>{
 let status,deadline=0,ticket=0,working=false,fetching=false,rows=[],pageIndex=0,visible=false,stampKey='',feedback
 const strings=id=>t('ls.'+id)
 const text=(id,value)=>{$('ls'+id).textContent=value}
 const units=b=>b>=1073741824?(b/1073741824).toFixed(2)+' GiB':(b/1048576).toFixed(1)+' MiB'
 const clock=()=>Math.max(0,Math.ceil((deadline-Date.now())/1000))
 function tick(){
  if(!visible||!status)return
  const remain=clock()
  text('Time',!status.Open?'—':!status.Minutes?strings('always'):[Math.floor(remain/3600),Math.floor(remain%3600/60),remain%60].map(x=>String(x).padStart(2,'0')).join(':'))
 }
 function message(id,error=false){
  clearTimeout(feedback)
  const out=$('lsFeedback')
  out.classList.toggle('danger',error)
  out.textContent=id?strings(id):''
  if(id)feedback=setTimeout(()=>out.textContent='',5000)
 }
 function duration(seconds){
  if(!seconds)return '—'
  const h=Math.floor(seconds/3600),m=Math.floor(seconds%3600/60),s=Math.floor(seconds%60)
  return [h&&h+' h',m&&m+' min',s&&s+' s'].filter(Boolean).join(' ')
 }
 function planInput(){
  const p={Count:Number($('lsCount').value),
   IntervalSeconds:$('lsEvery').disabled?0:Number($('lsEvery').value)*Number($('lsUnit').value),
   DownloadSeconds:Number($('lsDown').value),UploadSeconds:Number($('lsUp').value),
   Network:$('lsNetwork').value==='custom'?$('lsBind').value.trim():''}
  if($('lsWhen').value==='at'&&$('lsStartAt').value)p.StartAt=new Date($('lsStartAt').value).toISOString()
  return p
 }
 function preview(){
  const mode=$('lsDuration').value
  $('lsCustom').hidden=$('lsMinutes').disabled=mode!=='-1'
  $('lsStartField').hidden=$('lsStartAt').disabled=$('lsWhen').value!=='at'
  $('lsBindField').hidden=$('lsBind').disabled=$('lsNetwork').value!=='custom'
  $('lsEvery').disabled=$('lsUnit').disabled=Number($('lsCount').value)<=1
  $('lsEvery').max=86400/Number($('lsUnit').value)
  const windowOptions=mode==='auto'?{AutoDuration:true}:{Minutes:Number(mode==='-1'?$('lsMinutes').value:mode)}
  const invalid=['Count','Every','Down','Up','StartAt'].map(id=>$('ls'+id)).find(el=>!el.disabled&&!el.validity.valid)
  const plan=invalid?null:planInput()
  const {seconds,hours,problem}=invalid?{problem:invalid.id==='lsStartAt'?'invalidStart':'invalidPlan'}:libreWindow(plan,Date.now(),windowOptions.Minutes)
  const span=hours?hours+' h':''
  const label=strings('autoDuration')+(hours?' · '+span:'')
  if($('lsAutoDuration').textContent!==label)text('AutoDuration',label)
  let hint
  if(problem==='shortWindow')hint=t('ls.shortEstimate',{span})
  else if(problem)hint=strings(problem)
  else if(mode==='auto')hint=t('ls.autoEstimate',{span})
  else hint=t('ls.estimate',{span:duration(plan.StartAt?Math.ceil(seconds/60)*60:seconds)})
  if($('lsEstimate').textContent!==hint)text('Estimate',hint)
  $('lsEstimate').classList.toggle('danger',!!problem)
  if(!problem)return {...windowOptions,Plan:plan}
 }
 let manualID=''
 function hideCommand(){
  $('lsManual').value=''
  $('lsManual').hidden=true
  manualID=''
 }
 function identify(s){
  if(s.ClientID)return (s.ClientName||s.Platform)+' · '+s.ClientID.slice(0,5)
  return sourceName(s.Platform)
 }
 function sourceName(platform){
  return ({windows:'Windows',linux:'Linux',web:strings('web'),cli:'CLI'})[platform]||strings('old')
 }
 function showDevices(s){
  const devices=s.Devices||[],q=s.Queue||[]
  $('lsRoster').hidden=!s.Open||(!devices.length&&!q.length)
  text('Queued',s.Open?q.length:'—')
  if(manualID&&!devices.some(a=>a.ID===manualID&&a.State==='issued'))hideCommand()
  if(!s.Open)return
  const p=s.Plan
  const start=p.StartAt?new Date(p.StartAt).toLocaleString(ui.language):strings('now')
  const parts=[start,t('ls.planCount',{num:p.Count}),p.Count>1?t('ls.every',{span:duration(p.IntervalSeconds)}):'',
   '↓ '+p.DownloadSeconds+' s','↑ '+p.UploadSeconds+' s',p.Network||strings('defaultRoute'),s.AutoQueue?strings('queueOn'):strings('queueOff')]
  text('Current',parts.filter(Boolean).join('   ·   '))
  const line=q.map((v,i)=>(i+1)+'. '+(v.Name||sourceName(v.Platform)))
  if(s.Cooldown)line.unshift(t('ls.cooldown',{num:s.Cooldown}))
  text('QueueLine',line.join('    →    '))
  $('lsQueueLine').hidden=!line.length
  const fragments=devices.map(d=>{
   const state=esc(strings(d.State==='expired'?'codeExpired':d.State))
   const active=['issued','downloaded','waiting','running','queued'].includes(d.State)
   const next=d.NextAt||d.RedeemBy
   const date=next?'<small>'+esc(strings(d.RedeemBy?'redeem':'nextAt'))+' '+esc(displayClock.time(new Date(next)).slice(5))+'</small>':''
   const cls=d.State==='running'?'pill':['stopped','partial','offline','expired'].includes(d.State)?'pill warn':'pill closed'
   const r=d.Last
   const info=r?'<span class="lsLatest">↓ '+r.Download.toFixed(2)+'   ↑ '+r.Upload.toFixed(2)+' Mbps</span><small>'+esc([...libreStats.places(r),r.ISP].filter(Boolean).join(' · '))+'</small>':'—'
   const btn=(op,label,cls='link')=>'<button class="'+cls+'" type="button" data-id="'+esc(d.ID)+'" data-op="'+op+'">'+esc(strings(label))+'</button>'
   return '<div class="lsDevice"><div><b>'+esc(d.Name)+'</b><small>'+esc(sourceName(d.Platform))+' · '+esc(d.ID.slice(0,5))+'</small></div>'+
    '<div><span class="'+cls+'">'+state+'</span>'+date+'</div>'+
    '<div><b>'+d.Completed+' / '+p.Count+'</b><small>'+esc(strings('completed'))+'</small></div><div>'+info+'</div>'+
    '<div class="cluster">'+(r?btn('inspect','inspect'):'')+btn('rename','rename')+(active?btn('revoke','revoke','link danger'):'')+'</div></div>'
  }).join('')
  if($('lsDevices').dataset.render!==fragments){
   $('lsDevices').innerHTML=fragments
   $('lsDevices').dataset.render=fragments
  }
 }
 function sourceOptions(){
  const select=$('lsFilter'),prior=select.value
  const labels=new Map()
  for(const r of rows){
   const key=r.ClientID||r.Platform||'old'
   if(!labels.has(key))labels.set(key,identify(r))
  }
  select.replaceChildren(new Option(strings('allDevices'),''),...Array.from(labels,([id,name])=>new Option(name,id)))
  if(labels.has(prior))select.value=prior
 }
 async function copyCommand(platform){
  hideCommand()
  const result=await load({Action:'issue',ID:status.ID,Name:$('lsName').value.trim(),Platform:platform})
  if(!result)return
  const command=result.Command
  delete result.Command
  $('lsName').value=''
  try{
   await navigator.clipboard.writeText(command)
   message('cmdCopied')
  }catch{
   manualID=result.Devices.at(-1).ID
   $('lsManual').value=command
   $('lsManual').hidden=false
   $('lsManual').select()
   message('copyFallback')
  }
 }
 function operate(e){
  const b=e.target.closest('button[data-op]')
  if(!b||!status?.Open)return
  const d=status.Devices?.find(row=>row.ID===b.dataset.id)
  if(!d)return
  const op=b.dataset.op
  if(op==='inspect'){
   $('lsFilter').value=d.ID
   $('lsRange').value='0'
   $('lsPlace').value=$('lsCarrier').value=''
   $('lsHours').value='all'
   pageIndex=0;records()
   $('lsFilter').scrollIntoView({block:'center',behavior:'smooth'})
   return
  }
  let name=''
  if(op==='rename'){
   name=window.prompt(strings('rename'),d.Name)?.trim()
   if(!name||name===d.Name)return
  }
  if(op==='revoke'&&!window.confirm(t('ls.confirmStop',{name:d.Name})))return
  load({Action:op,ID:status.ID,DeviceID:d.ID,Name:name})
 }
 function stateView(){
  const s=status
  if(!s)return
  const on=s.Open
  text('Status',strings(s.Disabled?'unavailable':on?s.Busy?'busy':'online':'closed'))
  $('lsStatus').classList.toggle('closed',!on)
  text('Problem',s.Disabled?strings(s.Disabled):!on&&['quota','expired','backend','port'].includes(s.Stopped)?strings(s.Stopped):'')
  text('Origin',s.Origin)
  text('Active',on?s.Active+' / '+s.Clients:'—')
  text('Used',units(s.Used)+(on?' / '+units(s.LimitMiB*1048576):''))
  tick()
  $('lsOpen').hidden=on||!!s.Disabled
  if(!$('lsOpen').hidden&&$('lsWhen').value==='at')preview()
  $('lsControls').hidden=!on
  $('lsCurrent').hidden=!on
  $('lsJoin').hidden=!on
  $('lsWindows').disabled=working||!s.Windows
  $('lsLinux').disabled=working||!s.Linux
  $('lsJoinHint').textContent=(!s.Windows&&!s.Linux)?strings('unsupported'):strings('commandHint')
  showDevices(s)
  $('lsExtend').hidden=!s.Minutes
  if(on)$('lsVisit').href=s.Link
  else $('lsVisit').removeAttribute('href')
  if(!on||$('lsLink').value!==s.Link){$('lsLink').hidden=true;$('lsLink').value=s.Link||''}
 }
 function options(id,values,label){
  const select=$('ls'+id),prior=select.value
  const unique=[...new Set(values.filter(Boolean))].sort((a,b)=>a.localeCompare(b,ui.language))
  select.replaceChildren(new Option(strings(label),''),...unique.map(v=>new Option(v,v)))
  if(unique.includes(prior))select.value=prior
 }
 const esc=v=>escapeHTML(v)
 function table(data,groups){
  const labels=[...(groups?[]:['date']),'place','isp','down','up','ping','jitter',groups?'count':'traffic']
  const place=s=>libreStats.places(s).join(' · ')||strings('unknown')
  const body=data.map(s=>{
   const date=groups?'':'<td>'+displayClock.time(new Date(s.At))+'<br><small>'+esc(identify(s))+' · '+(s.IPv6?'IPv6':'IPv4')+'</small>'+
    (s.Algorithm?'<br><small>'+esc(s.Algorithm)+' · ↓ '+s.DownloadSeconds+' s ↑ '+s.UploadSeconds+' s</small>':'')+'</td>'
   const label=id=>' data-label="'+esc(strings(id))+'"'
   return '<tr>'+date+'<td class="lsRegion">'+esc(place(s))+'</td><td class="lsISP">'+esc(s.ISP||strings('unknown'))+'</td>'+
    ['Download','Upload','Ping','Jitter'].map((k,i)=>'<td class="ls'+k+'"'+label(['down','up','ping','jitter'][i])+'>'+s[k].toFixed(2)+'</td>').join('')+
    '<td'+label(groups?'count':'traffic')+'>'+(groups?s.Count:units(s.Received+s.Sent))+'</td></tr>'
  }).join('')
  return '<table><thead><tr>'+labels.map(l=>'<th scope="col">'+esc(strings(l))+'</th>').join('')+'</tr></thead><tbody>'+body+'</tbody></table>'
 }
 function chart(samples){
  const el=$('lsChart')
  el.hidden=samples.length<2
  if(el.hidden)return
  const data=samples.slice(0,60).reverse()
  const high=Math.max(1,Math.ceil(Math.max(...data.flatMap(s=>[s.Download,s.Upload]))))
  const lines=['Download','Upload'].map(key=>{
   const points=data.map((s,i)=>[6+i*888/(data.length-1),108-99*s[key]/high])
   return '<g class="ls'+key+'"><polyline fill="none" stroke="currentColor" stroke-width="2.4" vector-effect="non-scaling-stroke" points="'+points.join(' ')+'"/>'+
    points.map(([x,y],i)=>'<circle cx="'+x+'" cy="'+y+'" r="3" fill="currentColor"><title>'+esc(displayClock.time(new Date(data[i].At)))+' · '+data[i][key]+' Mbps</title></circle>').join('')+'</g>'
  })
  const short=s=>displayClock.time(new Date(s.At)).slice(5,16)
  el.innerHTML='<div class="row"><b>'+esc(strings('trend'))+'</b><div class="cluster"><span class="lsDownload">↓ '+esc(strings('down'))+'</span><span class="lsUpload">↑ '+esc(strings('up'))+'</span></div></div>'+
   '<small>'+high+' Mbps</small><svg viewBox="0 0 900 114" preserveAspectRatio="none" role="img" aria-label="'+esc(strings('trend'))+'"><path d="M0 9H900M0 58H900M0 108H900" stroke="#dce6eb" stroke-dasharray="4 5"/>'+lines.join('')+'</svg>'+
   '<div class="row"><small>'+short(data[0])+'</small><small>'+short(data.at(-1))+'</small></div>'
 }
 function records(){
  const today=displayClock.time(new Date()).slice(0,10)
  text('Today',rows.filter(s=>displayClock.time(new Date(s.At)).startsWith(today)).length)
  const data=libreStats.filter(rows,{now:Date.now(),days:Number($('lsRange').value),hours:$('lsHours').value,
   place:$('lsPlace').value,isp:$('lsCarrier').value,device:$('lsFilter').value,time:displayClock.time})
  $('lsGroups').innerHTML=data.length?table(libreStats.group(data),true):''
  $('lsEmpty').hidden=data.length!==0
  $('lsLog').hidden=data.length===0
  chart(data)
  const pages=Math.max(1,Math.ceil(data.length/15))
  pageIndex=Math.min(pageIndex,pages-1)
  text('Page',(pageIndex+1)+' / '+pages)
  $('lsPrev').disabled=pageIndex===0
  $('lsNext').disabled=pageIndex===pages-1
  $('lsRows').innerHTML=table(data.slice(pageIndex*15,pageIndex*15+15),false)
 }
 function details(){
  sourceOptions()
  options('Place',rows.flatMap(libreStats.places),'places')
  options('Carrier',rows.map(s=>s.ISP),'carriers')
  for(const [id,key] of Object.entries({Range:'range',Hours:'hours',Place:'places',Carrier:'carriers',Link:'copy',Unit:'interval',Manual:'copyFallback',Filter:'allDevices'})){
   $('ls'+id).setAttribute('aria-label',strings(key))
  }
  records()
 }
 async function load(body){
  if(working||(!body&&fetching))return
  if(body){
   working=true
   message('')
   for(const b of $('librespeedPage').querySelectorAll('.lsPanel button'))b.disabled=true
  }
  const n=++ticket
  fetching=true
  try{
   const since=status?.Updated||''
   const s=JSON.parse(await api('librespeed?since='+encodeURIComponent(since),body,AbortSignal.timeout(20000)))
   if(n!==ticket)return
   if(s.Samples||!s.Updated)rows=s.Samples||[]
   status=s
   deadline=Date.now()+s.Remaining*1000
   stateView()
   const key=s.Updated+'@'+Math.floor(Date.now()/60000)
   if(key!==stampKey){stampKey=key;details()}
   return s
  }catch(e){
   if(n===ticket){
    const code=e.message.trim()
    const problems=t('ls',{returnObjects:true})
    message(Object.hasOwn(problems,code)?code:'request',true)
    if(!body){text('Status',strings('unavailable'));$('lsControls').hidden=true;$('lsOpen').hidden=true;$('lsJoin').hidden=true;hideCommand()}
   }
  }finally{
   if(n===ticket)fetching=false
   if(body){
    working=false
    for(const b of $('librespeedPage').querySelectorAll('.lsPanel button'))b.disabled=false
    $('lsWindows').disabled=!status?.Windows
    $('lsLinux').disabled=!status?.Linux
   }
  }
 }
 function render(){
  const first=!visible
  visible=page==='librespeed'
  if(!visible){hideCommand();return}
  preview()
  stateView()
  details()
  if(first)load()
 }
 function init(){
  $('lsOpen').oninput=preview
  $('lsOpen').onchange=preview
  $('lsWindows').onclick=()=>copyCommand('windows')
  $('lsLinux').onclick=()=>copyCommand('linux')
  $('lsDevices').onclick=operate
  $('lsOpen').onsubmit=e=>{
   e.preventDefault()
   const options=preview()
   if(!options)return
   load({Action:'open',...options,LimitMiB:Number($('lsLimit').value),Clients:Number($('lsClients').value),AutoQueue:$('lsAutoQueue').checked})
  }
  $('lsExtend').onclick=()=>load({Action:'extend',ID:status.ID,Minutes:15})
  $('lsClose').onclick=()=>load({Action:'close',ID:status.ID})
  $('lsCopy').onclick=async()=>{
   try{await navigator.clipboard.writeText(status.Link);message('copied')}
   catch{$('lsLink').hidden=false;$('lsLink').select();message('manualCopy')}
  }
  for(const id of ['Range','Hours','Place','Carrier','Filter'])$('ls'+id).onchange=()=>{pageIndex=0;records()}
  $('lsPrev').onclick=()=>{pageIndex--;records()}
  $('lsNext').onclick=()=>{pageIndex++;records()}
  setInterval(()=>{if(visible&&!document.hidden)load()},2500)
  setInterval(tick,1000)
 }
 return {init,render}
})()
