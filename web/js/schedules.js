// All scheduling decisions belong to the server. The browser projects the
// same calendar-minute rules for the list and the unsaved editor.
let planDraft=null,previewDay=0,folded=false,showMerge=false,planViewKey='',undoToken='',planBusy=false
const planColors=['#0c9780','#397fda','#805cc8','#c95879','#238da9','#758d2e']
const planIcon=name=>'<svg class="icon" aria-hidden="true"><use href="#i-'+name+'"/></svg>'
const shortClock=m=>String(Math.floor(m%1440/60)).padStart(2,'0')+':'+String(m%60).padStart(2,'0')
const localDay=date=>Date.parse(date+'T00:00:00Z')/60000
const planLength=p=>p.Unlimited?Infinity:p.DurationMinutes||(clockMinutes(p.End)-clockMinutes(p.Start)+dayMinutes)%dayMinutes
function runSource(run){
 if(run.Triggers?.length)return escapeHTML(run.Triggers.map(ref=>ref.Name).join(' + '))
 return run.Source==='手动'?t('history.manual'):t('history.scheduled')
}

// Keep the x-axis in local clock time but group by actual Unix minute. A
// spring gap has no matching instant, a repeated autumn minute can have two.
function calendar(clock,now){
 const today=localDay(clock.time(now).slice(0,10))
 const local=minute=>Date.parse(clock.time(new Date(minute*60000)).slice(0,16).replace(' ','T')+'Z')/60000
 const offsets=new Set()
 for(let m=today-1440;m<=today+4*1440;m+=720)offsets.add(local(m)-m)
 const cache=new Map()
 function instants(wall){
  if(!cache.has(wall)){
   const times=[...offsets].map(off=>wall-off)
   cache.set(wall,times.length===1?times:times.filter(u=>local(u)===wall))
  }
  return cache.get(wall)
 }
 return {today,instants}
}

function dayWindow(p,day,cal){
 const slots=[],blocks=[]
 const start=clockMinutes(p.Start),len=planLength(p)
 const starts=len>=dayMinutes?[localDay(p.StartDate)+start]:[day-dayMinutes+start,day+start]
 for(const first of starts){
  const from=Math.max(first,day),to=Math.min(first+len,day+dayMinutes)
  if(from>=to)continue
  blocks.push([from-day,to-day])
  for(let wall=first+Math.ceil((from-first)/p.Interval)*p.Interval;wall<to;wall+=p.Interval){
   for(const minute of cal.instants(wall))slots.push({minute,at:wall-day})
  }
 }
 slots.sort((a,b)=>a.minute-b.minute)
 return {slots,blocks}
}

function daySchedule(plans,cal,offset){
 const rows=[],times=new Map()
 for(const [i,p] of plans.entries()){
  if(!p.Enabled)continue
  const row={p,i,...dayWindow(p,cal.today+offset*dayMinutes,cal)}
  rows.push(row)
  for(const {minute,at} of row.slots){
   if(!times.has(minute))times.set(minute,{at,minute,plans:[]})
   times.get(minute).plans.push(p)
  }
 }
 const shared=[...times.values()].filter(s=>s.plans.length>1).sort((a,b)=>a.minute-b.minute)
 return {rows,times,shared}
}

function nextSlot(p,cal,now){
 if(!p.Enabled)return t('plan.off')
 const minute=Math.floor(now.getTime()/60000)
 const labels=[t('time.today'),t('time.tomorrow'),t('time.afterTomorrow')]
 for(let d=0;d<labels.length;d++){
  const result=dayWindow(p,cal.today+d*dayMinutes,cal).slots.find(s=>s.minute>=minute)
  if(result)return labels[d]+' '+shortClock(result.at)
 }
 return '—'
}

function slotTimes(slots,limit=2){
 return slots.slice(0,limit).map(s=>shortClock(s.at)).join(t('common.separator'))+
  (slots.length>limit?t('plan.more',{count:slots.length-limit}):'')
}

