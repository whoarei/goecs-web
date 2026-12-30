// History uses the same /state snapshot as the dashboard. Group and compare
// by IDs, never by mutable names or the current position in a polled list.
const historyView=(()=>{
 let by='date',issues=false,openRow='',expanded=null,visible=[],records=[],pair=null
 let day='',initial=true,compareScroll=0,lastGroups=''
 let sourceLabels=new Map()
 const limits=new Map()
 const esc=value=>escapeHTML(value)
 const icon=key=>'<svg class="icon" aria-hidden="true"><use href="#i-'+key+'"/></svg>'
 const num=n=>n==null?'—':String(n)
 const {isIssue,isDone,sourceIDs,latency:netValue,tcp}=historyData
 const speedValue=n=>n==null?'—':n.toFixed(2)
 const itemCount=n=>t('count.tests',{count:n})
 const duration=steps=>{
  const total=steps.reduce((n,s)=>n+s.Seconds,0)
  return [total>=60?t('time.minutes',{value:Math.floor(total/60)}):'',total%60?t('time.seconds',{value:total%60}):''].filter(Boolean).join(' ')
 }
 function setOptions(select,options,preferred){
  const value=preferred??select.value
  const existing=select.options
  if(existing.length!==options.length||options.some(([v,k],i)=>existing[i].value!==v||existing[i].text!==k)){
   const list=document.createDocumentFragment()
   for(const [v,k] of options)list.append(new Option(k,v))
   select.replaceChildren(list)
  }
  if(options.some(([v])=>v===value))select.value=value
 }
 function localDate(){
  return displayClock.time(new Date()).slice(0,10)
 }
 function sourceName(r){
  if(r.Triggers?.length)return r.Triggers.map(p=>p.Name).join(' + ')
  return r.Source==='手动'?t('history.manual'):t('history.legacy')
 }
 function describeRuns(runs,clock,plans,includeManual=false){
  const current=new Map(plans.map(p=>['plan:'+p.ID,p.Name]))
  const sources=new Map()
  if(includeManual)sources.set('manual',t('history.manual'))
  const rows=runs.map(r=>{
   const keys=sourceIDs(r)
   const source=sourceName(r)
   if(!r.Triggers?.length)sources.set(keys[0],source)
   for(const ref of r.Triggers||[]){
    const id='plan:'+ref.ID
    if(!sources.has(id))sources.set(id,current.get(id)||ref.Name)
   }
   const stamp=clock.time(new Date(r.Start))
   return {r,keys,date:stamp.slice(0,10),time:stamp.slice(11,16),stamp,source}
  })
  // If two plans have the same name, keep their filters distinguishable.
  const count=new Map()
  for(const name of sources.values())count.set(name,(count.get(name)||0)+1)
  for(const [id,name] of sources)if(count.get(name)>1&&id.startsWith('plan:'))sources.set(id,name+' · '+id.slice(5,11))
  return {rows,sources}
 }
 function readRuns(){
  day=localDate()
  const snapshot=describeRuns(state.Runs,displayClock,state.Plans,true)
  records=snapshot.rows
  sourceLabels=snapshot.sources
  if(initial&&records.length&&records[0].date<addDays(day,-6))$('historyDays').value='0'
  initial=false
  setOptions($('historySource'),[['all',t('history.allSources')],...sourceLabels])
  setOptions($('historyItem'),[['all',t('history.allTests')],...Object.entries(names)])
  $('historyZone').textContent=zoneLabel(displayClock.zone)+' · '+displayClock.offset(new Date())
  for(const [id,label] of [
   ['historyDays',t('history.range')],['historySource',t('history.sourceFilter')],
   ['historyItem',t('common.test')],['historyMetric',t('metric.percentile')],
   ['swapRuns',t('compare.swap')]
  ])$(id).setAttribute('aria-label',label)
 }

 function groupTitle(key){
  if(by==='source')return sourceLabels.get(key)
  const date=new Date(key+'T00:00:00Z')
  return date.toLocaleDateString(ui.language,{year:'numeric',month:'short',day:'numeric',weekday:'short',timeZone:'UTC'})
 }
 function renderList(){
  const days=Number($('historyDays').value),source=$('historySource').value,item=$('historyItem').value
  const from=days?addDays(day,1-days):''
  const matches=records.filter(x=>x.date>=from&&(source==='all'||x.keys.includes(source))&&
   (item==='all'||x.r.Steps.some(s=>s.Key===item)))
  const failed=matches.filter(x=>isIssue(x.r))
  visible=issues?failed:matches
  $('historyCount').textContent=matches.length
  $('issueCount').textContent=failed.length
  $('allHistory').setAttribute('aria-pressed',!issues)
  $('failedHistory').setAttribute('aria-pressed',issues)
  for(const b of groupButtons())b.setAttribute('aria-pressed',b.dataset.group===by)
  const count=visible.filter(x=>isDone(x.r)).length
  $('compareRuns').disabled=count<2
  $('manage').disabled=$('exportHistory').disabled=$('analyzeHistory').disabled=!count
  $('historyHead').hidden=!visible.length
  const groups=new Map()
  for(const x of visible){
   const keys=by==='date'?[x.date]:x.keys.filter(k=>source==='all'||source===k)
   for(const key of keys){
    if(!groups.has(key))groups.set(key,[])
    groups.get(key).push(x)
   }
  }
  if(!expanded)expanded=new Set([...groups.keys()].slice(0,visible.length<=5?groups.size:1))
  const makeGroup=([key,rows])=>{
   const opened=expanded.has(key),faults=rows.filter(x=>isIssue(x.r)).length
   const label=t('count.runs',{count:rows.length})+(faults?' · '+t('count.issues',{count:faults}):'')
   let html='<button class=runGroup data-action=fold data-key="'+esc(key)+'" aria-expanded="'+opened+'">'+icon('arrow')+
    '<b>'+esc(groupTitle(key))+'</b><small>'+label+'</small></button>'
   if(opened){
    const limit=limits.get(key)||50
    html+=rows.slice(0,limit).map(x=>runRow(x,key)).join('')
    if(rows.length>limit)html+='<button class="link loadRuns" data-action=more data-key="'+esc(key)+'">'+t('history.more',{count:rows.length-limit})+'</button>'
   }
   return html
  }
  const empty=!records.length?t('history.empty'):issues?t('history.noIssues'):t('history.noMatches')
  const html=[...groups].map(makeGroup).join('')||'<div class="empty muted">'+empty+'</div>'
  const panel=$('historyGroups')
  if(lastGroups!==html){
   const focused=panel.contains(document.activeElement)?document.activeElement:null
   panel.innerHTML=html
   lastGroups=html
   if(focused)[...panel.querySelectorAll('button')].find(b=>b.dataset.action===focused.dataset.action&&b.dataset.key===focused.dataset.key)?.focus({preventScroll:true})
  }
  const merged=by==='source'&&source==='all'&&visible.some(x=>x.keys.length>1)
  $('historySummary').textContent=t('history.total',{count:visible.length})+
   (merged?' · '+t('history.mergeHint'):'')
 }

 function runRow(x,group){
  const {r,source,date,time}=x
  const key=group+'/'+r.ID,opened=key===openRow
  const firstFailure=r.Steps.find(s=>['timeout','error','interrupted','unavailable','partial'].includes(s.Status))
  const sub=[itemCount(r.Steps.length),duration(r.Steps)].filter(Boolean)
  const info=r.Speed?speedView.compact(r,by==='source'?group:$('historySource').value):sub.join(' · ')
  const dateLabel=by==='source'?'<small>'+date.replaceAll('-','/')+'</small>':''
  let status=badge(r.Status)
  if(firstFailure)status+='<small class=issueNote>'+names[firstFailure.Key]+' '+esc(statusLabel(firstFailure.Status))+'</small>'
  if(r.FilesCleared)status+='<small>'+t('history.summaryOnly')+'</small>'
  const values=ops.map(op=>num(netValue(r,op,$('historyMetric').value)))
  const ms=values.map((v,i)=>'<span><span class=netLabel>'+carrier(ops[i])+' </span>'+v+'</span>').join('')
  const html='<button class="runGrid runRow" data-action=expand aria-expanded="'+opened+'" data-key="'+esc(key)+'">'+
   '<span><b>'+time+'</b>'+dateLabel+'</span><span><b>'+esc(source)+'</b><small>'+info+'</small></span><span>'+status+'</span>'+
   '<span class=historyNetworks>'+ms+'</span><span><span class=netLabel>TCP </span>'+esc(r.Success||'—')+'</span>'+icon('arrow')+'</button>'
  return html+(opened?runDetail(x,group):'')
 }
 function previous(x,group){
  const prior=records.slice(records.indexOf(x)+1).filter(v=>isDone(v.r))
  const source=by==='source'?group:$('historySource').value
  if(source!=='all')return prior.find(v=>v.keys.includes(source))
  return prior.find(v=>v.keys.length===x.keys.length&&v.keys.every(k=>x.keys.includes(k)))||
   prior.find(v=>v.keys.some(k=>x.keys.includes(k)))
 }
 function runDetail(x,group){
  const {r}=x,id=esc(r.ID)
  const prev=isDone(r)&&previous(x,group)
  const compareLabel=x.keys[0]==='manual'?t('history.previousManual'):
   x.keys[0]==='legacy'?t('history.previousScheduled'):t('history.previousPlan')
  const compare=prev?'<button class=link data-action=previous data-base="'+esc(prev.r.ID)+'" data-key="'+id+'">'+icon('compare')+' '+compareLabel+'</button>':''
  const note=[x.stamp,displayClock.offset(new Date(r.Start)),itemCount(r.Steps.length),duration(r.Steps),r.Triggers?.length>1?t('history.merged'):'',parameters.metricNote(r)].filter(Boolean).join(' · ')
  return '<div class=historyDetail><div class=row><small>'+note+'</small>'+compare+'</div><div class=historySteps>'+stepSummary(r)+
   '</div><div class=row><button class=link data-action=report data-key="'+id+'">'+
   (r.FilesCleared?t('history.viewSummary'):!isDone(r)?t('history.viewProgress'):t('history.viewReport'))+icon('arrow')+
   '</button>'+(isDone(r)?'<button class="link danger" data-action=clean data-key="'+id+'">'+t('board.delete')+'</button>':'')+'</div></div>'
 }
 // Safe for a read-only file preview. Never bind file IDs to local actions.
 function stepSummary(r){
  return r.Steps.map((s,i)=>{
   const metrics=s.Variant?s:r
   let info=esc(stepDiagnostic(s))
   if(!info&&s.Key==='ping'&&metrics.Ping&&s.Params?.['ping-scope']!=='international')info=ops.map(op=>carrier(op)+' '+num(netValue(metrics,op,'P50'))+' / '+num(netValue(metrics,op,'P95'))).join(' · ')+' (P50 / P95 ms)'
   if(!info&&s.Key==='tcp'&&metrics.Success)info=t('metric.handshake')+' '+esc(metrics.Success)
   info=[parameters.stepNote(r,s,i),info,esc(retryNote(s))].filter(Boolean).join('<br>')
   const report=s.Key==='speed'?speedView.report(r,i):''
   return '<div class=historyStep><b>'+names[s.Key]+'</b><small>'+info+'</small><small>'+(s.Seconds?t('time.seconds',{value:s.Seconds}):'')+'</small>'+badge(s.Status)+'</div>'+report
  }).join('')
 }

 function showComparison(base,target){
  compareScroll=window.scrollY
  pair=[base,target]
  drawHistory()
  window.scrollTo(0,0)
  $('returnHistory').focus({preventScroll:true})
 }
 function metricRow(label,a,b,unit,betterHigher,max,precision=0){
  const format=v=>v==null?'—':v.toFixed(precision)+(unit==='%'?'%':'')
  const delta=a==null||b==null?null:Number((b-a).toFixed(Math.max(precision,2)))
  const change=delta==null?'—':delta===0?t('compare.same'):(delta>0?'+':'−')+(unit==='%'?t('compare.points',{value:Math.abs(delta)}):Math.abs(delta)+' '+unit)
  const cls=!delta?'muted':(delta>0)===betterHigher?'improved':'declined'
  const bars=[a,b].map(v=>'<i style="width:'+((v??0)*100/max)+'%"></i>').join('')
  return '<div class=metricRow><span>'+label+'</span><div class=metricBars aria-hidden=true>'+bars+'</div><span>'+format(a)+'</span><b>'+format(b)+'</b><b class="'+cls+'">'+change+'</b></div>'
 }
 function renderComparison(a,b){
  const metric=$('historyMetric').value
  for(const button of document.querySelectorAll('#historyCompare [data-metric]'))button.setAttribute('aria-pressed',button.dataset.metric===metric)
  const options=records.filter(x=>isDone(x.r)).map(x=>[x.r.ID,x.stamp+' · '+x.source])
  for(const [i,select] of [$('compareBase'),$('compareTarget')].entries()){
   setOptions(select,options,pair[i])
   for(const option of select.options)option.disabled=option.value===pair[1-i]
  }
  const latency=ops.map(op=>[netValue(a.r,op,metric),netValue(b.r,op,metric)])
  const max=Math.max(1,...latency.flat())*1.05
  let html='<div class="metricRow metricHeading"><span>'+metric+' (ms)</span><span></span><span class=baseColor>'+t('compare.base')+'</span><span class=testColor>'+t('compare.test')+'</span><span>'+t('compare.change')+'</span></div>'
  html+=latency.map(([v,w],i)=>metricRow(carrier(ops[i]),v,w,'ms',false,max)).join('')
  html+=metricRow(t('metric.tcp'),tcp(a.r),tcp(b.r),'%',true,100,2)
  $('compareSpeedControls').hidden=!(a.r.Speed||b.r.Speed)
  if(a.r.Speed||b.r.Speed){
   speedView.filters('compareSpeed',[a.r,b.r],state.Defaults.speed,()=>renderComparison(a,b))
   const {point,caption}=speedView.selection('compareSpeed')
   const speeds=[point(a.r),point(b.r)]
   html+='<p class=muted>'+t('test.speed')+' · '+esc(caption)+'</p>'
   const maxMbps=Math.max(1,...speeds.flatMap(p=>[p?.Download||0,p?.Upload||0]))*1.05
   for(const field of ['Download','Upload']){
    html+=metricRow((field==='Download'?t('metric.download'):t('metric.upload'))+' (Mbps)',speeds[0]?.[field],speeds[1]?.[field],'Mbps',true,maxMbps,2)
   }
  }
  const changes=latency.map(([v,w],i)=>v==null||w==null?null:{op:carrier(ops[i]),v,w,d:Math.abs(v-w)}).filter(Boolean).sort((x,y)=>y.d-x.d)
  const peak=changes[0]
  let note=peak?.d?t('compare.largest',{carrier:peak.op,metric,before:peak.v,after:peak.w}):''
  if(a.r.Speed||b.r.Speed)note+=' '+t('compare.bandwidth')
  note+=' '+t('compare.missing')
  note+=' '+(parameters.metricNote(a.r)||parameters.metricNote(b.r))
  html+='<p class=compareNote>'+note+'</p><h3>'+t('compare.results')+'</h3>'
  html+='<div class="compareStep muted"><span>'+t('common.test')+'</span><span>'+a.stamp+'</span><span>'+b.stamp+'</span></div>'
  const byParams=r=>new Map(r.Steps.map(s=>[parameters.signature(s.Key,s.Params),s]))
  const left=byParams(a.r),right=byParams(b.r)
  const stateFor=s=>s?badge(s.Status):'<span>—</span>'
  for(const [id,s] of new Map([...left,...right])){
   const params=parameters.recorded(s)
   const detail=params?'<br><small>'+esc(params)+'</small>':''
   html+='<div class=compareStep><span>'+names[s.Key]+detail+'</span>'+stateFor(left.get(id))+stateFor(right.get(id))+'</div>'
  }
  $('comparisonResult').innerHTML=html
 }
 const groupButtons=()=>document.querySelectorAll('#historyPage [data-group]')
 function drawHistory(){
  if(pair){
   const [a,b]=pair.map(id=>records.find(x=>x.r.ID===id))
   if(a&&b)renderComparison(a,b)
   else pair=null
  }
  $('historyPanel').hidden=!!pair
  $('historyCompare').hidden=!pair
  if(!pair)renderList()
 }
 function regroup(){
  expanded=null
  limits.clear()
  openRow=''
  drawHistory()
 }
 function onGroupClick(ev){
  const button=ev.target.closest('button[data-action]')
  if(!button)return
  const {action,key,base}=button.dataset
  switch(action){
   case 'fold': if(expanded.has(key))expanded.delete(key);else expanded.add(key);break
   case 'expand': openRow=openRow===key?'':key;break
   case 'more': limits.set(key,(limits.get(key)||50)+50);break
   case 'previous':showComparison(base,key);return
   case 'report':selectedRunID=key;navigate('dashboard',{detail:true});return
   case 'clean':openCleanup(key);return
  }
  renderList()
 }

 function issueText({start,step,failed,count}){
  const at=displayClock.time(new Date(step.Failure?.At||start))
  const title=names[step.Key]+' · '+at
  const cause=failed?stepDiagnostic(step)||statusLabel(step.Status):t('retry.noReading')
  const reason=[count>1?t('retry.latest',{number:count}):'',cause,retryNote(step)].filter(Boolean).join(' · ')
  return {title,reason}
 }
 // Charts share scales, gap handling and keyboard/pointer inspection. Analysis
 // can supply a wider plot and labels for hourly buckets instead of run times.
 function graph(host,runs,series,unit,caption,empty,options={}){
  const {width=532,height=188,tick=stamp,describe,detail}=options
  const values=series.map(s=>runs.map(s.get))
  const last=runs.findLastIndex((_,i)=>values.some(row=>row[i]!=null))
  const issues=runs.map(r=>options.issue?.(r))
  const failures=issues.reduce((n,issue)=>n+(issue?.count||0),0)
  if(last<0&&!failures){
   host.innerHTML='<p class="empty muted">'+esc(empty)+'</p>'
   return
  }
  let max=1
  for(const row of values)for(const v of row)if(v!=null&&v>max)max=v
  const unitStep=10**Math.floor(Math.log10(max/4))
  const step=[1,1.5,2,2.5,3,4,5,6,8,10].find(n=>4*n*unitStep>=max)
  const top=unit==='%'?100:step*unitStep*4
  const margin=width<480?40:52,left=margin,right=width-margin,bottom=height-36-(failures?16:0)
  const x=i=>runs.length===1?width/2:Math.round((left+(right-left)*i/(runs.length-1))*100)/100
  const y=v=>Math.round((bottom-(bottom-18)*v/top)*100)/100
  const fmt=n=>n==null?'—':(unit==='Mbps'?speedValue(n):Number(n.toFixed(2)))+(unit==='%'?'':' ')+unit
  let svg='<svg class="trendPlot" role=slider tabindex="0" aria-label="'+esc(caption)+'" aria-valuemin="1" aria-valuemax="'+runs.length+'" viewBox="0 0 '+width+' '+height+'">'
  for(let i=0;last>=0&&i<=4;i++){
   const v=top*i/4
   svg+='<path stroke="#e3ebef" d="M'+left+' '+y(v)+'H'+right+'"/><text x="'+(left-8)+'" y="'+(y(v)+4)+'" text-anchor=end>'+Number(v.toFixed(3))+'</text>'
  }
  series.forEach(({color,label},j)=>{
   let path='',dots=''
   values[j].forEach((value,i)=>{
    if(value==null)return
    const connected=i&&values[j][i-1]!=null
    path+=(connected?'L':'M')+x(i)+' '+y(value)
    if(runs.length<=width/9) dots+='<circle fill="'+color+'" cx="'+x(i)+'" cy="'+y(value)+'" r="4"><title>'+esc(tick(runs[i])+' · '+label+' '+fmt(value))+'</title></circle>'
    else if(!connected&&values[j][i+1]==null)path+='h0.1'
   })
   svg+='<path fill="none" stroke="'+color+'" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" d="'+path+'"/>'+dots
  })
  if(last<0)svg+='<text x="'+width/2+'" y="'+bottom/2+'" text-anchor="middle">'+esc(t('analysis.noReadings'))+'</text>'
  // Draw failures in a separate lane below the zero gridline. No data value
  // is synthesized and the path above remains broken at a missing reading.
  const spacing=(right-left)/Math.max(1,runs.length-1)
  const dense=spacing<12
  const hit=Math.min(spacing,22),barWidth=Math.min(spacing,5)
  issues.forEach((issue,i)=>{
   if(!issue)return
   svg+='<g class="trendFault" data-index="'+i+'" aria-hidden="true" transform="translate('+x(i)+' '+(bottom+11)+')">'+
    '<rect x="'+(-hit/2)+'" y="-9" width="'+hit+'" height="18" fill="transparent"/>'+
    (dense?'<rect x="'+(-barWidth/2)+'" y="-5" width="'+barWidth+'" height="10" rx="2" fill="currentColor"/>':
     '<circle r="7" fill="currentColor"/><path d="M0 -3.5V0 M0 3v.1" stroke="white" stroke-linecap="round" stroke-width="1.8"/>')+'</g>'
  })
  const count=Math.min(runs.length,runs.length<5?2:Math.max(2,Math.floor(width/150)))
  const ticks=options.ticks||Array.from({length:count},(_,i)=>count===1?0:Math.round(i*(runs.length-1)/(count-1)))
  for(const i of ticks){
   const tx=options.ticks?x(i):Math.max(52,Math.min(width-52,x(i)))
   svg+='<text x="'+tx+'" y="'+(height-10)+'" text-anchor="middle">'+esc(tick(runs[i]))+'</text>'
  }
  svg+='<g class="readoutLine" pointer-events="none" visibility="hidden"><path d="M0 15V'+(bottom+1)+'" stroke="#617687" stroke-dasharray="3 3"/>'+
   series.map(s=>'<circle fill="'+s.color+'" r="5"/>').join('')+'</g>'
  const legend=series.map(s=>'<span><i style="background:'+s.color+'"></i>'+esc(s.label)+' <b></b></span>').join('')
  const warning=failures?'<span class=trendFaultKey>'+esc(t('retry.issues',{number:failures}))+'</span>':''
  host.innerHTML=(describe?'':'<p class=muted>'+esc(caption)+'</p>')+'<div class=trendChart>'+svg+'</svg><div class=trendTooltip hidden><strong></strong><span></span></div></div><div class=trendLegend>'+legend+warning+'</div><small class=trendTime></small>'
  const chart=host.querySelector('svg'),labels=host.querySelectorAll('.trendLegend b'),when=host.querySelector('.trendTime'),line=host.querySelector('.readoutLine')
  const tip=host.querySelector('.trendTooltip')
  let current=0
  function showAt(i,active=true){
   current=Math.max(0,Math.min(runs.length-1,i))
   const r=runs[current]
   line.setAttribute('visibility',active?'visible':'hidden')
   line.setAttribute('transform','translate('+x(current)+' 0)')
   when.textContent=describe?describe(r,current):tick(r)+' · '+(current===runs.length-1?t('metric.latest'):t('metric.sample',{count:current+1}))
   if(options.note)when.textContent+=' · '+options.note(r)
   labels.forEach((b,j)=>{
    const v=values[j][current],dot=line.children[j+1]
    dot.setAttribute('display',v==null?'none':'inline')
    if(v!=null)dot.setAttribute('cy',y(v))
    b.textContent=fmt(v)+(detail?detail(r,j):'')
   })
   const problem=issues[current]&&issueText(issues[current])
   tip.hidden=!problem||!active
   if(problem){
    if(!active)when.textContent+=' · '+problem.reason
    if(active){
     const pct=x(current)/width*100
     tip.style.left=pct+'%'
     tip.style.transform='translateX(-'+pct+'%)'
     tip.querySelector('strong').textContent=problem.title
     tip.querySelector('span').textContent=problem.reason
    }
   }
   when.classList.toggle('hasFault',!!problem)
   chart.setAttribute('aria-valuenow',current+1)
   const accessible=problem&&active?[when.textContent,problem.title,problem.reason]:[when.textContent]
   chart.setAttribute('aria-valuetext',[...accessible,...series.map((s,j)=>s.label+' '+labels[j].textContent)].join(', '))
   options.onSample?.(r)
  }
  chart.onpointermove=chart.onpointerdown=event=>{
   const marker=event.target.closest('.trendFault')
   if(marker){showAt(Number(marker.dataset.index));return}
   const point=new DOMPoint(event.clientX,event.clientY).matrixTransform(chart.getScreenCTM().inverse())
   showAt(Math.round((point.x-left)/(right-left)*(runs.length-1)))
  }
  chart.onkeydown=e=>{
   const next={ArrowRight:current+1,ArrowLeft:current-1,Home:0,End:runs.length-1}[e.key]
   if(next!=null){e.preventDefault();showAt(next)}
  }
  chart.onpointerleave=event=>{
   if(event.pointerType==='touch')return
   if(describe)tip.hidden=true
   else showAt(runs.length-1,false)
  }
  const initial=Number.isInteger(options.selectedPoint)?options.selectedPoint:last>=0?last:issues.findLastIndex(Boolean)
  showAt(describe?initial:runs.length-1,!!describe)
 }
 function drawTrends(){
  const ping=state.Runs.filter(r=>r.Ping||historyData.trendIssue(r,'ping')).slice(0,36).reverse()
  graph($('trend'),ping,ops.map((op,i)=>({label:carrier(op),color:colors[i],get:r=>netValue(r,op,'P50')})),'ms',
   t('metric.pingTrend',{count:ping.length}),
   t('metric.noPing'),{issue:r=>historyData.trendIssue(r,'ping')})
  const runs=state.Runs.filter(r=>r.Speed||historyData.trendIssue(r,'speed')).slice(0,36).reverse()
  $('speedControls').hidden=!runs.length
  speedView.filters('speed',runs,state.Defaults.speed,drawTrends)
  const {point,caption}=speedView.selection('speed')
  const series=[
   {label:t('metric.download'),color:colors[0],get:r=>point(r)?.Download},
   {label:t('metric.upload'),color:colors[1],get:r=>point(r)?.Upload}
  ]
  graph($('speedTrend'),runs,series,'Mbps',
   caption+' · '+t('metric.speedTrend',{count:runs.length}),
   t(runs.length?'analysis.noReadings':'metric.noSpeed'),{issue:r=>historyData.trendIssue(r,'speed')})
 }

 function init(){
  $('historyGroups').onclick=onGroupClick
  $('manage').onclick=()=>openCleanup(null,visible.map(x=>x.r))
  $('exportHistory').onclick=()=>analysisView.exportHistory(visible.map(x=>x.r))
  $('analyzeHistory').onclick=()=>analysisView.analyze(visible.map(x=>x.r))
  $('allHistory').onclick=()=>{issues=false;regroup()}
  $('failedHistory').onclick=()=>{issues=true;regroup()}
  for(const b of groupButtons())b.onclick=()=>{by=b.dataset.group;regroup()}
  for(const k of ['historyDays','historySource','historyItem'])$(k).onchange=regroup
  $('historyMetric').onchange=renderList
  $('compareRuns').onclick=()=>{
   const pool=visible.filter(x=>isDone(x.r))
   const latest=pool[0]
   const prior=pool.slice(1).find(x=>x.keys.length===latest.keys.length&&x.keys.every(k=>latest.keys.includes(k)))||pool[1]
   if(prior)showComparison(prior.r.ID,latest.r.ID)
  }
  $('returnHistory').onclick=()=>{pair=null;drawHistory();window.scrollTo(0,compareScroll)}
  $('swapRuns').onclick=()=>{pair.reverse();drawHistory()}
  for(const [i,select] of [$('compareBase'),$('compareTarget')].entries())select.onchange=()=>{pair[i]=select.value;drawHistory()}
  for(const b of document.querySelectorAll('#historyCompare [data-metric]'))b.onclick=()=>{$('historyMetric').value=b.dataset.metric;drawHistory()}
  $('toTrends').onclick=()=>{navigate('dashboard');window.scrollTo(0,0)}
  setInterval(()=>{if(page==='history'&&state.Settings&&localDate()!==day){readRuns();regroup()}},30000)
 }
 function render(){
  if(page==='history'){readRuns();drawHistory()}
  if(page==='dashboard')drawTrends()
 }
 return {init,render,setOptions,graph,stepSummary,sourceName,describeRuns}
})()
