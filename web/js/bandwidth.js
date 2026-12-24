// The same node readings power the live dashboard, saved schedules and
// offline analysis. Switching views never submits a measurement.
const speedView=(()=>{
 const {bandwidth,dimensions,metrics,nodeGroup,speedViews}=historyData
 const title=key=>t('bandwidth.'+key)
 const value=n=>n==null?'—':n.toFixed(2)
 const caption=(dim,metric)=>title(dim)+' · '+title(metric)
 const firstIndex=run=>run.Steps.findIndex(s=>s.Key==='speed')

 // All sets remain available for retrospective analysis. Default to the
 // first selected combination until the viewer picks a different one.
 function filters(prefix,runs,defaults,redraw){
  const host=$(prefix+'Controls'),dim=$(prefix+'Dimension'),metric=$(prefix+'Statistic'),node=$(prefix+'Node')
  const initial=[defaults?.dimensions?.split(',')[0]||'all',defaults?.metrics?.split(',')[0]||'median']
  const reset=host.dataset.initial!==initial.join(':')
  host.dataset.initial=initial.join(':')
  const choose=(select,keys,preferred,label)=>{
   select.setAttribute('aria-label',t('field.'+label))
   historyView.setOptions(select,keys.map(k=>[k,title(k)]),reset?preferred:undefined)
  }
  choose(dim,dimensions,initial[0],'dimensions')
  choose(metric,metrics,initial[1],'metrics')
  const names=[...new Set(runs.flatMap(r=>Object.keys(r.Speed?.Nodes||{})))].sort()
  function refreshNodes(){
   const visible=names.filter(name=>dim.value==='all'||nodeGroup(name)===dim.value)
   node.setAttribute('aria-label',t('metric.node'))
   historyView.setOptions(node,[['',t('bandwidth.group')],...visible.map(name=>[name,name])],reset?'':undefined)
   node.hidden=!visible.length
   metric.disabled=!!node.value
  }
  refreshNodes()
  dim.onchange=()=>{node.value='';refreshNodes();redraw()}
  node.onchange=()=>{metric.disabled=!!node.value;redraw()}
  metric.onchange=redraw
 }
 function selection(prefix){
  const dim=$(prefix+'Dimension').value,metric=$(prefix+'Statistic').value,node=$(prefix+'Node').value
  return {caption:node||caption(dim,metric),point:r=>bandwidth(r.Speed,dim,metric,node)}
 }
 function compact(run,source){
  const i=firstIndex(run)
  const ref=run.Triggers?.find(r=>'plan:'+r.ID===source&&r.SpeedParams)
  const index=ref?ref.Steps?.find(n=>run.Steps[n].Key==='speed')??i:i
  const step=run.Steps[index],speed=step?.Variant?step.Speed:run.Speed
  const params=ref?.SpeedParams||step?.Params
  const dim=params?.dimensions?.split(',')[0]||'all',metric=params?.metrics?.split(',')[0]||'median'
  const p=bandwidth(speed,dim,metric)
  return caption(dim,metric)+' · ↓ '+value(p?.Download)+' / ↑ '+value(p?.Upload)+' Mbps'
 }
 function table(speed,view){
  const head=['<th scope=col>'+t('field.dimensions')+'</th>','<th scope=col>'+t('field.metrics')+'</th>',
   '<th scope=col>↓ '+t('metric.download')+'</th>','<th scope=col>↑ '+t('metric.upload')+'</th>']
  let rows=''
  for(const dim of view.dimensions){
   rows+='<tbody>'
   for(const [i,metric] of view.metrics.entries()){
    const p=bandwidth(speed,dim,metric)
    const group=i?'':'<th scope=rowgroup rowspan="'+view.metrics.length+'">'+title(dim)+' <small>('+ (p?.n||0) +')</small></th>'
    rows+='<tr>'+group+'<td class=statName>'+title(metric)+'</td>'+
     '<td>'+value(p?.Download)+'</td><td>'+value(p?.Upload)+'</td></tr>'
   }
   rows+='</tbody>'
  }
  return '<table class=speedSummary><caption>'+t('bandwidth.units')+'</caption><thead><tr>'+head.join('')+'</tr></thead>'+rows+'</table>'
 }
 function report(run,index){
  const step=run.Steps[index]
  const speed=step?.Variant?step.Speed:run.Speed
  const views=speedViews(run,index)
  let html=''
  if(speed||!['waiting','running','skipped'].includes(step.Status)){
   for(const view of views){
    if(views.length>1||run.Steps.some(s=>s.Key==='speed'&&s.Variant)){
     html+='<b class=speedSources>'+escapeHTML([...view.names,parameters.recorded(step)].filter(Boolean).join(' · '))+'</b>'
    }
    if(views.length===1&&view.dimensions.join()==='all'&&view.metrics.join()==='median'){
     const p=bandwidth(speed)
     html+='<div class=speedDefault>'+caption('all','median')+' · '+t('metric.download')+' '+value(p?.Download)+' Mbps · '+
      t('metric.upload')+' '+value(p?.Upload)+' Mbps · '+t('count.nodes',{count:p?.n||0})+'</div>'
    }else html+=table(speed,view)
   }
  }
  if(step?.Traffic){
   const {RX,TX}=step.Traffic
   const mb=n=>n>0&&n<10000?'&lt;0.01':(n/1e6).toFixed(2)
   html+='<small class=speedTraffic>'+t('bandwidth.traffic',{rx:mb(RX),tx:mb(TX),total:mb(RX+TX)})+'</small>'
  }
  return html?'<div class=speedReport>'+html+'</div>':''
 }
 function overview(run){
  return run.Steps.map((step,index)=>step.Key==='speed'?report(run,index):'').join('')
 }
 return {filters,selection,compact,report,overview}
})()