function renderTimeline(view){
 const {rows,times,shared}=view
 const total=rows.reduce((n,r)=>n+r.slots.length,0)
 $('scheduleTotal').textContent=shared.length?t('plan.merged',{triggers:total,count:times.size}):t('plan.allDay',{count:total})
 for(const b of document.querySelectorAll('[data-day]'))b.setAttribute('aria-pressed',Number(b.dataset.day)===previewDay)
 $('foldTimeline').setAttribute('aria-expanded',!folded)
 $('foldTimeline').setAttribute('aria-label',folded?t('plan.expand'):t('plan.collapse'))
 $('timelinePlot').hidden=$('mergeInfo').hidden=folded
 const ticks=Array.from({length:9},(_,i)=>i*3)
 const axis=ticks.map(h=>'<span class="tick'+(h%6?' minor':'')+'" style="left:'+h*100/24+'%">'+String(h).padStart(2,'0')+'<span>:00</span></span>').join('')
 const grid=ticks.map(h=>'<i class="gridline'+(h%6?' minor':'')+'" style="left:'+h*100/24+'%"></i>').join('')
 const pct=m=>m*100/dayMinutes+'%'
 const lines=rows.map(({p,i,blocks,slots})=>{
  const bars=blocks.map(([a,b])=>'<span class=slotBar style="left:'+pct(a)+';width:'+pct(b-a)+'"></span>').join('')
  const hits=slots.map(s=>'<i style="left:'+pct(s.at)+'" class="slotPoint'+(times.get(s.minute).plans.length>1?' simultaneous':'')+'"></i>').join('')
  const label=escapeHTML(p.Name)
  return '<button class="planLane" data-op="edit" data-id="'+escapeHTML(p.ID)+'" style="--key:'+planColors[i%planColors.length]+'" title="'+label+' · '+slotTimes(slots,12)+'"><span class=laneName><i class=planDot></i><span>'+label+'</span></span>'+
   '<span aria-hidden=true class="laneTrack'+(p.Interval<25?' dense':'')+'">'+grid+bars+hits+'</span><span class=laneTotal>'+t('plan.slots',{count:slots.length})+'</span></button>'
 }).join('')
 $('timelinePlot').innerHTML=lines?'<div class=planAxis aria-hidden=true><div>'+axis+'</div></div>'+lines:'<div class="muted planEmpty">'+t('plan.noEnabled')+'</div>'
 if(!shared.length){$('mergeInfo').replaceChildren();showMerge=false;return}
 const grouped=new Map()
 for(const s of shared){
  const key=JSON.stringify(s.plans.map(p=>p.ID))
  if(!grouped.has(key))grouped.set(key,[])
  grouped.get(key).push(s)
 }
 const details=[...grouped.values()].map(slots=>{
  const plans=slots[0].plans,last=plans.at(-1)
  const tests=plans.flatMap(p=>p.Items.map(k=>[parameters.signature(k,p.Params?.[k]),parameters.describe(k,p.Params?.[k])]))
  const unique=[...new Map(tests).values()]
  const removed=tests.length-unique.length
  return '<div class="row mergeDetail"><div><b>'+plans.map(p=>escapeHTML(p.Name)).join(' + ')+'</b><small>'+slotTimes(slots,6)+' · '+
   t('plan.mergedTests',{count:unique.length})+(removed?' · '+t('plan.duplicates',{count:removed}):'')+
   '</small><small>'+escapeHTML(unique.join(t('common.separator')))+'</small></div><button data-op="shift" data-id="'+escapeHTML(last.ID)+'">'+
   escapeHTML(t('plan.shiftName',{plan:last.Name}))+planIcon('arrow')+'</button></div>'
 }).join('')
 $('mergeInfo').innerHTML='<button class=mergeButton data-op=merge aria-expanded="'+showMerge+'"><span><i></i>'+t('plan.simultaneous',{times:slotTimes(shared)})+'</span><span>'+
  (showMerge?t('plan.hideDetails'):t('plan.viewMerge'))+planIcon('arrow')+'</span></button>'+(showMerge?details:'')
}

