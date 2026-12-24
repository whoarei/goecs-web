// History uses the same /state snapshot as the dashboard. Group and compare
// by IDs, never by mutable names or the current position in a polled list.
const historyView=(()=>{
 let by='date',issues=false,openRow='',expanded=null,visible=[],records=[],pair=null
 let day='',initial=true,compareScroll=0,lastGroups=''
 const sourceLabels=new Map(),limits=new Map()
 const esc=value=>escapeHTML(value)
 const icon=key=>'<svg class="icon" aria-hidden="true"><use href="#i-'+key+'"/></svg>'
 const num=n=>n==null?'—':String(n)
 const netValue=(r,op,metric)=>r.Ping?.[op]?.Count?r.Ping[op][metric]:null
 const speedValue=n=>n==null?'—':n.toFixed(2)
 const speedLabel=s=>t('带宽中位数','Median bandwidth')+' · '+t('下载 ','Download ')+speedValue(s.Download)+' Mbps · '+t('上传 ','Upload ')+speedValue(s.Upload)+' Mbps · '+Object.keys(s.Nodes).length+t(' 个节点',' nodes')
 const isIssue=r=>['partial','interrupted','error','timeout','unavailable'].includes(r.Status)
 const sourceIDs=r=>r.Triggers?.length?r.Triggers.map(p=>'plan:'+p.ID):[r.Source==='手动'?'manual':'legacy']
 const isDone=r=>r.Status!=='running'
 const itemCount=n=>n+t(' 项',' tests')
 const duration=steps=>{
  const total=steps.reduce((n,s)=>n+s.Seconds,0)
  return total?(total>=60?Math.floor(total/60)+t(' 分 ',' min '):'')+(total%60?total%60+t(' 秒',' s'):''):''
 }
 function setOptions(select,options,preferred){
  const value=preferred??select.value
  const existing=select.options
  if(existing.length!==options.length||options.some(([v,k],i)=>existing[i].value!==v||existing[i].text!==k)){
   select.replaceChildren(...options.map(([v,k])=>new Option(k,v)))
  }
  if(options.some(([v])=>v===value))select.value=value
 }
 function localDate(){
  return displayClock.time(new Date()).slice(0,10)
 }
 function readRuns(){
  day=localDate()
  const current=new Map(state.Plans.map(p=>['plan:'+p.ID,p.Name]))
  sourceLabels.clear()
  sourceLabels.set('manual',t('手动测评','Manual'))
  records=state.Runs.map(r=>{
   const keys=sourceIDs(r)
   if(keys[0]==='legacy')sourceLabels.set('legacy',t('旧版定时测评','Legacy schedule'))
   for(const ref of r.Triggers||[]){
    const id='plan:'+ref.ID
    if(!sourceLabels.has(id))sourceLabels.set(id,current.get(id)||ref.Name)
   }
   const stamp=displayClock.time(new Date(r.Start))
   return {r,keys,date:stamp.slice(0,10),time:stamp.slice(11,16),stamp,source:r.Triggers?.length?r.Triggers.map(p=>p.Name).join(' + '):sourceLabels.get(keys[0])}
  })
  // If two plans have the same name, keep their filters distinguishable.
  const count=new Map()
  for(const name of sourceLabels.values())count.set(name,(count.get(name)||0)+1)
  for(const [id,name] of sourceLabels)if(count.get(name)>1&&id.startsWith('plan:'))sourceLabels.set(id,name+' · '+id.slice(5,11))
  if(initial&&records.length&&records[0].date<addDays(day,-6))$('historyDays').value='0'
  initial=false
  setOptions($('historySource'),[['all',t('全部来源','All sources')],...sourceLabels])
  setOptions($('historyItem'),[['all',t('全部项目','All tests')],...Object.entries(names)])
  $('historyZone').textContent=zoneLabel(displayClock.zone)+' · '+displayClock.offset(new Date())
  for(const [id,label] of [
   ['historyDays',t('日期范围','Date range')],['historySource',t('计划或来源','Source or schedule')],
   ['historyItem',t('测评项目','Test')],['historyMetric',t('延迟分位数','Latency percentile')],
   ['swapRuns',t('交换基准和对比测评','Swap runs')]
  ])$(id).setAttribute('aria-label',label)
 }

 function groupTitle(key){
  if(by==='source')return sourceLabels.get(key)
  const date=new Date(key+'T00:00:00Z')
  return date.toLocaleDateString(t('zh-CN','en-GB'),{year:'numeric',month:'short',day:'numeric',weekday:'short',timeZone:'UTC'})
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
  $('compareRuns').disabled=visible.filter(x=>isDone(x.r)).length<2
  $('manage').disabled=!visible.some(x=>isDone(x.r))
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
   const label=rows.length+t(' 次',' runs')+(faults?' · '+faults+t(' 次异常',' issues'):'')
   let html='<button class=runGroup data-action=fold data-key="'+esc(key)+'" aria-expanded="'+opened+'">'+icon('arrow')+
    '<b>'+esc(groupTitle(key))+'</b><small>'+label+'</small></button>'
   if(opened){
    const limit=limits.get(key)||50
    html+=rows.slice(0,limit).map(x=>runRow(x,key)).join('')
    if(rows.length>limit)html+='<button class="link loadRuns" data-action=more data-key="'+esc(key)+'">'+t('显示更多，还剩 '+(rows.length-limit)+' 次','Show more · '+(rows.length-limit)+' left')+'</button>'
   }
   return html
  }
  const empty=!records.length?t('暂无测评历史','No runs yet'):issues?t('当前范围没有异常记录','No issues for this selection'):t('没有符合筛选条件的记录','No matching runs')
  const html=[...groups].map(makeGroup).join('')||'<div class="empty muted">'+empty+'</div>'
  const panel=$('historyGroups')
  if(lastGroups!==html){
   const focused=panel.contains(document.activeElement)?document.activeElement:null
   panel.innerHTML=html
   lastGroups=html
   if(focused)[...panel.querySelectorAll('button')].find(b=>b.dataset.action===focused.dataset.action&&b.dataset.key===focused.dataset.key)?.focus({preventScroll:true})
  }
  const merged=by==='source'&&source==='all'&&visible.some(x=>x.keys.length>1)
  $('historySummary').textContent=t('共 '+visible.length+' 次测评',visible.length+' runs')+
   (merged?t(' · 合并测评在各来源下展示，总数只计一次。',' · Merged runs appear under each schedule but count once.'):'')
 }

 function runRow(x,group){
  const {r,source,date,time}=x
  const key=group+'/'+r.ID,opened=key===openRow
  const firstFailure=r.Steps.find(s=>['timeout','error','interrupted','unavailable','partial'].includes(s.Status))
  const sub=[itemCount(r.Steps.length),duration(r.Steps)].filter(Boolean)
  const info=r.Speed?'↓ '+speedValue(r.Speed.Download)+' / ↑ '+speedValue(r.Speed.Upload)+' Mbps':sub.join(' · ')
  const dateLabel=by==='source'?'<small>'+date.replaceAll('-','/')+'</small>':''
  let status=badge(r.Status)
  if(firstFailure)status+='<small class=issueNote>'+names[firstFailure.Key]+' '+t(labels[firstFailure.Status],firstFailure.Status)+'</small>'
  if(r.FilesCleared)status+='<small>'+t('仅摘要','Summary only')+'</small>'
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
  const compareLabel=x.keys[0]==='manual'?t('与上次手动测评对比','Compare with previous manual run'):
   x.keys[0]==='legacy'?t('与上次定时测评对比','Compare with previous scheduled run'):t('与上次同计划对比','Compare with previous schedule run')
  const compare=prev?'<button class=link data-action=previous data-base="'+esc(prev.r.ID)+'" data-key="'+id+'">'+icon('compare')+' '+compareLabel+'</button>':''
  const steps=r.Steps.map((s,i)=>{
   const metrics=s.Variant?s:r
   let info=esc(s.Reason||'')
   if(!info&&s.Key==='ping'&&metrics.Ping&&s.Params?.['ping-scope']!=='international')info=ops.map(op=>carrier(op)+' '+num(netValue(metrics,op,'P50'))+' / '+num(netValue(metrics,op,'P95'))).join(' · ')+' (P50 / P95 ms)'
   if(!info&&s.Key==='speed'&&metrics.Speed)info=speedLabel(metrics.Speed)
   if(!info&&s.Key==='tcp'&&metrics.Success)info=t('握手成功率 ','Handshake success ')+esc(metrics.Success)
   info=[parameters.stepNote(r,s,i),info].filter(Boolean).join('<br>')
   return '<div class=historyStep><b>'+names[s.Key]+'</b><small>'+info+'</small><small>'+(s.Seconds?s.Seconds+t(' 秒',' s'):'')+'</small>'+badge(s.Status)+'</div>'
  }).join('')
  const note=[x.stamp,displayClock.offset(new Date(r.Start)),itemCount(r.Steps.length),duration(r.Steps),r.Triggers?.length>1?t('合并测评','Merged run'):'',parameters.metricNote(r)].filter(Boolean).join(' · ')
  return '<div class=historyDetail><div class=row><small>'+note+'</small>'+compare+'</div><div class=historySteps>'+steps+
   '</div><div class=row><button class=link data-action=report data-key="'+id+'">'+
   (r.FilesCleared?t('查看摘要','View summary'):!isDone(r)?t('查看进度','View progress'):t('查看报告和日志','View reports and logs'))+icon('arrow')+
   '</button>'+(isDone(r)?'<button class="link danger" data-action=clean data-key="'+id+'">'+t('删除本次数据','Delete run data')+'</button>':'')+'</div></div>'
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
  const change=delta==null?'—':delta===0?t('持平','Same'):(delta>0?'+':'−')+Math.abs(delta)+(unit==='%'?t(' 个百分点',' pp'):' '+unit)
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
  let html='<div class="metricRow metricHeading"><span>'+metric+' (ms)</span><span></span><span class=baseColor>'+t('基准','Base')+'</span><span class=testColor>'+t('对比','Test')+'</span><span>'+t('变化','Change')+'</span></div>'
  html+=latency.map(([v,w],i)=>metricRow(carrier(ops[i]),v,w,'ms',false,max)).join('')
  const tcp=r=>/^[0-9]+(?:\.[0-9]+)?%$/.test(r.Success)?parseFloat(r.Success):null
  html+=metricRow(t('TCP 成功率','TCP success'),tcp(a.r),tcp(b.r),'%',true,100,2)
  if(a.r.Speed||b.r.Speed){
   const maxMbps=Math.max(1,...[a,b].flatMap(x=>[x.r.Speed?.Download||0,x.r.Speed?.Upload||0]))*1.05
   for(const field of ['Download','Upload']){
    html+=metricRow(t(field==='Download'?'下载':'上传',field)+' (Mbps)',a.r.Speed?.[field],b.r.Speed?.[field],'Mbps',true,maxMbps,2)
   }
  }
  const changes=latency.map(([v,w],i)=>v==null||w==null?null:{op:carrier(ops[i]),v,w,d:Math.abs(v-w)}).filter(Boolean).sort((x,y)=>y.d-x.d)
  const peak=changes[0]
  let note=peak?.d?t(peak.op+'延迟变化最大，'+metric+' 从 '+peak.v+' ms '+(peak.w>peak.v?'升至 ':'降至 ')+peak.w+' ms。',peak.op+' had the largest change in '+metric+', from '+peak.v+' to '+peak.w+' ms. '):''
  if(a.r.Speed||b.r.Speed)note+=t('带宽使用各轮有效节点中位数。','Bandwidth uses each run’s node medians. ')
  note+=t('缺失值不参与比较。节点不同会影响可比性。','Missing readings are excluded. Node selection may differ.')
  note+=' '+(parameters.metricNote(a.r)||parameters.metricNote(b.r))
  html+='<p class=compareNote>'+note+'</p><h3>'+t('项目结果','Test results')+'</h3>'
  html+='<div class="compareStep muted"><span>'+t('测评项目','Test')+'</span><span>'+a.stamp+'</span><span>'+b.stamp+'</span></div>'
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

 // Use the same sample order on both charts. A missing value breaks the
 // corresponding line. Center a lone reading rather than implying a trend.
 function graph(host,runs,series,unit,caption,empty){
  const values=series.map(s=>runs.map(s.get))
  if(!values.some(row=>row.some(v=>v!=null))){
   host.innerHTML='<p class="empty muted">'+empty+'</p>'
   return
  }
  const max=Math.max(1,...values.flat())
  const unitStep=10**Math.floor(Math.log10(max/4))
  const step=[1,1.5,2,2.5,3,4,5,6,8,10].find(n=>4*n*unitStep>=max)
  const top=step*unitStep*4
  const x=i=>runs.length===1?268:52+428*i/(runs.length-1)
  const y=v=>152-134*v/top
  const fmt=n=>n==null?'—':(unit==='ms'?n:speedValue(n))+' '+unit
  let svg='<svg class="trendPlot" role=img aria-label="'+esc(caption)+'" viewBox="0 0 532 188">'
  for(let i=0;i<=4;i++){
   const v=top*i/4
   svg+='<path stroke="#e3ebef" d="M52 '+y(v)+'H480"/><text x="43" y="'+(y(v)+4)+'" text-anchor=end>'+Number(v.toFixed(3))+'</text>'
  }
  series.forEach(({color,label},j)=>{
   let path='',dots=''
   values[j].forEach((value,i)=>{
    if(value==null)return
    path+=(i&&values[j][i-1]!=null?'L':'M')+x(i)+' '+y(value)
    dots+='<circle fill="'+color+'" cx="'+x(i)+'" cy="'+y(value)+'" r="4"><title>'+stamp(runs[i])+' · '+label+' '+fmt(value)+'</title></circle>'
   })
   svg+='<path fill="none" stroke="'+color+'" stroke-width="2" d="'+path+'"/>'+dots
  })
  const ticks=runs.length<5?Math.min(2,runs.length):3
  for(let n=0;n<ticks;n++){
   const i=ticks===1?0:Math.round(n*(runs.length-1)/(ticks-1))
   const tx=Math.max(74,Math.min(458,x(i)))
   svg+='<text x="'+tx+'" y="178" text-anchor="middle">'+stamp(runs[i])+'</text>'
  }
  svg+='<path class="readoutLine" d="M0 15V153" stroke="#617687" stroke-dasharray="3 3" pointer-events="none" visibility="hidden"/>'
  const legend=series.map(s=>'<span><i style="background:'+s.color+'"></i>'+s.label+' <b></b></span>').join('')
  host.innerHTML='<p class=muted>'+esc(caption)+'</p><div class=trendChart>'+svg+'</svg></div><div class=trendLegend>'+legend+'</div><small class=trendTime></small>'
  const chart=host.querySelector('svg'),labels=host.querySelectorAll('b'),when=host.querySelector('.trendTime'),line=host.querySelector('.readoutLine')
  function showAt(i){
   when.textContent=stamp(runs[i])+' · '+(i===runs.length-1?t('最近一次','Latest'):t('第 '+(i+1)+' 次','Sample '+(i+1)))
   labels.forEach((b,j)=>b.textContent=fmt(values[j][i]))
  }
  chart.onpointermove=event=>{
   const point=new DOMPoint(event.clientX,event.clientY).matrixTransform(chart.getScreenCTM().inverse())
   const index=Math.round((point.x-52)/428*(runs.length-1))
   const i=Math.max(0,Math.min(runs.length-1,index))
   line.setAttribute('visibility','visible')
   line.setAttribute('transform','translate('+x(i)+' 0)')
   showAt(i)
  }
  chart.onpointerleave=()=>{line.setAttribute('visibility','hidden');showAt(runs.length-1)}
  showAt(runs.length-1)
 }
 function drawTrends(){
  const ping=state.Runs.filter(r=>r.Ping).slice(0,36).reverse()
  graph($('trend'),ping,ops.map((op,i)=>({label:carrier(op),color:colors[i],get:r=>netValue(r,op,'P50')})),'ms',
   t('各运营商节点延迟 P50 · 最近 '+ping.length+' 次 Ping','Carrier latency P50 · Last '+ping.length+' Ping runs'),
   t('暂无国内 Ping 样本。可在「三网 Ping」中选择国内节点。','No China Ping data yet. Select China under Ping targets.'))
  const runs=state.Runs.filter(r=>r.Speed||r.Steps.some(s=>s.Key==='speed'&&['ok','partial','error','timeout','unavailable'].includes(s.Status))).slice(0,36).reverse()
  const nodes=[...new Set(runs.flatMap(r=>Object.keys(r.Speed?.Nodes||{})))].sort()
  const select=$('speedNode')
  select.hidden=!nodes.length
  select.setAttribute('aria-label',t('测速节点','Speed test node'))
  setOptions(select,[['',t('全部节点中位数','Median across nodes')],...nodes.map(name=>[name,name])])
  const point=r=>select.value?r.Speed?.Nodes[select.value]:r.Speed
  const series=[
   {label:t('下载','Download'),color:colors[0],get:r=>point(r)?.Download},
   {label:t('上传','Upload'),color:colors[1],get:r=>point(r)?.Upload}
  ]
  graph($('speedTrend'),runs,series,'Mbps',
   (select.value||t('每次取有效节点中位数','Median of valid nodes per run'))+t(' · 最近 '+runs.length+' 次测速',' · Last '+runs.length+' speed tests'),
   t('暂无带宽数据。新建测评时可选择「带宽测速」。','No bandwidth readings. Select Bandwidth for a new run.'))
 }

 function init(){
  $('historyGroups').onclick=onGroupClick
  $('manage').onclick=()=>openCleanup(null,visible.map(x=>x.r))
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
  $('speedNode').onchange=drawTrends
  setInterval(()=>{if(page==='history'&&state.Settings&&localDate()!==day){readRuns();regroup()}},30000)
 }
 function render(){
  if(page==='history'){readRuns();drawHistory()}
  if(page==='dashboard')drawTrends()
 }
 return {init,render,speedLabel}
})()
