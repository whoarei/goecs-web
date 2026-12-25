const groups=[
 ['basic','cpu','memory','disk'],
 ['ping','tcp','backtrace','nt3','speed'],
 ['security','ut','email','web','tgdc']
]
const presets={peak:['ping','tcp','backtrace'],hardware:groups[0],all:groups.flat(),none:[]}
const itemsOf=form=>[...form.querySelectorAll('.checks input:checked')].map(box=>box.value)
const resetsParameters=form=>form===formPages.new||(form===formPages.schedule&&!planDraft?.Start)
const dirty=new Set()
function feedback(form,message,error=false){
 const output=form.querySelector('.feedback')
 output.classList.toggle('danger',error)
 ui.message(output,message)
}
function choose(form,keys){
 for(const box of form.querySelectorAll('.checks input'))box.checked=keys.includes(box.value)
}
function updatePicker(form){
 const items=itemsOf(form)
 const reset=form.querySelector('.reset')
 reset.disabled=resetsParameters(form)&&!items.some(k=>state.Fields[k])
 reset.title=resetsParameters(form)?t('form.restoreHint'):''
 if(form===formPages.new)form.querySelector('[type=submit]').disabled=!items.length
 if(!items.length)feedback(form,()=>t('form.required'))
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
  reset.textContent=planDraft.Start?t('form.revert'):t('form.reset')
  $('planEditorTitle').textContent=planDraft.ID?t('plan.edit'):planDraft.Start?t('plan.copy'):t('plan.new')
  $('savePlan').textContent=planDraft.ID?t('plan.save'):t('plan.create')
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
  followStart=false
  if(!plan.Start){
   setDuration(6*60)
   $('start').value='20:00'
  }else{
   $('start').value=plan.Start
   if(plan.Unlimited||singleRound(plan))setDuration(6*60)
   else if(plan.DurationMinutes)setDuration(plan.DurationMinutes)
   else setDuration((clockMinutes(plan.End)-clockMinutes(plan.Start)+dayMinutes)%dayMinutes)
  }
  datePicker.reset(plan)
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
    container.innerHTML=groups[i].map(k=>'<label><input type=checkbox value="'+k+'"><span data-i18n="test.'+k+'"></span></label>').join('')
   })
   for(const button of form.querySelectorAll('[data-preset]')){
    button.onclick=()=>{choose(form,presets[button.dataset.preset]);changed()}
   }
  }
  if(key==='schedule'){
   datePicker.init(changed)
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
    feedback(form,()=>t('form.restored'))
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
  const value=JSON.stringify(values[key])
  if(lastSaved[key]!==value&&!dirty.has(key))resetDraft(key)
  lastSaved[key]=value
  updateForm(key)
 }
 lastSaved.language=ui.language
}
async function submitForm(key){
 const form=formPages[key],fields=form.querySelector('fieldset')
 if(fields.disabled||(key==='schedule'&&(!planDraft||!$('planQuestion').hidden)))return
 const fail=message=>feedback(form,message,true)
 const params=parameters.collect(form)
 if(!params)return fail(()=>t('form.invalid'))
 let payload
 if(key==='settings'){
  if($('upload').checked&&!state.Settings.Upload&&!$('acceptUpload').checked)return
  payload={Language:$('language').value,Upload:$('upload').checked,Defaults:params}
 }else{
  const Items=itemsOf(form)
  if(!Items.length)return fail(()=>t('form.required'))
  payload={Items,Params:params}
  if(key==='schedule'){
   const win=planWindow(),error=timeError(win)
   if(error)return fail(()=>timeError(win))
   if(!$('planName').value.trim())automaticName=true
   syncPlanName(win)
   payload={...payload,ID:planDraft.ID,Revision:planDraft.Revision,Name:$('planName').value.trim(),AutoName:automaticName,Enabled:$('enable').checked,...win}
  }
 }
 if(key==='settings'&&$('settingsZone').value!==lastSaved.zone)payload.TimeZone=$('settingsZone').value
 const endpoint={new:'run',schedule:'plans',settings:'settings'}[key]
 fields.disabled=true
 feedback(form,()=>key==='new'?t('form.starting'):t('form.saving'))
 try{
  const response=await api(endpoint,payload)
  dirty.delete(key)
  if(key==='new')selectedRunID=''
  if(key==='schedule'){
   await finishPlan(response,()=>t('plan.saved',{plan:payload.Name}))
   return
  }
  await refresh()
  if(key==='new'){
   resetDraft('new')
   if(page==='new')navigate('dashboard',{detail:true})
  }else{
   updateForm(key)
   if(page===key)feedback(form,()=>t('settings.saved'))
  }
 }catch(e){fail(()=>apiError(e))}
 finally{fields.disabled=false}
}