function planPeriod(p){
 if(p.Unlimited)return t('plan.noEnd',{start:p.Start})
 if(p.DurationMinutes>=dayMinutes){
  const min=p.DurationMinutes%60
  return t('plan.long',{start:p.Start,hours:Math.floor(p.DurationMinutes/60)})+(min?' '+t('time.minutes',{value:min}):'')
 }
 return p.Start+' – '+(p.End<p.Start?'<em>'+t('time.next')+'</em> ':'')+p.End
}
function renderPlanList(cal,now){
 const plans=state.Plans
 $('scheduleCount').textContent=t('plan.enabledCount',{enabled:plans.filter(p=>p.Enabled).length,total:plans.length})
 const headings=[t('plan.title'),t('plan.window'),t('plan.interval'),t('plan.next'),t('plan.on'),t('plan.actions')]
 const head='<div class="scheduleRow scheduleLabels">'+headings.map(s=>'<span>'+s+'</span>').join('')+'</div>'
 const rows=plans.map((p,i)=>{
  const label=escapeHTML(p.Name),id=escapeHTML(p.ID)
  const when=planPeriod(p),interval=t('time.minutes',{value:p.Interval}),next=nextSlot(p,cal,now)
  const items=p.Items.map(k=>names[k])
  const icon=(op,verb)=>'<button class=planIcon data-op="'+op+'" data-id="'+id+'" aria-label="'+verb+' '+label+'" title="'+verb+'">'+planIcon(op)+'</button>'
  return '<div class="scheduleRow'+(p.Enabled?'':' disabledPlan')+'" style="--key:'+planColors[i%planColors.length]+'">'+
   '<button class=planTitle data-op=edit data-id="'+id+'" title="'+label+' · '+items.join(', ')+'"><i class=planDot></i><span><strong>'+label+'</strong>'+(p.AutoName?'':'<small>'+items.slice(0,2).join(t('common.separator'))+(items.length>2?' +'+(items.length-2):'')+'</small>')+'</span></button>'+
   '<div class=planPeriod>'+when+'<small>'+interval+'</small></div><span>'+interval+'</span><span>'+next+'</span>'+
   '<label class=toggleBox><input type=checkbox role=switch data-toggle="'+id+'" aria-label="'+t('plan.enable')+' '+label+'" '+(p.Enabled?'checked':'')+'></label>'+
   '<div class=planTools>'+icon('edit',t('common.edit'))+icon('copy',t('common.copy'))+'</div>'+
   '<div class=smallSchedule><span>'+when+'</span><span>'+interval+'</span><span>'+(p.Enabled?t('plan.nextTime',{time:next}):next)+'</span></div></div>'
 }).join('')
 $('scheduleList').innerHTML=rows?head+rows:'<div class="muted planEmpty">'+t('plan.empty')+'</div>'
}

function renderSchedules(now=new Date()){
 if(page!=='schedule'||planDraft)return
 const key=JSON.stringify([Math.floor(now/60000),ui.language,displayClock.zone,state.Plans,previewDay,folded,showMerge])
 if(planViewKey===key)return
 planViewKey=key
 $('planZone').textContent=zoneLabel(displayClock.zone)+' · '+displayClock.offset(now)
 const cal=calendar(displayClock,now)
 renderTimeline(daySchedule(state.Plans,cal,previewDay))
 renderPlanList(cal,now)
}

