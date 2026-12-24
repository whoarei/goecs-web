const groups=[
 ['basic','cpu','memory','disk'],
 ['ping','tcp','backtrace','nt3','speed'],
 ['security','ut','email','web','tgdc']
]
const presets={peak:['ping','tcp','backtrace'],hardware:groups[0],all:groups.flat(),none:[]}
const itemsOf=form=>[...form.querySelectorAll('.checks input:checked')].map(box=>box.value)
const resetsParameters=form=>form===formPages.new||(form===formPages.schedule&&!planDraft?.Start)
const dirty=new Set()
function feedback(form,message='',error=false){
 const output=form.querySelector('.feedback')
 output.classList.toggle('danger',error)
 output.textContent=message
}
function choose(form,keys){
 for(const box of form.querySelectorAll('.checks input'))box.checked=keys.includes(box.value)
}
function updatePicker(form){
 const items=itemsOf(form)
 const reset=form.querySelector('.reset')
 reset.disabled=resetsParameters(form)&&!items.some(k=>state.Fields[k])
 reset.title=resetsParameters(form)?t('将已选项目的参数恢复为全局默认值','Restore global defaults for the selected tests'):''
 if(form===formPages.new)form.querySelector('[type=submit]').disabled=!items.length
 if(!items.length)feedback(form,t('请选择测评项目。','Select at least one test.'))
 form.querySelector('.picker .countLabel').textContent=items.length+' / '+presets.all.length
 form.querySelector('.picker p').hidden=!items.some(k=>['cpu','memory','disk','speed'].includes(k))
 for(const button of form.querySelectorAll('[data-preset]')){
  const keys=presets[button.dataset.preset]
  button.setAttribute('aria-pressed',String(items.length===keys.length&&keys.every(k=>items.includes(k))))
 }
}
function updateConsent(){
 const enabling=$('upload').checked&&!state.Settings.Upload
 $('uploadNotice').hidden=!enabling
 if(!enabling)$('acceptUpload').checked=false
 $('savePrefs').disabled=enabling&&!$('acceptUpload').checked
}

function updateForm(key){
 const form=formPages[key]
 if(key==='settings')updateConsent()
 else updatePicker(form)
 parameters.render(form)
 if(key==='schedule'&&planDraft){
  const reset=form.querySelector('.reset')
  reset.hidden=!dirty.has(key)
  reset.textContent=planDraft.Start?t('撤销更改','Revert changes'):t('恢复默认','Reset')
  $('planEditorTitle').textContent=planDraft.ID?t('编辑计划','Edit schedule'):planDraft.Start?t('复制计划','Copy schedule'):t('新建计划','New schedule')
  $('savePlan').textContent=planDraft.ID?t('保存计划','Save schedule'):t('创建计划','Create schedule')
  updateWindowPreview()
 }
 $('unsaved').hidden=page==='dashboard'||page==='new'||!dirty.has(page)
}
function resetDraft(key){
 const form=formPages[key]
 parameters.reset(form)
 if(key==='settings'){
  $('settingsZone').value=state.Settings.TimeZone||defaultZone
  $('language').value=state.Settings.Language
  $('upload').checked=state.Settings.Upload
  $('acceptUpload').checked=false
 }else if(key==='schedule'){
  const plan=planDraft
  automaticName=!!plan.AutoName
  $('planName').value=plan.Name
  $('removePlan').hidden=!plan.ID
  closePlanQuestion()
  choose(form,plan.Items)
  $('enable').checked=plan.Enabled
  $('unlimited').checked=!!plan.Unlimited
  $('interval').value=plan.Interval||30
  if(!plan.Start){
   setDuration(6*60)
   setStartNow()
  }else{
   followStart=false
   $('start').value=plan.Start
   if(plan.Unlimited)setDuration(6*60)
   else if(plan.DurationMinutes)setDuration(plan.DurationMinutes)
   else setDuration((clockMinutes(plan.End)-clockMinutes(plan.Start)+dayMinutes)%dayMinutes)
  }
 }else choose(form,presets.peak)
 dirty.delete(key)
 feedback(form)
 updateForm(key)
 updateZoneClock()
}

