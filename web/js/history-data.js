// A history file is a portable snapshot of finished runs, never a State to restore.
const historyData=(()=>{
 const format='goecs-web-history',version=1,maxBytes=32*1024*1024
 const issues=['partial','interrupted','error','timeout','unavailable']
 const finished=['ok','canceled',...issues]
 const isIssue=r=>issues.includes(r.Status)
 const isDone=r=>finished.includes(r.Status)
 const sourceIDs=r=>r.Triggers?.length?r.Triggers.map(p=>'plan:'+p.ID):[r.Source==='手动'?'manual':'legacy']
 const latency=(r,op,metric)=>r.Ping?.[op]?.Count?r.Ping[op][metric]:null
 function tcp(r){
  if(!/^\d+(?:\.\d+)?%$/.test(r.Success))return null
  const n=parseFloat(r.Success)
  return n<=100?n:null
 }
 function duration(r){
  const steps=r.Steps.filter(s=>s.Status!=='skipped')
  return steps.length?steps.reduce((sum,s)=>sum+s.Seconds,0):null
 }
 const object=v=>v!==null&&typeof v==='object'&&!Array.isArray(v)
 const string=v=>typeof v==='string'
 const count=v=>Number.isSafeInteger(v)&&v>=0
 const speed=v=>Number.isFinite(v)&&v>=0&&v<=Number.MAX_SAFE_INTEGER
 const point=p=>object(p)&&speed(p.Download)&&speed(p.Upload)
 const dimensions=['all','telecom','unicom','mobile','international','nearby']
 const metrics=['median','mean','max','min']
 function validSelection(value,choices){
  if(value===undefined)return true // version 1 histories before the selectors
  if(!string(value)||value.length>choices.join(',').length)return false
  const parts=value.split(',')
  return new Set(parts).size===parts.length&&parts.every(x=>choices.includes(x))
 }
 function validSpeedParams(params){
  return params==null||object(params)&&Object.values(params).every(string)&&
   validSelection(params.dimensions,dimensions)&&validSelection(params.metrics,metrics)
 }
 // GoECS v0.2.44 prints the nearby result as Speedtest.net and prefixes the
 // three carriers. Unknown names belong only to "all", never to a guessed ISP.
 function nodeGroup(name){
  const n=name.trim()
  if(/^(?:Speedtest\.net|Nearby|就近节点)(?:$|[\s(（-])/i.test(n))return 'nearby'
  if(/电信|電信|telecom|^ct(?:cc)?\b/i.test(n))return 'telecom'
  if(/联通|聯通|unicom|^cu(?:cc)?\b/i.test(n))return 'unicom'
  if(/移动|移動|mobile|^cmcc\b/i.test(n))return 'mobile'
  if(/国际|國際|海外|全球|洛杉矶|洛杉磯|法兰克福|法蘭克福|新加坡|香港|东京|東京|\b(?:international|global|los\s*angeles|frankfurt|singapore|hong\s*kong|tokyo)\b/i.test(n))return 'international'
  return ''
 }
 // Summarize each direction separately in hundredths of a Mbps. Retain the
 // original node map for subsequent filtering, cleanup and offline exports.
 const summaries=new WeakMap()
 function bandwidth(speed,dimension='all',metric='median',node=''){
  if(!speed?.Nodes)return null
  if(node){
   if(!Object.hasOwn(speed.Nodes,node)||dimension!=='all'&&nodeGroup(node)!==dimension)return null
   const p=speed.Nodes[node]
   return p.Download||p.Upload?{...p,n:1}:null
  }
  if(!summaries.has(speed))summaries.set(speed,new Map())
  const cache=summaries.get(speed)
  if(!cache.has(dimension)){
   const points=Object.entries(speed.Nodes).filter(([name,p])=>(p.Upload||p.Download)&&
    (dimension==='all'||nodeGroup(name)===dimension)).map(([,p])=>p)
   const summarize=key=>stats(points.map(p=>Math.round(p[key]*100)))
   cache.set(dimension,{n:points.length,down:summarize('Download'),up:summarize('Upload')})
  }
  const {n,down,up}=cache.get(dimension)
  if(!n||!metrics.includes(metric))return null
  return {n,Download:Math.round(down[metric])/100,Upload:Math.round(up[metric])/100}
 }
 // One physical step can have several consumers with different report layouts.
 function speedViews(run,index){
  const step=run.Steps[index],groups=new Map()
  const add=(params,name)=>{
   const dims=(params?.dimensions||'all').split(','),stats=(params?.metrics||'median').split(',')
   const key=dims.join(',')+'|'+stats.join(',')
   if(!groups.has(key))groups.set(key,{dimensions:dims,metrics:stats,names:[]})
   if(name)groups.get(key).names.push(name)
  }
  for(const ref of run.Triggers||[])if(ref.Steps?.includes(index))add(ref.SpeedParams||step?.Params,ref.Name)
  if(!groups.size)add(step?.Params)
  return [...groups.values()]
 }
 function validMetrics(r){
  if(r.Success!=null&&r.Success!==''&&(!string(r.Success)||tcp(r)==null))return false
  if(r.Ping!=null){
   if(!object(r.Ping))return false
   for(const [op,p] of Object.entries(r.Ping)){
    if(!['电信','联通','移动'].includes(op)||!object(p)||!count(p.Count)||!count(p.Missing)||
     !count(p.P50)||!count(p.P95)||p.P50>p.P95||p.P95>=9999)return false
   }
  }
  const s=r.Speed
  return s==null||point(s)&&object(s.Nodes)&&Object.values(s.Nodes).every(point)
 }
 function validTime(value){
  if(!string(value)||!/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/.test(value)||!Number.isFinite(Date.parse(value)))return false
  const date=value.slice(0,10)
  return new Date(date).toISOString().slice(0,10)===date
 }
 function validRun(r,tests){
  if(!object(r)||!string(r.ID)||!r.ID||!isDone(r)||!validTime(r.Start)||!string(r.Source)||!validMetrics(r))return false
  if(!Array.isArray(r.Steps)||!r.Steps.length||!r.Steps.every(s=>
   object(s)&&string(s.Key)&&Object.hasOwn(tests,s.Key)&&(isDone(s)||s.Status==='skipped')&&
   count(s.Seconds)&&validMetrics(s)&&(s.Reason==null||string(s.Reason))&&
   (s.RetryPending==null||s.RetryPending===false)&&(s.Retries==null||count(s.Retries)&&s.Retries<=2)&&
   (s.Failure==null||object(s.Failure)&&(s.Failure.At==null||validTime(s.Failure.At))&&
    (s.Failure.DNS==null||['dns_unavailable','dns_unreachable'].includes(s.Failure.DNS)))&&
   (s.Variant==null||count(s.Variant))&&(s.Params==null||object(s.Params)&&Object.values(s.Params).every(string))&&
   (s.Key!=='speed'||validSpeedParams(s.Params))&&
   (s.Traffic==null||object(s.Traffic)&&count(s.Traffic.RX)&&count(s.Traffic.TX))))return false
  return r.Triggers==null||Array.isArray(r.Triggers)&&r.Triggers.every(ref=>
   object(ref)&&string(ref.ID)&&ref.ID&&string(ref.Name)&&validSpeedParams(ref.SpeedParams)&&
   (ref.Steps==null||Array.isArray(ref.Steps)&&ref.Steps.every(i=>count(i)&&i<r.Steps.length)))
 }
 function encode(runs,zone){
  // Only include recorded results and attribution. No global defaults, live
  // schedules, credentials, raw reports, logs or upload preferences.
  const Runs=runs.filter(isDone).map(({ID,Start,Source,Triggers,Status,Steps,Ping,Speed,Success,FilesCleared})=>
   ({ID,Start,Source,Triggers,Status,Steps,Ping,Speed,Success,FilesCleared}))
  return JSON.stringify({Format:format,Version:version,ExportedAt:new Date().toISOString(),TimeZone:zone,Runs})
 }
 function decode(text,tests){
  const data=JSON.parse(text)
  if(data?.Format!==format)throw Error('format')
  if(data.Version!==version)throw Error('version')
  if(!Array.isArray(data.Runs)||!data.Runs.length)throw Error('empty')
  const seen=new Set()
  for(const run of data.Runs){
   if(!validRun(run,tests))throw Error('record')
   if(seen.has(run.ID))throw Error('duplicate')
   seen.add(run.ID)
  }
  return data.Runs
 }

 function stats(values){
  const a=values.filter(Number.isFinite).sort((x,y)=>x-y),n=a.length
  if(!n)return {n:0,min:null,max:null,mean:null,median:null}
  return {n,min:a[0],max:a[n-1],mean:a.reduce((sum,v)=>sum+v,0)/n,median:(a[(n-1)>>1]+a[n>>1])/2}
 }
 // Match the measurement that supplies the chart. A different test failing,
 // a node missing from a successful test or a skipped run is not a failure.
 function trendIssue(run,key){
  if(!['ping','tcp','speed'].includes(key))return null
  const step=run.Steps?.find(s=>s.Key===key&&(key!=='ping'||s.Params?.['ping-scope']!=='international'))
  if(!step)return null
  const failed=issues.includes(step.Status)
  if(!failed&&step.Status!=='ok')return null
  if(!failed){
   if(key==='speed'&&Object.values(run.Speed?.Nodes||{}).some(p=>p.Download||p.Upload))return null
   if(key==='ping'&&Object.values(run.Ping||{}).some(p=>p.Count))return null
   if(key==='tcp'&&tcp(run)!=null)return null
  }
  return {start:run.Start,step,failed,count:1}
 }
 // Group by the shared local clock, even when a DST transition repeats an hour.
 // Keep all 24 positions so missing hours break the line.
 function hourly(runs,series,clock,metric){
  const buckets=Array.from({length:24},()=>[])
  for(const r of runs)buckets[Number(clock.time(new Date(r.Start)).slice(11,13))].push(r)
  return buckets.map((items,hour)=>{
   const bucket={hour,n:items.length,readings:series.map(s=>stats(items.map(s.get)))}
   if(metric)for(const item of items){
    const issue=trendIssue(item,metric)
    if(issue)bucket.issue={...issue,count:(bucket.issue?.count||0)+1}
   }
   return bucket
  })
 }
 function outcomes(runs){
  const rows=new Map()
  for(const r of runs)for(const s of r.Steps){
   if(!rows.has(s.Key))rows.set(s.Key,{ok:0,issues:0,other:0,seconds:0,timed:0})
   const row=rows.get(s.Key)
   if(s.Status==='ok')row.ok++
   else if(isIssue(s))row.issues++
   else row.other++
   if(s.Status!=='skipped'){row.timed++;row.seconds+=s.Seconds}
  }
  return rows
 }
 return {maxBytes,isIssue,isDone,sourceIDs,latency,tcp,duration,encode,decode,stats,hourly,outcomes,
  dimensions,metrics,nodeGroup,bandwidth,speedViews,trendIssue}
})()

if(typeof module!=='undefined')module.exports=historyData
