// The server owns the allowlist, field order, built-in values and bounds.
// Each form keeps an independent draft, including temporarily unchecked tests.
const parameters=(()=>{
 const regions=['tw','hk','jp','kr','na','sa','eu','af','oc']
 function region(code){
  const n=Number(code)
  if(n===0)return t('region.global')
  if(!Number.isInteger(n)||n<0||n>22)return '—'
  if(n<=18){
   const area=t('region.'+regions[(n-1)%9])
   return n<=9?t('region.plus',{region:area}):t('region.only',{region:area})
  }
  return [t('region.sports'),t('form.all'),t('region.ai'),t('region.sea')][n-19]
 }
 const tools={ipv4:'IPv4',ipv6:'IPv6',stream:'STREAM',geekbench:'Geekbench',sysbench:'sysbench',fio:'fio',dd:'dd'}
 function label(field,v){
  if(field==='utregion')return region(v)
  if(field==='spnum')return t('parameter.servers',{value:v})
  if(field==='ut-concurrency')return t('parameter.concurrency',{value:v})
  if(Object.hasOwn(tools,v))return tools[v]
  return Object.hasOwn(choices,v)?choices[v]:v
 }
 let choices={}
 const definitions=k=>state.Fields[k]||[]
 const factory=k=>Object.fromEntries(definitions(k).map(f=>[f.Key,f.Default]))
 const same=(k,a,b)=>definitions(k).every(f=>a[f.Key]===b[f.Key])
 // Older results have no recorded parameters. Keep them distinct in comparisons.
 const signature=(k,params)=>JSON.stringify([k,params?definitions(k).filter(f=>!f.Statistics).map(f=>params[f.Key]):null])
 const statLabel=v=>t('bandwidth.'+v)
 const summary=(k,params,measurementOnly=false)=>definitions(k).filter(f=>!measurementOnly||!f.Statistics).map(f=>{
  if(!f.Statistics)return label(f.Key,params[f.Key]||'—')
  return (params[f.Key]??f.Default).split(',').filter(v=>f.Choices.includes(v)).map(statLabel).join(' / ')||'—'
 }).join(' · ')
 const recorded=step=>step.Params?summary(step.Key,step.Params,true):definitions(step.Key).length?t('parameter.legacy'):''
 const describe=(k,params)=>params?t('parameter.description',{test:names[k],summary:summary(k,params,true)}):names[k]
 function stepNote(run,step,index){
  const sources=run.Triggers?.length>1?run.Triggers.filter(ref=>ref.Steps?.includes(index)).map(ref=>ref.Name):[]
  return escapeHTML([sources.join(' + '),recorded(step)].filter(Boolean).join(' · '))
 }
 function metricNote(run){
  if(!run.Steps.some(s=>s.Variant&&['ping','tcp','speed'].includes(s.Key)))return ''
  return t('parameter.note')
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
 function checklist(form,k,f){
  const group=document.createElement('div'),title=document.createElement('span')
  group.className='statChoices'
  group.dataset.stat=f.Key
  group.setAttribute('role','group')
  title.textContent=t('field.'+f.Key)
  title.id=form.id+'-'+f.Key
  group.setAttribute('aria-labelledby',title.id)
  group.append(title)
  for(const v of f.Choices){
   const item=document.createElement('label'),input=document.createElement('input')
   input.type='checkbox'
   input.value=v
   input.oninput=()=>{
    const selected=[...group.querySelectorAll('input:checked')].map(el=>el.value)
    edit(form,k,{...current(form,k),[f.Key]:selected.join(',')})
   }
   item.append(input,statLabel(v))
   group.append(item)
  }
  const warning=document.createElement('small')
  warning.className='danger'
  warning.textContent=t('bandwidth.required')
  group.append(warning)
  return group
 }
 function build(form,draft){
  const host=form.querySelector('.paramList'),prefs=isPrefs(form)
  const note=prefs?t('parameter.defaults'):
   form===formPages.schedule?t('parameter.snapshot'):
   t('parameter.once')
  host.innerHTML='<div class="row paramHeading"><div class=cluster><h2>'+(prefs?t('parameter.title'):t('parameter.selected'))+
   '</h2><small class=paramCount></small></div><div class=cluster><small>'+note+'</small></div></div>'
  if(prefs){
   const resetAll=document.createElement('button')
   resetAll.type='button'
   resetAll.className='link'
   resetAll.textContent=t('parameter.resetAll')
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
    head.querySelector('span').textContent=t('parameter.fixed')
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
    if(f.Statistics){
     box.append(checklist(form,k,f))
     continue
    }
    const field=document.createElement('label')
    field.textContent=t('field.'+f.Key)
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
   if(k==='speed'){
    const hint=document.createElement('small')
    hint.className='statHint'
    hint.textContent=t('bandwidth.hint')
    box.append(hint)
   }
   if(k==='ping'){
    const hint=document.createElement('small')
    hint.className='internationalHint'
    hint.textContent=t('parameter.international')
    box.append(hint)
   }
   const resetRow=document.createElement('div')
   resetRow.className='row paramRestore'
   resetRow.innerHTML='<small></small><button type=button class=link>'+(prefs?t('parameter.reset'):t('parameter.restore'))+'</button>'
   resetRow.querySelector('button').onclick=()=>{
    restoreDefaults(form,[k])
    head.focus({preventScroll:true})
   }
   box.append(resetRow)
   row.append(box)
  }
  draft.language=ui.language
 }
 function render(form){
  const items=selected(form),prefs=isPrefs(form)
  const draft=drafts.get(form),host=form.querySelector('.paramList')
  if(!draft.rows||draft.language!==ui.language)build(form,draft)
  host.hidden=!items.length
  host.querySelector('.paramCount').textContent=t('count.tests',{count:items.length})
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
   flag.textContent=changed?t('parameter.modified'):t('parameter.custom')
   for(const input of row.querySelectorAll('[data-param]')){
    const s=v[input.dataset.param]
    if(input.value!==s&&!(input.type==='number'&&s!==''&&input.valueAsNumber===Number(s)))input.value=s
   }
   for(const group of row.querySelectorAll('[data-stat]')){
    const selection=v[group.dataset.stat]
    const choices=selection.split(',')
    for(const input of group.querySelectorAll('input'))input.checked=choices.includes(input.value)
    group.querySelector('input').setCustomValidity(selection?'':t('bandwidth.required'))
    group.querySelector('small').hidden=!!selection
   }
   if(k==='ping')row.querySelector('.internationalHint').hidden=v['ping-scope']!=='international'
   const restore=row.querySelector('.paramRestore')
   restore.hidden=!different
   restore.querySelector('small').textContent=(prefs?t('parameter.initial'):t('parameter.global'))+'　'+summary(k,base)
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
 function localize(){choices=t('choice',{returnObjects:true})}
 return {localize,reset,restoreDefaults,render,collect,signature,recorded,describe,stepNote,metricNote}
})()