function initForms(){
 for(const [key,form] of Object.entries(formPages)){
  function changed(){
   if(key==='schedule')closePlanQuestion()
   dirty.add(key)
   feedback(form)
   updateForm(key)
   updateZoneClock()
  }
  if(key==='settings'){
   const deviceButton=form.querySelector('.useDeviceZone')
   deviceButton.disabled=!deviceZone
   deviceButton.onclick=()=>{
    $('settingsZone').value=deviceZone
    changed()
   }
  }
  if(key!=='settings'){
   form.querySelector('.picker').append($('modulePicker').content.cloneNode(true))
   form.querySelectorAll('.checks').forEach((container,i)=>{
    container.innerHTML=groups[i].map(k=>'<label><input type=checkbox value="'+k+'"><span data-en="'+namesEN[k]+'">'+namesZH[k]+'</span></label>').join('')
   })
   for(const button of form.querySelectorAll('[data-preset]')){
    button.onclick=()=>{choose(form,presets[button.dataset.preset]);changed()}
   }
  }
  if(key==='schedule'){
   $('startNow').onclick=()=>{setStartNow();changed()}
   $('start').oninput=()=>{followStart=false}
   $('planName').oninput=e=>{
    automaticName=false
    if(e.target.value.includes('\n'))e.target.value=e.target.value.replace(/\n+/g,' ')
   }
   $('planName').onkeydown=e=>{
    if(e.key==='Enter'&&!e.isComposing){
     e.preventDefault()
     if(!$('savePlan').disabled)form.requestSubmit()
    }
   }
   $('autoPlanName').onclick=()=>{automaticName=true;changed()}
   $('planName').onblur=()=>{
    if(!$('planName').value.trim()){automaticName=true;syncPlanName(planWindow())}
   }
  }
  form.oninput=changed
  form.querySelector('.reset').onclick=()=>{
   if(resetsParameters(form)){
    parameters.restoreDefaults(form)
    feedback(form,t('已将所选项目的参数恢复为全局默认值。','Restored global parameters for the selected tests.'))
   }else resetDraft(key)
  }
  form.onsubmit=e=>{e.preventDefault();submitForm(key)}
 }
}

// Polls can change the saved settings or plan without replacing a draft.
const lastSaved={}
function syncForms(){
 syncZones()
 const values={new:presets.peak,settings:[state.Settings,state.Defaults]}
 for(const key of Object.keys(formPages)){
  if(key==='schedule'){
   if(planDraft)updateForm(key)
   continue
  }
  if(lastSaved.language!==state.Settings.Language)feedback(formPages[key])
  const value=JSON.stringify(values[key])
  if(lastSaved[key]!==value&&!dirty.has(key))resetDraft(key)
  lastSaved[key]=value
  updateForm(key)
 }
 lastSaved.language=state.Settings.Language
}
async function submitForm(key){
 const form=formPages[key],fields=form.querySelector('fieldset')
 if(fields.disabled||(key==='schedule'&&(!planDraft||!$('planQuestion').hidden)))return
 const fail=message=>feedback(form,message,true)
 const params=parameters.collect(form)
 if(!params)return fail(t('请检查测评参数。','Check the test parameters.'))
 let payload
 if(key==='settings'){
  if($('upload').checked&&!state.Settings.Upload&&!$('acceptUpload').checked)return
  payload={Language:$('language').value,Upload:$('upload').checked,Defaults:params}
 }else{
  const Items=itemsOf(form)
  if(!Items.length)return fail(t('请至少选择一个测评项目。','Select at least one test.'))
  payload={Items,Params:params}
  if(key==='schedule'){
   const win=planWindow(),error=timeError(win)
   if(error)return fail(error)
   if(!$('planName').value.trim())automaticName=true
   syncPlanName(win)
   payload={...payload,ID:planDraft.ID,Revision:planDraft.Revision,Name:$('planName').value.trim(),AutoName:automaticName,Enabled:$('enable').checked,...win}
  }
 }
 if(key==='settings'&&$('settingsZone').value!==lastSaved.zone)payload.TimeZone=$('settingsZone').value
 const endpoint={new:'run',schedule:'plans',settings:'settings'}[key]
 fields.disabled=true
 feedback(form,key==='new'?t('正在启动…','Starting…'):t('正在保存…','Saving…'))
 try{
  const response=await api(endpoint,payload)
  dirty.delete(key)
  if(key==='new')selectedRunID=''
  if(key==='schedule'){
   await finishPlan(response,t('已保存「'+payload.Name+'」','Saved “'+payload.Name+'”'))
   return
  }
  await refresh()
  if(key==='new'){
   resetDraft('new')
   if(page==='new')navigate('dashboard',{detail:true})
  }else{
   updateForm(key)
   if(page===key)feedback(form,t('设置已保存。','Settings saved.'))
  }
 }catch(e){fail(planError(e))}
 finally{fields.disabled=false}
}
