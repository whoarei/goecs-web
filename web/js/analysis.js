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
   $('pickerError').textContent=t('所选记录超过 32 MiB，请按日期分批导出。','Selection exceeds 32 MiB. Export smaller date ranges.')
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
  error.textContent=''
  if(!file)return
  $('importHistory').disabled=true
  try{
   if(file.size>historyData.maxBytes)throw Error('size')
   const records=historyData.decode(await file.text(),namesZH)
   imported={name:file.name,runs:records,selected:null}
   resetChart()
   render()
  }catch(e){
   const errors={
    size:t('文件超过 32 MiB，请分批导出。','File exceeds 32 MiB. Export smaller batches.'),
    version:t('不支持该历史文件版本。','Unsupported history file version.'),
    duplicate:t('文件含有重复的测评 ID。','Duplicate run IDs in this file.'),
    empty:t('文件中没有测评记录。','No runs in this file.'),
    record:t('文件包含未结束或格式错误的记录。','The file has unfinished or invalid runs.')
   }
   error.textContent=Object.hasOwn(errors,e.message)?errors[e.message]:
    t('无法读取该文件，请选择 GoECS Web 导出的测评历史 JSON。','Select a valid history JSON exported by GoECS Web.')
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
   ['current',t('当前所选 · '+scope.size+' 条','Current selection · '+scope.size)],
   ['all',t('全部历史 · '+candidates.length+' 条','All history · '+candidates.length)]
  ],'current')
  $('pickerTitle').textContent=exporting?t('导出测评历史','Export history'):t('选择分析记录','Select runs for analysis')
  $('pickerZone').textContent=clock.zone
  $('pickerScope').textContent=exporting?
   t('导出当前范围内已结束的测评，含来源、项目、参数和读数。JSON 不含原始报告和日志，分享前请检查计划名与节点名。','Export finished runs in this selection with sources, tests, parameters and readings. JSON excludes reports and logs. Check schedule and node names before sharing.'):
   t('仅分析筛选范围内勾选的记录。运行中的测评已排除。','Only checked matches are included. Running tests are excluded.')
  apply.textContent=exporting?t('导出 JSON','Export JSON'):t('应用选择','Apply selection')
  setOptions(source,[['',t('全部来源','All sources')],...sources],'')
  setOptions(item,[['',t('全部项目','All tests')],...[...items].map(k=>[k,names[k]])],'')
  function updateCount(){
   $('pickerError').hidden=true
   const count=matches.reduce((n,x)=>n+Number(marked.has(x.r.ID)),0)
   all.checked=count>0&&count===matches.length
   all.indeterminate=count>0&&count<matches.length
   all.disabled=!matches.length
   $('datasetCount').textContent=t('已选 '+count+' / '+matches.length+' 条',count+' / '+matches.length+' selected')
   apply.disabled=!count
  }
  function drawList(){
   const html=matches.slice(0,limit).map(({r,stamp,source},i)=>{
    const tests=[...new Set(r.Steps.map(s=>names[s.Key]))].join(' · ')
    return '<label><input type=checkbox value="'+i+'" '+(marked.has(r.ID)?'checked':'')+'><span>'+stamp+
     '</span><span>'+escapeHTML(source)+'<small>'+tests+'</small></span>'+badge(r.Status)+'</label>'
   }).join('')
   const invalid=from.value&&until.value&&from.value>until.value
   const empty=invalid?t('开始日期不能晚于结束日期','Start date must precede or equal end date'):t('没有匹配的测评','No matching runs')
   list.innerHTML=html||'<p class=empty>'+empty+'</p>'
   if(matches.length>limit)list.insertAdjacentHTML('beforeend','<button class=link>'+t('显示更多','Show more')+' · '+(matches.length-limit)+'</button>')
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
   [t('所选测评','Selected runs'),n,' / '+available],
   [t('整轮完成率','Fully completed'),percent(100*ok/n),''],
   [t('异常测评','Runs with issues'),issues,canceled?t('另有 '+canceled+' 次取消',canceled+' canceled'):''],
   [t('平均耗时','Mean duration'),number(elapsed),elapsed==null?'':t('秒','s')]
  ]
  $('analysisTotals').innerHTML=totals.map(([label,value,note])=>
   '<div><small>'+label+'</small><strong>'+value+'</strong> <small>'+note+'</small></div>').join('')
 }

 function showOutcomes(){
  const labels=[t('完成','Completed'),t('异常','Issues'),t('取消或跳过','Canceled or skipped')]
  const cols=['#099581','#d78932','#9caebb']
  $('outcomeLegend').innerHTML=labels.map((label,i)=>'<span><i style="background:'+cols[i]+'"></i>'+label+'</span>').join('')
  let html='<table><thead><tr><th>'+t('项目','Test')+'</th><th>'+t('执行结果','Outcomes')+'</th>'+
   labels.map(s=>'<th>'+s+'</th>').join('')+'<th>'+t('平均耗时 (秒)','Mean (s)')+'</th></tr></thead><tbody>'
  for(const [key,row] of historyData.outcomes(runs)){
   const counts=[row.ok,row.issues,row.other],total=row.ok+row.issues+row.other
   const bars=counts.map((n,i)=>'<i style="background:'+cols[i]+';width:'+100*n/total+'%"></i>').join('')
   html+='<tr><th scope=row>'+names[key]+'</th><td><div class=outcomeBar>'+bars+'</div></td>'+
   counts.map((n,i)=>'<td data-label="'+labels[i]+'">'+n+'</td>').join('')+
   '<td data-label="'+t('平均耗时 (秒)','Mean (s)')+'">'+number(row.timed?row.seconds/row.timed:null)+'</td></tr>'
  }
  $('analysisOutcomes').innerHTML=html+'</tbody></table>'
 }

 function showStats(series,unit){
  const headings=[t('指标','Metric')+' ('+unit+')',t('有效轮次','Valid runs'),t('最小值','Min'),t('中位数','Median'),t('平均值','Mean'),t('最大值','Max')]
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
  const node=$('analysisNode').value,percentile=$('analysisMetric').value
  const speed=r=>node?r.Speed?.Nodes?.[node]:r.Speed
  if(key==='ping')return ops.map((op,i)=>({label:carrier(op),color:colors[i],get:r=>latency(r,op,percentile)}))
  if(key==='speed')return [
   {label:t('下载','Download'),color:colors[0],get:r=>speed(r)?.Download},
   {label:t('上传','Upload'),color:colors[1],get:r=>speed(r)?.Upload}
  ]
  if(key==='tcp')return [{label:t('成功率','Success'),color:colors[0],get:tcp}]
  return [{label:t('耗时','Duration'),color:colors[0],get:duration}]
 }
 function showSample(r){
  if(sample===r)return
  sample=r
  $('sampleDetails').hidden=!r
  $('sampleStatus').innerHTML=r?badge(r.Status):''
  $('sampleSteps').innerHTML=r&&$('sampleDetails').open?historyView.stepSummary(r):''
 }
 function drawChart(){
  if(!runs.length||page!=='analysis')return
  showSample(null)
  const host=$('analysisTrend'),series=seriesFor(metric)
  const unit={ping:'ms',speed:'Mbps',tcp:'%',duration:t('秒','s')}[metric]
  for(const button of seriesButtons())button.setAttribute('aria-pressed',button.dataset.series===metric)
  for(const button of periodButtons())button.setAttribute('aria-pressed',(button.dataset.period==='hour')===hourly)
  $('analysisMetric').hidden=metric!=='ping'
  $('analysisNode').hidden=metric!=='speed'
  const caption=document.querySelector('#analysisPage [data-series][aria-pressed=true]').textContent+
   (metric==='ping'?' '+$('analysisMetric').value:'')+' ('+unit+')'
  const note=hourly?t('按开始时间分组，显示各小时的中位数','Median by local start hour'):
   t('按开始时间排序，等距显示每次测评','Runs in start order, equally spaced')
  $('analysisNote').textContent=caption+' · '+note
  const hourLabel=b=>String(b.hour).padStart(2,'0')+':00'
  const samples=hourly?historyData.hourly(runs,series,displayClock):runs
  const lines=hourly?series.map((s,i)=>({...s,get:b=>b.readings[i].median})):series
  chartWidth=host.clientWidth
  historyView.graph(host,samples,lines,unit,caption,t('所选记录没有这项读数','No readings for this metric'),{
   width:Math.max(260,chartWidth),height:chartWidth>600?252:206,
   ticks:hourly?(chartWidth>=540?[0,4,8,12,16,20,23]:[0,6,12,18,23]):undefined,
   onSample:hourly?null:showSample,
   tick:hourly?hourLabel:stamp,
   describe:hourly?b=>hourLabel(b)+' – '+hourLabel(b).slice(0,3)+'59 · '+b.n+t(' 次测评',' runs'):
    (r,i)=>time(r)+' · '+sourceName(r)+' · '+(i+1)+' / '+runs.length,
   detail:hourly?(b,j)=>' ('+b.readings[j].n+t(' 次',' valid')+')':(r,j)=>{
    if(metric!=='ping'||!r.Ping?.[ops[j]])return ''
    const p=r.Ping[ops[j]]
    return t('（有效 '+p.Count+'，无读数 '+p.Missing+'）',' ('+p.Count+' valid, '+p.Missing+' missing)')
   }
  })
  showStats(series,unit)
  const noteText=metric==='duration'?t('耗时为本轮各项目用时之和。','Duration sums test times per run.'):
   metric==='speed'?t('不同轮次的有效节点可能不同。','Valid nodes may differ by run.'):
   metric==='ping'?t('每轮按国内节点计算分位数，无读数不代表丢包。','Percentiles use China nodes per run. Missing readings do not measure packet loss.'):''
  const variants=metric!=='duration'&&runs.some(r=>r.Steps.some(s=>s.Variant&&s.Key===metric))
  $('analysisCaveat').textContent=[t('表格按有效轮次统计，缺失值不计入。','Table statistics exclude missing readings.'),noteText,
   variants?t('同一轮有多组参数时取首组，Ping 取首组国内节点。','For multiple variants, only the first is used (first China test for Ping).'):''].filter(Boolean).join(' ')
 }

 function resetChart(){
  metric=''
  $('analysisNode').value=''
  $('importError').textContent=''
 }
 function render(){
  if(page!=='analysis')return
  const all=sourceRuns(),ids=imported?imported.selected:selected
  // Finished summaries are immutable. Do not reset the inspected point, or
  // regroup a large file, when a background poll only changed an active run.
  const lang=state.Settings.Language
  if(lastView&&lastView.ids===ids&&lastView.file===imported&&lastView.clock===displayClock&&lastView.lang===lang&&
   (imported||all.length===lastView.keys.length&&all.every((r,i)=>r.ID===lastView.keys[i])))return
  lastView={ids,file:imported,clock:displayClock,lang,keys:imported?null:all.map(r=>r.ID)}
  runs=all.filter(r=>!ids||ids.has(r.ID)).sort((a,b)=>Date.parse(a.Start)-Date.parse(b.Start))
  $('datasetName').textContent=imported?t('已导入 · ','Imported · ')+imported.name:t('当前系统','System history')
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
   $('analysisEmpty').querySelector('h2').textContent=all.length?t('所选记录已移除','Selected runs were removed'):t('暂无已结束的测评','No finished runs')
   $('analysisEmpty').querySelector('p').textContent=all.length?t('请重新选择记录。','Choose another selection.'):
    t('可以导入一份历史 JSON，或在测评结束后查看分析。','Import a history JSON or return after a run finishes.')
   return
  }
  showTotals(all.length)
  showOutcomes()
  const nodes=[...new Set(runs.flatMap(r=>Object.keys(r.Speed?.Nodes||{})))].sort()
  $('analysisMetric').setAttribute('aria-label',t('延迟分位数','Latency percentile'))
  $('analysisNode').setAttribute('aria-label',t('测速节点','Speed test node'))
  setOptions($('analysisNode'),[['',t('全部节点中位数','Median across nodes')],...nodes.map(n=>[n,n])])
  const available=[]
  for(const button of seriesButtons()){
   const key=button.dataset.series
   const valid=key==='duration'||seriesFor(key).some(s=>runs.some(r=>s.get(r)!=null))
   button.disabled=!valid
   if(valid)available.push(key)
  }
  if(!available.includes(metric))metric=available[0]||'duration'
  drawChart()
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
  $('analysisMetric').onchange=$('analysisNode').onchange=drawChart
  $('sampleDetails').ontoggle=()=>{
   $('sampleSteps').innerHTML=sample&&$('sampleDetails').open?historyView.stepSummary(sample):''
  }
  new ResizeObserver(()=>{
   if($('analysisTrend').clientWidth!==chartWidth)drawChart()
  }).observe($('analysisTrend'))
 }
 return {init,render,analyze,exportHistory}
})()