function planSummary({Start,End,DurationMinutes,Interval,Unlimited}){
 const times=Math.ceil(DurationMinutes/Interval)
 if(Unlimited)return t('plan.continuous',{start:previewDate(Start)+' '+Start})
 const days=endDay(Start,DurationMinutes)
 if(DurationMinutes>=dayMinutes){
  const date=previewDate(Start)
  return date+' '+Start+' – '+addDays(date,days)+' '+End+' · '+t('plan.total',{count:times})
 }
 const finish=(days?dayLabel(days)+' ':'')+End
 return t('plan.perDay',{count:times,finish})
}

// Keep whole test names inside the server's 40-character limit. The name
// describes the window, not the date on which a continuous plan was enabled.
function suggestedPlanName({Start,End,DurationMinutes,Unlimited},items,suffix=''){
 const days=Unlimited?0:endDay(Start,DurationMinutes)
 const until=Unlimited?t('plan.unlimited'):(days?dayLabel(days)+' ':'')+End
 const span=Start+'–'+until
 const labels=items.map(k=>names[k])
 if(!labels.length)return span
 for(let n=labels.length;n>0;n--){
  const rest=n===labels.length?'':t('plan.additional',{count:labels.length-n})
  const value=span+' · '+labels.slice(0,n).join(t('common.separator'))+rest+suffix
  if(value.length<=40)return value
 }
 return (span+' · '+t('count.tests',{count:labels.length})).slice(0,40-suffix.length)+suffix
}
function syncPlanName(win){
 const field=$('planName')
 $('autoPlanName').hidden=automaticName
 if(!automaticName||!win.Start||(!win.Unlimited&&!win.End))return
 const items=itemsOf(formPages.schedule)
 let name=suggestedPlanName(win,items)
 if(planDraft.ID&&planDraft.AutoName&&planDraft.Start===win.Start&&planLength(planDraft)===(win.Unlimited?Infinity:win.DurationMinutes)&&planDraft.Items.join()===items.join()){
  name=planDraft.Name
 }else if(items.length){
  const taken=new Set(state.Plans.filter(p=>p.ID!==planDraft.ID).map(p=>p.Name))
  for(let n=2;taken.has(name);n++)name=suggestedPlanName(win,items,' ('+n+')')
 }
 if(field.value!==name)field.value=name
}
function previewOverlaps(error,win){
 const box=$('planOverlap')
 box.hidden=true
 if(error||!$('enable').checked)return
 const others=state.Plans.filter(p=>p.ID!==planDraft.ID&&p.Enabled)
 if(!others.length)return
 const draft={...win,StartDate:previewDate(win.Start),Enabled:true}
 const cal=calendar(displayClock,new Date())
 for(const day of [previewDay,1-previewDay]){
  const shared=daySchedule([...others,draft],cal,day).shared.filter(s=>s.plans.includes(draft))
  if(!shared.length)continue
  const peers=[...new Set(shared.flatMap(s=>s.plans.filter(p=>p!==draft).map(p=>p.Name)))].join(' + ')
  const times=(day?t('time.tomorrow'):t('time.today'))+' '+slotTimes(shared,3)
  box.querySelector('span').textContent=t('plan.overlap',{times,plans:peers})
  box.hidden=false
  break
 }
}

