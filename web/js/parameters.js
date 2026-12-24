// The server owns the allowlist, field order, built-in values and bounds.
// Each form keeps an independent draft, including temporarily unchecked tests.
const parameters=(()=>{
 const labels={
  'cpu-method':['测试工具','Benchmark'],'cpu-thread':['线程模式','Thread mode'],
  'memory-method':['测试方法','Method'],'disk-method':['测试工具','Benchmark'],diskmc:['测试范围','Disk selection'],
  'ping-scope':['测试节点','Targets'],'ping-sort':['结果排序','Sort results'],
  'tcp-format':['报告格式','Report format'],'tcp-sort':['平台排序','Sort platforms'],
  'nt3-location':['目标城市','Destination'],'nt3-type':['网络协议','IP version'],
  spnum:['每家运营商的节点数','Servers per carrier'],
  utregion:['测试范围','Region'],utipver:['网络协议','IP version'],'ut-concurrency':['并发数','Concurrency']
 }
 const choices={
  multi:['多线程','Multi-thread'],single:['单线程','Single-thread'],auto:['自动','Auto'],
  false:['单盘','Single disk'],true:['多盘','Multiple disks'],china:['国内节点','China'],international:['国际节点','International'],
  latency:['按延迟排序','By latency'],name:['按名称排序','By name'],compact:['精简报告','Compact'],full:['完整报告','Full'],
  GZ:['广州','Guangzhou'],SH:['上海','Shanghai'],BJ:['北京','Beijing'],CD:['成都','Chengdu'],ALL:['全部城市','All cities'],
  both:['双栈','Dual stack'],ipv4:['IPv4','IPv4'],ipv6:['IPv6','IPv6'],stream:['STREAM','STREAM'],geekbench:['Geekbench','Geekbench']
 }
 const regions=[['台湾','Taiwan'],['香港','Hong Kong'],['日本','Japan'],['韩国','Korea'],['北美','North America'],
  ['南美','South America'],['欧洲','Europe'],['非洲','Africa'],['大洋洲','Oceania']]
 function region(code){
  const n=Number(code)
  if(n===0)return t('全球','Global')
  if(!Number.isInteger(n)||n<0||n>22)return '—'
  if(n<=9)return t('全球及','Global + ')+t(...regions[n-1])
  if(n<=18)return t('仅','')+t(...regions[n-10])+t('',' only')
  return t(...[['仅体育','Sports only'],['全部','All'],['仅 AI 服务','AI only'],['仅东南亚','Southeast Asia only']][n-19])
 }
 function label(field,v){
  if(field==='utregion')return region(v)
  if(field==='spnum')return t('每家运营商 '+v+' 个节点',v+' per carrier')
  if(field==='ut-concurrency')return t('并发 '+v,'Concurrency '+v)
  return Object.hasOwn(choices,v)?t(...choices[v]):v
 }
 const definitions=k=>state.Fields[k]||[]
 const factory=k=>Object.fromEntries(definitions(k).map(f=>[f.Key,f.Default]))
 const same=(k,a,b)=>definitions(k).every(f=>a[f.Key]===b[f.Key])
 // Older results have no recorded parameters. Keep them distinct in comparisons.
 const signature=(k,params)=>JSON.stringify([k,params?definitions(k).map(f=>params[f.Key]):null])
 const summary=(k,params)=>definitions(k).map(f=>label(f.Key,params[f.Key]||'—')).join(' · ')
 const recorded=step=>step.Params?summary(step.Key,step.Params):definitions(step.Key).length?t('旧记录未保存参数','Parameters not recorded'):''
 const describe=(k,params)=>names[k]+(params?t('（',' (')+summary(k,params)+t('）',')'):'')
 function stepNote(run,step,index){
  const sources=run.Triggers?.length>1?run.Triggers.filter(ref=>ref.Steps?.includes(index)).map(ref=>ref.Name):[]
  return escapeHTML([sources.join(' + '),recorded(step)].filter(Boolean).join(' · '))
 }
 function metricNote(run){
  if(!run.Steps.some(s=>s.Variant&&['ping','tcp','speed'].includes(s.Key)))return ''
  return t('同一轮有多组参数时，汇总采用第一组带宽、第一组 TCP 和第一组国内 Ping。各组读数见历史详情。','The summary uses the first bandwidth, TCP and domestic Ping tests. See history details for each result.')
 }

 const drafts=new WeakMap()
 const isPrefs=form=>form===formPages.settings
 const selected=form=>isPrefs(form)?presets.all.filter(k=>state.Fields[k]):itemsOf(form)
 const original=(form,k)=>form===formPages.schedule&&planDraft?.Params?.[k]||state.Defaults[k]
 const current=(form,k)=>drafts.get(form).edits[k]||original(form,k)
 function reset(form){
  drafts.set(form,{edits:{},open:form===formPages.new?'ping':''})
 }
 function edit(form,k,values){
  const edits=drafts.get(form).edits
  if(same(k,values,original(form,k)))delete edits[k]
  else edits[k]=values
 }
 // Restore values in place so unchecked drafts and open rows survive.
 function restoreDefaults(form,keys=selected(form)){
  for(const k of keys){
   if(state.Fields[k])edit(form,k,isPrefs(form)?factory(k):{...state.Defaults[k]})
  }
  form.dispatchEvent(new Event('input'))
 }
 function build(form,draft){
  const host=form.querySelector('.paramList'),prefs=isPrefs(form)
  const note=prefs?t('用于新建测评和新计划','Defaults for new runs and schedules'):
   form===formPages.schedule?t('参数随计划保存，后续不跟随全局设置','Saved with this schedule, independent of global changes'):
   t('按顺序执行，修改仅对本次生效','Runs in order. Changes apply to this run only.')
  host.innerHTML='<div class="row paramHeading"><div class=cluster><h2>'+(prefs?t('测评参数','Test parameters'):t('已选项目','Selected tests'))+
   '</h2><small class=paramCount></small></div><div class=cluster><small>'+note+'</small></div></div>'
  if(prefs){
   const resetAll=document.createElement('button')
   resetAll.type='button'
   resetAll.className='link'
   resetAll.textContent=t('全部恢复初始值','Reset all test defaults')
   resetAll.onclick=()=>restoreDefaults(form)
   host.querySelector('.paramHeading .cluster:last-child').append(resetAll)
  }
  draft.rows={}
  for(const k of presets.all){
   const fields=definitions(k)
   if(!fields.length&&prefs)continue
   const row=document.createElement(fields.length?'details':'div')
   row.className='paramRow'
   const head=document.createElement(fields.length?'summary':'div')
   head.className='paramSummary'
   head.innerHTML='<b>'+names[k]+'</b><span class=muted></span>'
   row.append(head)
   host.append(row)
   draft.rows[k]=row
   if(!fields.length){
    head.querySelector('span').textContent=t('无可调参数','No adjustable parameters')
    continue
   }
   row.name='params-'+form.id
   row.open=draft.open===k
   row.ontoggle=()=>{
    if(!row.isConnected)return
    if(row.open)draft.open=k
    else if(draft.open===k)draft.open=''
   }
   head.insertAdjacentHTML('beforeend','<span class=pill hidden></span>'+planIcon('arrow'))
   const box=document.createElement('div')
   box.className='paramFields'
   for(const f of fields){
    const field=document.createElement('label')
    field.textContent=t(...labels[f.Key])
    const input=document.createElement(f.Choices?'select':'input')
    if(f.Choices){
     for(const v of f.Choices)input.add(new Option(label(f.Key,v),v))
    }else{
     input.type='number'
     input.required=true
     input.inputMode='numeric'
     input.min=1
     input.max=f.Max||Number.MAX_SAFE_INTEGER
     input.step=1
     if(f.Max)field.append(' (1–'+f.Max+')')
    }
    input.dataset.param=f.Key
    input.oninput=()=>{
     const v=input.type==='number'&&input.validity.valid?String(input.valueAsNumber):input.value
     edit(form,k,{...current(form,k),[f.Key]:v})
    }
    field.append(input)
    box.append(field)
   }
   if(k==='ping'){
    const hint=document.createElement('small')
    hint.className='internationalHint'
    hint.textContent=t('国际节点只生成报告，不计入三网延迟趋势。','International results appear in the report, outside the China latency chart.')
    box.append(hint)
   }
   const resetRow=document.createElement('div')
   resetRow.className='row paramRestore'
   resetRow.innerHTML='<small></small><button type=button class=link>'+(prefs?t('恢复初始值','Reset to built-in'):t('使用全局值','Use global values'))+'</button>'
   resetRow.querySelector('button').onclick=()=>{
    restoreDefaults(form,[k])
    head.focus({preventScroll:true})
   }
   box.append(resetRow)
   row.append(box)
  }
  draft.language=state.Settings.Language
 }
 function render(form){
  const items=selected(form),prefs=isPrefs(form)
  const draft=drafts.get(form),host=form.querySelector('.paramList')
  if(!draft.rows||draft.language!==state.Settings.Language)build(form,draft)
  host.hidden=!items.length
  host.querySelector('.paramCount').textContent=items.length+t(' 项',' tests')
  for(const [k,row] of Object.entries(draft.rows)){
   row.hidden=!items.includes(k)
   if(row.hidden){
    if(row.open)row.open=false
    continue
   }
   if(!state.Fields[k])continue
   const v=current(form,k),base=prefs?factory(k):state.Defaults[k]
   const different=!same(k,v,base),changed=!same(k,v,original(form,k))
   row.querySelector('.muted').textContent=summary(k,v)
   const flag=row.querySelector('.pill')
   flag.hidden=!changed&&(prefs||!different)
   flag.textContent=changed?t('已修改','Modified'):t('与全局不同','Custom')
   for(const input of row.querySelectorAll('[data-param]')){
    const s=v[input.dataset.param]
    if(input.value!==s&&!(input.type==='number'&&s!==''&&input.valueAsNumber===Number(s)))input.value=s
   }
   if(k==='ping')row.querySelector('.internationalHint').hidden=v['ping-scope']!=='international'
   const restore=row.querySelector('.paramRestore')
   restore.hidden=!different
   restore.querySelector('small').textContent=(prefs?t('初始值','Built-in'):t('全局值','Global'))+'　'+summary(k,base)
  }
 }
 function collect(form){
  const result={}
  for(const k of selected(form)){
   if(!state.Fields[k])continue
   const row=drafts.get(form).rows[k]
   const bad=row.querySelector('input:invalid')
   if(bad){
    row.open=true
    bad.reportValidity()
    return null
   }
   result[k]=current(form,k)
  }
  return result
 }
 return {reset,restoreDefaults,render,collect,signature,recorded,describe,stepNote,metricNote}
})()
