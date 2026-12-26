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
if(typeof module!=='undefined')module.exports=libreStats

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
  $('lsControls').hidden=!on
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
   const date=groups?'':'<td>'+displayClock.time(new Date(s.At))+'<br><small>'+(s.IPv6?'IPv6':'IPv4')+'</small></td>'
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
   place:$('lsPlace').value,isp:$('lsCarrier').value,time:displayClock.time})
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
  options('Place',rows.flatMap(libreStats.places),'places')
  options('Carrier',rows.map(s=>s.ISP),'carriers')
  for(const [id,key] of Object.entries({Range:'range',Hours:'hours',Place:'places',Carrier:'carriers',Link:'copy'})){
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
  }catch(e){
   if(n===ticket){
    const code=e.message.trim()
    const problems=t('ls',{returnObjects:true})
    message(Object.hasOwn(problems,code)?code:'request',true)
    if(!body){text('Status',strings('unavailable'));$('lsControls').hidden=true;$('lsOpen').hidden=true}
   }
  }finally{
   if(n===ticket)fetching=false
   if(body){
    working=false
    for(const b of $('librespeedPage').querySelectorAll('.lsPanel button'))b.disabled=false
   }
  }
 }
 function render(){
  const first=!visible
  visible=page==='librespeed'
  if(!visible)return
  stateView()
  details()
  if(first)load()
 }
 function init(){
  $('lsDuration').onchange=()=>{$('lsCustom').hidden=$('lsMinutes').disabled=$('lsDuration').value!=='-1'}
  $('lsOpen').onsubmit=e=>{
   e.preventDefault()
   const minutes=Number($('lsDuration').value)
   load({Action:'open',Minutes:minutes<0?Number($('lsMinutes').value):minutes,LimitMiB:Number($('lsLimit').value),Clients:Number($('lsClients').value)})
  }
  $('lsExtend').onclick=()=>load({Action:'extend',ID:status.ID,Minutes:15})
  $('lsClose').onclick=()=>load({Action:'close',ID:status.ID})
  $('lsCopy').onclick=async()=>{
   try{await navigator.clipboard.writeText(status.Link);message('copied')}
   catch{$('lsLink').hidden=false;$('lsLink').select();message('manualCopy')}
  }
  for(const id of ['Range','Hours','Place','Carrier'])$('ls'+id).onchange=()=>{pageIndex=0;records()}
  $('lsPrev').onclick=()=>{pageIndex--;records()}
  $('lsNext').onclick=()=>{pageIndex++;records()}
  setInterval(()=>{if(visible&&!document.hidden)load()},2500)
  setInterval(tick,1000)
 }
 return {init,render}
})()