function planNotice(message,token='',error=false){
 undoToken=token
 $('planNotice').hidden=!message
 $('planNotice').classList.toggle('danger',error)
 ui.message($('planNotice').querySelector('span'),message)
 $('undoPlan').hidden=!token
}
function closePlanQuestion(){
 $('planQuestion').hidden=true
 $('planActions').hidden=false
}
function returnToPlans(){
 dirty.delete('schedule')
 followStart=false
 planDraft=null
 closePlanQuestion()
 $('unsaved').hidden=page==='schedule'||!dirty.has(page)
 planViewKey=''
 if(page==='schedule'){
  syncPage()
  renderSchedules()
  window.scrollTo(0,0)
 }
}
function askPlan(remove,focus=true){
 $('planQuestion').dataset.remove=String(remove)
 $('planQuestion').hidden=false
 $('planActions').hidden=true
 $('planQuestion').querySelector('span').textContent=remove?t('plan.confirmDelete',{plan:planDraft.Name}):t('plan.confirmDiscard')
 $('planConfirm').textContent=remove?t('plan.remove'):t('plan.discard')
 $('planConfirm').onclick=()=>remove?changePlan('delete',planDraft):returnToPlans()
 if(focus)$('planContinue').focus()
}
function cancelPlan(){
 if(planBusy||$('schedulePage').querySelector('fieldset').disabled)return
 if(dirty.has('schedule'))askPlan(false)
 else returnToPlans()
}
function shiftPlan(){
 followStart=false
 $('start').value=shortClock(clockMinutes($('start').value)+5)
 $('start').dispatchEvent(new Event('input',{bubbles:true}))
}
function openPlan(plan,op){
 planNotice()
 if(op==='copy'){
  planDraft={...plan,ID:undefined,Revision:undefined,StartDate:'',Enabled:false,Name:'',AutoName:true}
 }else planDraft=plan||{Name:'',AutoName:true,Enabled:true,Interval:30,Items:presets.peak}
 syncPage()
 resetDraft('schedule')
 if(op==='shift')shiftPlan()
 window.scrollTo(0,0)
 if(!matchMedia('(pointer:coarse)').matches)$('planEditorTitle').focus({preventScroll:true})
}
async function finishPlan(response,message){
 const token=response?JSON.parse(response).Undo:''
 if(planDraft)returnToPlans()
 planNotice(message,token)
 await refresh()
}
async function changePlan(op,p,enabled){
 if(planBusy)return
 planBusy=true
 const field=$('schedulePage').querySelector('fieldset')
 field.disabled=$('scheduleOverview').inert=true
 try{
  const payload=op==='undo'?{Undo:undoToken}:{ID:p.ID,Revision:p.Revision,Enabled:enabled}
  const result=await api('plans/'+op,payload)
  await finishPlan(result,()=>{
   const msg=op==='undo'?t('plan.undone'):
    op==='delete'?t('plan.deleted'):enabled?t('plan.activated'):t('plan.deactivated')
   return p?msg+' · '+p.Name:msg
  })
 }catch(e){
  if(planDraft){closePlanQuestion();feedback(formPages.schedule,()=>apiError(e),true)}
  else planNotice(()=>apiError(e),'',true)
  planViewKey=''
  renderSchedules()
  await refresh()
 }finally{
  field.disabled=$('scheduleOverview').inert=planBusy=false
  if(op==='toggle'&&page==='schedule'&&!planDraft){
   const toggle=[...$('scheduleList').querySelectorAll('[data-toggle]')].find(input=>input.dataset.toggle===p.ID)
   toggle?.focus({preventScroll:true})
  }
 }
}
function initSchedules(){
 $('addSchedule').onclick=()=>openPlan()
 $('removePlan').onclick=()=>askPlan(true)
 $('undoPlan').onclick=()=>changePlan('undo')
 $('planContinue').onclick=closePlanQuestion
 $('shiftPlan').onclick=shiftPlan
 $('foldTimeline').onclick=()=>{folded=!folded;renderSchedules()}
 for(const button of document.querySelectorAll('[data-day]'))button.onclick=()=>{previewDay=Number(button.dataset.day);renderSchedules()}
 $('scheduleOverview').addEventListener('click',ev=>{
  const button=ev.target.closest('button[data-op]')
  if(!button)return
  if(button.dataset.op==='merge'){
   showMerge=!showMerge
   renderSchedules()
   $('mergeInfo').querySelector('button')?.focus({preventScroll:true})
   return
  }
  const p=state.Plans.find(p=>p.ID===button.dataset.id)
  if(p)openPlan(p,button.dataset.op)
 })
 $('scheduleList').onchange=ev=>{
  const p=state.Plans.find(p=>p.ID===ev.target.dataset.toggle)
  if(p)changePlan('toggle',p,ev.target.checked)
 }
 $('schedulePage').addEventListener('keydown',ev=>{
  if(ev.key!=='Escape'||planBusy)return
  ev.preventDefault()
  if($('planQuestion').hidden)cancelPlan()
  else closePlanQuestion()
 })
}

