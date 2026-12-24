// Selection is local to this tab. Only IDs from the system dataset may
// follow /state updates. An imported file has its own independent selection.
const analysisView=(()=>{
 const {isDone,isIssue,latency,tcp,duration,stats}=historyData
 const {setOptions,sourceName,describeRuns}=historyView
 let selected=null,imported=null,runs=[],metric='',hourly=false,chartWidth=0
 let sample=null,lastView=null
 const selectedIDs=rows=>new Set(rows.map(r=>r.ID))
 const time=r=>displayClock.time(new Date(r.Start))
 const number=n=>n==null?'—':String(Number(n.toFixed(2)))
 const percent=n=>number(n)+'%'
 const finished=()=>state.Runs.filter(isDone)
 const sourceRuns=()=>imported?imported.runs:finished()

 function download(rows,clock){
  const blob=new Blob([historyData.encode(rows,clock.zone)],{type:'application/json'})
  if(blob.size>historyData.maxBytes){
   $('pickerError').textContent=t('picker.large')
   $('pickerError').hidden=false
   return false
  }
  const a=document.createElement('a')
  a.href=URL.createObjectURL(blob)
  a.download='goecs-history-'+clock.time(new Date()).replace(/[-: ]/g,'')+'-'+rows.length+'.json'
  a.click()
  setTimeout(()=>URL.revokeObjectURL(a.href),1000)
  return true
 }
 async function importFile(file){
  const error=$('importError')
  ui.message(error)
  if(!file)return
  $('importHistory').disabled=true
  try{
   if(file.size>historyData.maxBytes)throw Error('size')
   const records=historyData.decode(await file.text(),names)
   imported={name:file.name,runs:records,selected:null}
   resetChart()
   render()
  }catch(e){
   const messages={
    size:()=>t('analysis.large'),
    version:()=>t('analysis.version'),
    duplicate:()=>t('analysis.duplicate'),
    empty:()=>t('analysis.emptyFile'),
    record:()=>t('analysis.invalidFile')
   }
   ui.message(error,Object.hasOwn(messages,e.message)?messages[e.message]:()=>t('analysis.fileError'))
  }finally{$('importHistory').disabled=false}
 }

 // Freeze the candidate list while the picker is open. A newly finished
 // schedule must never change which runs will be downloaded or analyzed.
 function pick(input,{scope,selection}){
  const dialog=$('historyPicker'),clock=displayClock
  const exporting=!!scope,range=$('pickRange')
  const {rows:candidates,sources}=describeRuns(input,clock,!exporting&&imported?[]:state.Plans)
  candidates.sort((a,b)=>Date.parse(b.r.Start)-Date.parse(a.r.Start))
  const items=new Set(input.flatMap(r=>r.Steps.map(s=>s.Key)))
  const marked=new Set(selection||candidates.map(x=>x.r.ID))
  let matches=[],limit=100
  const from=$('pickFrom'),until=$('pickUntil'),source=$('pickSource'),item=$('pickItem')
  const all=$('pickAll'),list=$('datasetRows'),apply=$('applyPick')
  $('exportRange').hidden=!exporting||scope.size===candidates.length
  if(exporting)setOptions(range,[
   ['current',t('picker.current',{count:scope.size})],
   ['all',t('picker.all',{count:candidates.length})]
  ],'current')
  $('pickerTitle').textContent=exporting?t('history.export'):t('picker.choose')
  $('pickerZone').textContent=clock.zone
  $('pickerScope').textContent=exporting?
   t('picker.exportHint'):
   t('picker.analyzeHint')
  apply.textContent=exporting?t('picker.export'):t('picker.apply')
  setOptions(source,[['',t('history.allSources')],...sources],'')
  setOptions(item,[['',t('history.allTests')],...[...items].map(k=>[k,names[k]])],'')
  function updateCount(){
   $('pickerError').hidden=true
   const count=matches.reduce((n,x)=>n+Number(marked.has(x.r.ID)),0)
   all.checked=count>0&&count===matches.length
   all.indeterminate=count>0&&count<matches.length
   all.disabled=!matches.length
   $('datasetCount').textContent=t('picker.selected',{count,total:matches.length})
   apply.disabled=!count
  }
  function drawList(){
   const html=matches.slice(0,limit).map(({r,stamp,source},i)=>{
    const tests=[...new Set(r.Steps.map(s=>names[s.Key]))].join(' · ')
    return '<label><input type=checkbox value="'+i+'" '+(marked.has(r.ID)?'checked':'')+'><span>'+stamp+
     '</span><span>'+escapeHTML(source)+'<small>'+tests+'</small></span>'+badge(r.Status)+'</label>'
   }).join('')
   const invalid=from.value&&until.value&&from.value>until.value
   const empty=invalid?t('picker.invalidDates'):t('history.noMatches')
   list.innerHTML=html||'<p class=empty>'+empty+'</p>'
   if(matches.length>limit)list.insertAdjacentHTML('beforeend','<button class=link>'+t('picker.more')+' · '+(matches.length-limit)+'</button>')
   updateCount()
  }
  function filter(){
   matches=candidates.filter(({r,keys,date})=>{
    return (!exporting||range.value==='all'||scope.has(r.ID))&&date>=from.value&&(!until.value||date<=until.value)&&(!source.value||keys.includes(source.value))&&
     (!item.value||r.Steps.some(s=>s.Key===item.value))
   })
   list.scrollTop=0
   limit=100
   drawList()
  }
  function reset(){
   from.value=until.value=source.value=item.value=''
   filter()
  }
  reset()
  for(const el of [range,from,until,source,item])el.onchange=filter
  $('resetPick').onclick=reset
  function toggle(id,checked){
   if(checked)marked.add(id)
   else marked.delete(id)
  }
  all.onchange=()=>{
   for(const x of matches)toggle(x.r.ID,all.checked)
   drawList()
  }
  list.onchange=e=>{toggle(matches[e.target.value].r.ID,e.target.checked);updateCount()}
  list.onclick=e=>{if(e.target.closest('button')){limit+=100;drawList()}}
  apply.onclick=()=>{
   const rows=matches.filter(x=>marked.has(x.r.ID)).map(x=>x.r)
   if(!rows.length)return
   if(exporting){
    if(!download(rows,clock))return
   }else{
    if(imported)imported.selected=selectedIDs(rows)
    else selected=selectedIDs(rows)
    render()
   }
   dialog.close()
  }
  dialog.onclose=()=>{
   list.replaceChildren()
   list.onchange=list.onclick=apply.onclick=all.onchange=$('resetPick').onclick=null
   for(const el of [range,from,until,source,item])el.onchange=null
   dialog.onclose=null
  }
  dialog.showModal()
 }

 function showTotals(available){
  const n=runs.length,ok=runs.filter(r=>r.Status==='ok').length,issues=runs.filter(isIssue).length
  const canceled=n-ok-issues
  const elapsed=stats(runs.map(duration)).mean
  const totals=[
   [t('analysis.selected'),n,' / '+available],
   [t('analysis.completed'),percent(100*ok/n),''],
   [t('analysis.issues'),issues,canceled?t('analysis.canceled',{count:canceled}):''],
   [t('analysis.meanDuration'),number(elapsed),elapsed==null?'':t('time.s')]
  ]
  $('analysisTotals').innerHTML=totals.map(([label,value,note])=>
   '<div><small>'+label+'</small><strong>'+value+'</strong> <small>'+note+'</small></div>').join('')
 }

 function showOutcomes(){
  const labels=[t('status.ok'),t('history.issues'),t('analysis.skipped')]
  const cols=['#099581','#d78932','#9caebb']
  $('outcomeLegend').innerHTML=labels.map((label,i)=>'<span><i style="background:'+cols[i]+'"></i>'+label+'</span>').join('')
  let html='<table><thead><tr><th>'+t('analysis.test')+'</th><th>'+t('analysis.results')+'</th>'+
   labels.map(s=>'<th>'+s+'</th>').join('')+'<th>'+t('analysis.meanSeconds')+'</th></tr></thead><tbody>'
  for(const [key,row] of historyData.outcomes(runs)){
   const counts=[row.ok,row.issues,row.other],total=row.ok+row.issues+row.other
   const bars=counts.map((n,i)=>'<i style="background:'+cols[i]+';width:'+100*n/total+'%"></i>').join('')
   html+='<tr><th scope=row>'+names[key]+'</th><td><div class=outcomeBar>'+bars+'</div></td>'+
   counts.map((n,i)=>'<td data-label="'+labels[i]+'">'+n+'</td>').join('')+
   '<td data-label="'+t('analysis.meanSeconds')+'">'+number(row.timed?row.seconds/row.timed:null)+'</td></tr>'
  }
  $('analysisOutcomes').innerHTML=html+'</tbody></table>'
 }

 function showStats(series,unit){
  const headings=[t('analysis.metric')+' ('+unit+')',t('analysis.valid'),t('analysis.min'),t('analysis.median'),t('analysis.mean'),t('analysis.max')]
  const values=series.map(({label,get,color})=>{
   const s=stats(runs.map(get))
   return ['<i style="background:'+color+'"></i>'+label,s.n+' / '+runs.length,...[s.min,s.median,s.mean,s.max].map(number)]
  })
  // On narrow screens give each series a column, keeping all numbers visible.
  const table=[headings,...values]
  const [head,...body]=chartWidth<480?headings.map((_,i)=>table.map(row=>row[i])):table
  $('analysisStats').innerHTML='<table><thead><tr>'+head.map(h=>'<th>'+h+'</th>').join('')+'</tr></thead><tbody>'+
   body.map(([label,...row])=>'<tr><th scope=row>'+label+'</th>'+row.map(n=>'<td>'+n+'</td>').join('')+'</tr>').join('')+'</tbody></table>'
 }

 const seriesButtons=()=>document.querySelectorAll('#analysisPage [data-series]')
 const periodButtons=()=>document.querySelectorAll('#analysisPage [data-period]')
 function seriesFor(key){
  const percentile=$('analysisMetric').value
  if(key==='ping')return ops.map((op,i)=>({label:carrier(op),color:colors[i],get:r=>latency(r,op,percentile)}))
  if(key==='speed'){
   const {point}=speedView.selection('analysis')
   return [
    {label:t('metric.download'),color:colors[0],get:r=>point(r)?.Download},
    {label:t('metric.upload'),color:colors[1],get:r=>point(r)?.Upload}
   ]
  }
  if(key==='tcp')return [{label:t('metric.success'),color:colors[0],get:tcp}]
  return [{label:t('analysis.duration'),color:colors[0],get:duration}]
 }
 function showSample(r){
  if(sample===r)return
  sample=r
  $('sampleDetails').hidden=!r
  $('sampleStatus').innerHTML=r?badge(r.Status):''
  $('sampleSteps').innerHTML=r&&$('sampleDetails').open?historyView.stepSummary(r):''
 }
 function drawChart(keepPosition=false){
  if(!runs.length||page!=='analysis')return
  const selectedPoint=keepPosition?Number($('analysisTrend').querySelector('[aria-valuenow]')?.getAttribute('aria-valuenow'))-1:NaN
  showSample(null)
  const host=$('analysisTrend'),series=seriesFor(metric)
  const unit={ping:'ms',speed:'Mbps',tcp:'%',duration:t('time.s')}[metric]
  for(const button of seriesButtons())button.setAttribute('aria-pressed',button.dataset.series===metric)
  for(const button of periodButtons())button.setAttribute('aria-pressed',(button.dataset.period==='hour')===hourly)
  $('analysisMetric').hidden=metric!=='ping'
  $('analysisControls').hidden=metric!=='speed'
  const caption=document.querySelector('#analysisPage [data-series][aria-pressed=true]').textContent+
   (metric==='ping'?' '+$('analysisMetric').value:metric==='speed'?' · '+speedView.selection('analysis').caption:'')+' ('+unit+')'
  const note=hourly?t('analysis.hourly'):
   t('analysis.chronological')
  $('analysisNote').textContent=caption+' · '+note
  const hourLabel=b=>String(b.hour).padStart(2,'0')+':00'
  const samples=hourly?historyData.hourly(runs,series,displayClock,metric):runs
  const lines=hourly?series.map((s,i)=>({...s,get:b=>b.readings[i].median})):series
  chartWidth=host.clientWidth
  historyView.graph(host,samples,lines,unit,caption,t('analysis.noReadings'),{
   selectedPoint,
   issue:hourly?b=>b.issue:r=>historyData.trendIssue(r,metric),
   width:Math.max(260,chartWidth),height:chartWidth>600?252:206,
   ticks:hourly?(chartWidth>=540?[0,4,8,12,16,20,23]:[0,6,12,18,23]):undefined,
   onSample:hourly?null:showSample,
   tick:hourly?hourLabel:stamp,
   describe:hourly?b=>hourLabel(b)+' – '+hourLabel(b).slice(0,3)+'59 · '+t('count.runs',{count:b.n}):
    (r,i)=>time(r)+' · '+sourceName(r)+' · '+(i+1)+' / '+runs.length,
   detail:hourly?(b,j)=>' ('+t('analysis.validCount',{count:b.readings[j].n})+')':(r,j)=>{
    if(metric!=='ping'||!r.Ping?.[ops[j]])return ''
    const p=r.Ping[ops[j]]
    return t('analysis.readings',{valid:p.Count,missing:p.Missing})
   }
  })
  showStats(series,unit)
  const noteText=metric==='duration'?t('analysis.durationNote'):
   metric==='speed'?t('analysis.speedNote'):
   metric==='ping'?t('analysis.pingNote'):''
  const variants=metric!=='duration'&&runs.some(r=>r.Steps.some(s=>s.Variant&&s.Key===metric))
  $('analysisCaveat').textContent=[t('analysis.statsNote'),noteText,
   variants?t('analysis.variants'):''].filter(Boolean).join(' ')
 }

 function resetChart(){
  metric=''
  $('analysisNode').value=''
  delete $('analysisControls').dataset.initial
  ui.message($('importError'))
 }
 function render(){
  if(page!=='analysis')return
  const all=sourceRuns(),ids=imported?imported.selected:selected
  // Finished summaries are immutable. Do not reset the inspected point, or
  // regroup a large file, when a background poll only changed an active run.
  const lang=ui.language
  const sameData=lastView&&lastView.ids===ids&&lastView.file===imported&&lastView.clock===displayClock&&
   (imported||all.length===lastView.keys.length&&all.every((r,i)=>r.ID===lastView.keys[i]))
  if(sameData&&lastView.lang===lang)return
  lastView={ids,file:imported,clock:displayClock,lang,keys:imported?null:all.map(r=>r.ID)}
  runs=all.filter(r=>!ids||ids.has(r.ID)).sort((a,b)=>Date.parse(a.Start)-Date.parse(b.Start))
  $('datasetName').textContent=imported?t('analysis.imported',{file:imported.name}):t('analysis.system')
  $('useSystem').hidden=!imported
  $('exportAnalysis').hidden=!!imported
  $('exportAnalysis').disabled=!runs.length
  $('chooseRuns').disabled=!all.length
  $('analysisRange').textContent=(runs.length?time(runs[0])+(runs.length>1?' – '+time(runs.at(-1)):'')+' · ':'')+displayClock.zone
  $('analysisTotals').hidden=$('analysisResults').hidden=!runs.length
  $('analysisEmpty').hidden=!!runs.length
  if(!runs.length){
   showSample(null)
   $('analysisTrend').replaceChildren()
   $('analysisEmpty').querySelector('h2').textContent=all.length?t('analysis.removed'):t('analysis.empty')
   $('analysisEmpty').querySelector('p').textContent=all.length?t('analysis.reselect'):
    t('analysis.hint')
   return
  }
  showTotals(all.length)
  showOutcomes()
  $('analysisMetric').setAttribute('aria-label',t('metric.percentile'))
  speedView.filters('analysis',runs,state.Defaults.speed,()=>drawChart())
  const available=[]
  for(const button of seriesButtons()){
   const key=button.dataset.series
   const valid=key==='duration'||runs.some(r=>historyData.trendIssue(r,key))||
    (key==='speed'?runs.some(r=>r.Speed):seriesFor(key).some(s=>runs.some(r=>s.get(r)!=null)))
   button.disabled=!valid
   if(valid)available.push(key)
  }
  if(!available.includes(metric))metric=available[0]||'duration'
  drawChart(!!sameData)
 }
 function analyze(rows){
  imported=null
  selected=selectedIDs(rows.filter(isDone))
  resetChart()
  $('analysisMetric').value=$('historyMetric').value
  navigate('analysis')
 }
 function exportHistory(rows){
  pick(finished(),{scope:selectedIDs(rows.filter(isDone))})
 }
 function init(){
  $('chooseRuns').onclick=()=>pick(sourceRuns(),{selection:imported?imported.selected:selected})
  $('exportAnalysis').onclick=()=>exportHistory(runs)
  $('cancelPick').onclick=()=>$('historyPicker').close()
  $('importHistory').onclick=()=>$('importFile').click()
  $('importFile').onchange=e=>{
   importFile(e.target.files[0])
   e.target.value=''
  }
  $('useSystem').onclick=()=>{imported=null;resetChart();render()}
  for(const b of seriesButtons())b.onclick=()=>{metric=b.dataset.series;drawChart()}
  for(const b of periodButtons())b.onclick=()=>{hourly=b.dataset.period==='hour';drawChart()}
  $('analysisMetric').onchange=()=>drawChart()
  $('sampleDetails').ontoggle=()=>{
   $('sampleSteps').innerHTML=sample&&$('sampleDetails').open?historyView.stepSummary(sample):''
  }
  new ResizeObserver(()=>{
   if($('analysisTrend').clientWidth!==chartWidth)drawChart(true)
  }).observe($('analysisTrend'))
 }
 return {init,render,analyze,exportHistory}
})()