// Keep whole days in the duration even when the clock wraps past midnight.
const dayMinutes=24*60
let followStart=false,previewMinute='',automaticName=false
function clockMinutes(value){
 const [hours,minutes]=value.split(':').map(Number)
 return hours*60+minutes
}
function durationValue(){
 const hours=$('durationHours').valueAsNumber,minutes=$('durationMinutes').valueAsNumber
 if(!Number.isInteger(hours)||hours<0||!Number.isInteger(minutes)||minutes<0||minutes>59)return NaN
 if(!Number.isSafeInteger(hours*60+minutes))return NaN
 return hours*60+minutes
}
function setDuration(minutes){
 $('durationHours').value=Math.floor(minutes/60)
 $('durationMinutes').value=minutes%60
}
function setStartNow(){
 followStart=true
 $('start').value=displayClock.time(new Date()).slice(11,16)
}
function endDay(start,duration){
 return Math.floor(duration/dayMinutes)+Math.floor((clockMinutes(start)+duration%dayMinutes)/dayMinutes)
}
function dayLabel(days){
 if(!days)return ''
 return days===1?t('time.next'):t('time.later',{count:days})
}
function addDays(date,days){
 const d=new Date(date+'T00:00:00Z')
 d.setUTCDate(d.getUTCDate()+days)
 return Number.isFinite(d.getTime())?d.toISOString().split('T')[0]:dayLabel(days)
}
function previewDate(start){
 const plan=planDraft
 if(plan.Enabled&&plan.StartDate&&plan.Start===start)return plan.StartDate
 const now=displayClock.time(new Date())
 return addDays(now.slice(0,10),start<now.slice(11,16)?1:0)
}
function scheduleLabel(start,end,interval,duration,unlimited,date){
 const suffix=' · '+t('plan.every',{value:interval})
 if(unlimited)return t('plan.noEnd',{start:date+' '+start})+suffix
 if(duration>=dayMinutes)return date+' '+start+' – '+addDays(date,endDay(start,duration))+' '+end+suffix
 return t('plan.daily',{range:start+' – '+(end<start?t('time.next')+' ':'')+end})+suffix
}
function planWindow(){
 const Start=$('start').value,Unlimited=$('unlimited').checked,Interval=$('interval').valueAsNumber
 const DurationMinutes=Unlimited?0:durationValue()
 const End=Start&&DurationMinutes?shortClock(clockMinutes(Start)+DurationMinutes%dayMinutes):''
 return {Start,End,Unlimited,DurationMinutes,Interval}
}
function timeError({Start,Unlimited,DurationMinutes,Interval}){
 if(!Start)return t('plan.startRequired')
 if(!Unlimited&&!DurationMinutes)return t('plan.durationError')
 if(!Number.isInteger(Interval)||Interval<5||Interval>240)return t('plan.intervalError')
 return ''
}
function updateWindowPreview(){
 if(!planDraft)return
 previewMinute=displayClock.time(new Date()).slice(0,16)
 const win=planWindow(),error=timeError(win)
 const {Unlimited}=win
 $('durationHours').disabled=$('durationMinutes').disabled=Unlimited
 $('openEnded').hidden=!Unlimited
 $('windowPreview').className=error?'danger':'muted'
 const zone=displayClock.zone===defaultZone?t('time.beijing'):displayClock.zone
 const preview=error||planSummary(win)+' · '+zone
 if($('windowPreview').textContent!==preview)$('windowPreview').textContent=preview
 syncPlanName(win)
 previewOverlaps(error,win)
 $('savePlan').disabled=!!error||!itemsOf(formPages.schedule).length
}
