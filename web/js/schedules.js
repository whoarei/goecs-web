// All scheduling decisions belong to the server. The browser projects the
// same calendar-minute rules for the list and the unsaved editor.
let planDraft=null,previewDay=0,timelineDay='',folded=false,showMerge=false,planViewKey='',undoToken='',planBusy=false
const planColors=['#0c9780','#397fda','#805cc8','#c95879','#238da9','#758d2e']
const planIcon=name=>'<svg class="icon" aria-hidden="true"><use href="#i-'+name+'"/></svg>'
const shortClock=m=>String(Math.floor(m%1440/60)).padStart(2,'0')+':'+String(m%60).padStart(2,'0')
const localDay=date=>Date.parse(date+'T00:00:00Z')/60000
const isoDay=minute=>new Date(minute*60000).toISOString().slice(0,10)
const singleRound=p=>!!p.Repeat&&p.Interval===0&&!p.End&&!p.DurationMinutes&&!p.Unlimited
const planLength=p=>singleRound(p)?1:p.Unlimited?Infinity:p.DurationMinutes||(clockMinutes(p.End)-clockMinutes(p.Start)+dayMinutes)%dayMinutes
function runSource(run){
 if(run.Triggers?.length)return escapeHTML(run.Triggers.map(ref=>ref.Name).join(' + '))
 return run.Source==='手动'?t('history.manual'):t('history.scheduled')
}

// Keep the x-axis in local clock time but group by actual Unix minute. A
// spring gap has no matching instant, a repeated autumn minute can have two.
function calendar(clock,now){
 const today=localDay(clock.time(now).slice(0,10))
 const local=minute=>Date.parse(clock.time(new Date(minute*60000)).slice(0,16).replace(' ','T')+'Z')/60000
 // An explicitly selected day may be months away, in a different UTC offset.
 const offsets=new Map(),cache=new Map()
 function instants(wall){
  if(!cache.has(wall)){
   const day=Math.floor(wall/dayMinutes)*dayMinutes
   if(!offsets.has(day)){
    const candidates=new Set()
    for(let m=day-dayMinutes;m<=day+2*dayMinutes;m+=720)candidates.add(local(m)-m)
    offsets.set(day,[...candidates])
   }
   const times=offsets.get(day).map(off=>wall-off)
   cache.set(wall,times.length===1?times:times.filter(u=>local(u)===wall).sort((a,b)=>a-b))
  }
  return cache.get(wall)
 }
 return {today,instants,minute:Math.floor(now.getTime()/60000)}
}

function windowSlots(p,first,from,to,day,cal){
 const step=p.Interval||dayMinutes,slots=[]
 for(let wall=first+Math.ceil((from-first)/step)*step;wall<to;wall+=step){
  for(const minute of cal.instants(wall)){
   slots.push({minute,at:wall-day})
   if(singleRound(p))break
  }
 }
 return slots.sort((a,b)=>a.minute-b.minute)
}

function dayWindow(p,day,cal){
 const slots=[],blocks=[]
 const start=clockMinutes(p.Start),len=planLength(p)
 const starts=len>=dayMinutes?[localDay(p.StartDate)+start]:[day-dayMinutes+start,day+start]
 for(const first of starts){
  if(p.Dates?.length&&!p.Dates.includes(isoDay(first)))continue
  const from=Math.max(first,day),to=Math.min(first+len,day+dayMinutes)
  if(from>=to)continue
  blocks.push([from-day,to-day])
  slots.push(...windowSlots(p,first,from,to,day,cal))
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

// Include the following day only for windows that actually cross midnight.
function candidateDays(p,cal){
 if(!p.Dates?.length)return [0,1,2]
 const offsets=new Set()
 const overnight=clockMinutes(p.Start)+planLength(p)>dayMinutes
 for(const date of p.Dates){
  const d=(localDay(date)-cal.today)/dayMinutes
  if(d>=0)offsets.add(d)
  if(overnight&&d>=-1)offsets.add(d+1)
 }
 return [...offsets]
}
function dayName(cal,d){
 return [t('time.today'),t('time.tomorrow'),t('time.afterTomorrow')][d]||isoDay(cal.today+d*dayMinutes)
}
function nextSlot(p,cal){
 if(!p.Enabled)return t('plan.off')
 for(const d of candidateDays(p,cal)){
  const result=dayWindow(p,cal.today+d*dayMinutes,cal).slots.find(s=>s.minute>=cal.minute)
  if(result)return dayName(cal,d)+' '+shortClock(result.at)
 }
 return '—'
}

function slotTimes(slots,limit=2){
 return slots.slice(0,limit).map(s=>shortClock(s.at)).join(t('common.separator'))+
  (slots.length>limit?t('plan.more',{count:slots.length-limit}):'')
}

function renderTimeline(view,cal){
 const {rows,times,shared}=view
 const total=rows.reduce((n,r)=>n+r.slots.length,0)
 $('scheduleTotal').textContent=shared.length?t('plan.merged',{triggers:total,count:times.size}):t('plan.allDay',{count:total})
 for(const b of document.querySelectorAll('[data-day]'))b.setAttribute('aria-pressed',Number(b.dataset.day)===previewDay)
 $('timelineDate').setAttribute('aria-label',t('plan.previewDate'))
 $('timelineDate').min=isoDay(cal.today)
 $('timelineDate').value=isoDay(cal.today+previewDay*dayMinutes)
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
   '<span aria-hidden=true class="laneTrack'+(p.Interval&&p.Interval<25?' dense':'')+'">'+grid+bars+hits+'</span><span class=laneTotal>'+t('plan.slots',{count:slots.length})+'</span></button>'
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
 const range=singleRound(p)?p.Start:p.Start+' – '+(p.End<p.Start?'<em>'+t('time.next')+'</em> ':'')+p.End
 const days=p.Repeat==='once'?p.Dates[0]:p.Repeat==='dates'?t('plan.selected',{count:p.Dates.length}):t('plan.everyDay')
 return '<em>'+days+'</em> '+range
}
function renderPlanList(cal){
 const plans=state.Plans
 $('scheduleCount').textContent=t('plan.enabledCount',{enabled:plans.filter(p=>p.Enabled).length,total:plans.length})
 const headings=[t('plan.title'),t('plan.window'),t('plan.interval'),t('plan.next'),t('plan.on'),t('plan.actions')]
 const head='<div class="scheduleRow scheduleLabels">'+headings.map(s=>'<span>'+s+'</span>').join('')+'</div>'
 const rows=plans.map((p,i)=>{
  const label=escapeHTML(p.Name),id=escapeHTML(p.ID)
  const when=planPeriod(p),interval=singleRound(p)?t('plan.single'):t('time.minutes',{value:p.Interval}),next=nextSlot(p,cal)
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
 const cal=calendar(displayClock,now)
 if(timelineDay){
  previewDay=Math.max(0,(localDay(timelineDay)-cal.today)/dayMinutes)
  if(!previewDay)timelineDay=''
 }
 const key=JSON.stringify([Math.floor(now/60000),ui.language,displayClock.zone,state.Plans,previewDay,folded,showMerge])
 if(planViewKey===key)return
 planViewKey=key
 $('planZone').textContent=zoneLabel(displayClock.zone)+' · '+displayClock.offset(now)
 renderTimeline(daySchedule(state.Plans,cal,previewDay),cal)
 renderPlanList(cal)
}

// Most dates have the same number of rounds. Only expand all the slots
// if a clock transition affects the first or last instant or their span.
function roundsOn(p,date,cal){
 const first=localDay(date)+clockMinutes(p.Start)
 const count=Math.ceil(p.DurationMinutes/p.Interval)
 const span=(count-1)*p.Interval
 const a=cal.instants(first),b=cal.instants(first+span)
 if(a.length===1&&b.length===1&&b[0]-a[0]===span)return count
 return windowSlots(p,first,first,first+p.DurationMinutes,localDay(date),cal).length
}
function planSummary(p,cal){
 const {Start,End,DurationMinutes,Interval,Unlimited,Dates}=p
 if(singleRound(p)){
  if(!Dates?.length)return t('plan.daily',{range:Start})+' · '+t('plan.single')
  return t('plan.total',{count:Dates.length})+' · '+t('plan.lastSingle',{time:Dates.at(-1)+' '+Start})
 }
 const times=Math.ceil(DurationMinutes/Interval)
 if(Unlimited)return t('plan.continuous',{start:previewDate(Start)+' '+Start})
 const days=endDay(Start,DurationMinutes)
 if(DurationMinutes>=dayMinutes){
  const date=previewDate(Start)
  return date+' '+Start+' – '+addDays(date,days)+' '+End+' · '+t('plan.total',{count:times})
 }
 const finish=(days?dayLabel(days)+' ':'')+End
 if(Dates?.length){
  const counts=Dates.map(date=>roundsOn(p,date,cal))
  if(counts.some(n=>n!==times))return t('plan.total',{count:counts.reduce((a,b)=>a+b,0)})+' · '+t('plan.clockChange')
  const last=(times-1)*Interval+clockMinutes(Start)
  const at=(last>=dayMinutes?t('time.next')+' ':'')+shortClock(last)
  return t('plan.total',{count:times*Dates.length})+' · '+t('plan.perDate',{count:times,finish})+' · '+t('plan.lastBatch',{time:at})
 }
 return t('plan.perDay',{count:times,finish})
}

// Keep whole test names inside the server's 40-character limit. The name
// describes the window, not the date on which a continuous plan was enabled.
function suggestedPlanName({Start,End,DurationMinutes,Unlimited,Repeat},items,suffix=''){
 const days=Unlimited?0:endDay(Start,DurationMinutes)
 const until=Unlimited?t('plan.unlimited'):(days?dayLabel(days)+' ':'')+End
 const span=End||Unlimited?Start+'–'+until:Start+' · '+(Repeat==='once'?t('plan.once'):Repeat==='dates'?t('plan.dates'):t('plan.everyDay'))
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
 if(!automaticName||!win.Start||(!singleRound(win)&&!win.Unlimited&&!win.End))return
 const items=itemsOf(formPages.schedule)
 let name=suggestedPlanName(win,items)
 const sameWindow=planDraft.Start===win.Start&&planLength(planDraft)===planLength(win)&&
  singleRound(planDraft)===singleRound(win)&&(!singleRound(win)||planDraft.Repeat===win.Repeat)
 if(planDraft.ID&&planDraft.AutoName&&sameWindow&&planDraft.Items.join()===items.join()){
  name=planDraft.Name
 }else if(items.length){
  const taken=new Set(state.Plans.filter(p=>p.ID!==planDraft.ID).map(p=>p.Name))
  for(let n=2;taken.has(name);n++)name=suggestedPlanName(win,items,' ('+n+')')
 }
 if(field.value!==name)field.value=name
}
function previewOverlaps(error,win,cal){
 const box=$('planOverlap')
 box.hidden=true
 if(error||!$('enable').checked)return
 const others=state.Plans.filter(p=>p.ID!==planDraft.ID&&p.Enabled)
 if(!others.length)return
 const draft={...win,StartDate:previewDate(win.Start),Enabled:true}
 const days=draft.Dates?.length?candidateDays(draft,cal):new Set([previewDay,0,1,...others.flatMap(p=>candidateDays(p,cal))])
 for(const day of days){
  const shared=daySchedule([...others,draft],cal,day).shared.filter(s=>s.minute>=cal.minute&&s.plans.includes(draft))
  if(!shared.length)continue
  const peers=[...new Set(shared.flatMap(s=>s.plans.filter(p=>p!==draft).map(p=>p.Name)))].join(' + ')
  const times=dayName(cal,day)+' '+slotTimes(shared,3)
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
 if($('start').value>='23:55')datePicker.shiftDay()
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
 $('timelineDate').onchange=ev=>{
  timelineDay=ev.target.validity.valid?ev.target.value:''
  previewDay=0
  planViewKey=''
  renderSchedules()
 }
 $('previewPlan').onclick=()=>datePicker.preview()
 for(const button of document.querySelectorAll('[data-day]'))button.onclick=()=>{timelineDay='';previewDay=Number(button.dataset.day);renderSchedules()}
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
function scheduleLabel(p){
 const {Start:start,End:end,Interval:interval,DurationMinutes:duration,Unlimited:unlimited,StartDate:date}=p
 const suffix=singleRound(p)?'':' · '+t('plan.every',{value:interval})
 if(unlimited)return t('plan.noEnd',{start:date+' '+start})+suffix
 if(duration>=dayMinutes)return date+' '+start+' – '+addDays(date,endDay(start,duration))+' '+end+suffix
 const range=singleRound(p)?start:start+' – '+(end<start?t('time.next')+' ':'')+end
 if(p.Dates?.length)return (p.Repeat==='once'?p.Dates[0]:t('plan.selected',{count:p.Dates.length}))+' · '+range+suffix
 return t('plan.daily',{range})+suffix
}
function planWindow(){
 const {mode,dates}=datePicker
 const Start=$('start').value,Dates=dates
 if(mode==='once'||$('frequency').value==='single')return {Repeat:mode,Dates,Start,End:'',Interval:0,DurationMinutes:0,Unlimited:false}
 // Zero is reserved for explicitly selecting one round. Never let a
 // blank or zero interval in the batch editor change the user's choice.
 const Unlimited=mode==='daily'&&$('unlimited').checked,Interval=$('interval').valueAsNumber||NaN
 const DurationMinutes=Unlimited?0:durationValue()
 const End=Start&&DurationMinutes?shortClock(clockMinutes(Start)+DurationMinutes%dayMinutes):''
 const Repeat=mode==='daily'&&(Unlimited||DurationMinutes>=dayMinutes)?'continuous':mode
 return {Repeat,Dates,Start,End,Unlimited,DurationMinutes,Interval}
}
function timeError(win,cal=calendar(displayClock,new Date())){
 const {Start,Unlimited,DurationMinutes,Interval,Repeat,Dates}=win
 if(!Start)return t('plan.startRequired')
 if(Repeat==='dates'&&Dates.length<2)return t('plan.pickDates')
 if(!singleRound(win)){
  if(!Number.isInteger(Interval)||Interval<5||Interval>240)return t('plan.intervalError')
  if(!Unlimited&&!DurationMinutes)return t('plan.durationError')
  if(Repeat==='dates'&&DurationMinutes>=dayMinutes)return t('plan.tooLong')
 }
 if(Dates?.length){
  const now=displayClock.time(new Date()).slice(0,16)
  const retained=new Set(planDraft.ID?planDraft.Dates:[])
  for(const date of Dates){
   const first=date+' '+Start
   if(first<now&&(!retained.has(date)||date+' '+planDraft.Start>=now))return t('plan.past',{time:first})
   if(first>=now&&singleRound(win)){
    const instant=cal.instants(localDay(date)+clockMinutes(Start))[0]
    if(instant===undefined)return t('plan.missing',{time:first})
    if(instant<cal.minute)return t('plan.past',{time:first})
   }
  }
  const end=localDay(Dates.at(-1))+clockMinutes(Start)+planLength(win)
  if($('enable').checked&&end<=cal.today+clockMinutes(now.slice(11)))return t('error.dates_elapsed')
 }
 return ''
}
function updateWindowPreview(){
 if(!planDraft)return
 const now=new Date(),cal=calendar(displayClock,now)
 previewMinute=displayClock.time(now).slice(0,16)
 const win=planWindow(),error=timeError(win,cal)
 datePicker.render(win,cal)
 const {Unlimited}=win
 $('durationHours').disabled=$('durationMinutes').disabled=Unlimited
 $('openEnded').hidden=!Unlimited
 $('windowPreview').className=error&&win.Dates?.length!==0?'invalid':''
 const zone=displayClock.zone===defaultZone?t('time.beijing'):displayClock.zone
 const preview=error||planSummary(win,cal)
 if($('windowPreview').textContent!==preview)$('windowPreview').textContent=preview
 const draft={...win,StartDate:previewDate(win.Start),Enabled:$('enable').checked}
 const next=draft.Enabled?t('plan.nextTime',{time:error?'—':nextSlot(draft,cal)}):t('plan.off')
 $('planNext').textContent=next+' · '+zone
 $('previewPlan').disabled=!!error
 syncPlanName(win)
 previewOverlaps(error,win,cal)
 $('savePlan').disabled=!!error||!itemsOf(formPages.schedule).length
}

if(typeof module!=='undefined')module.exports={calendar,dayWindow,daySchedule,candidateDays,windowSlots,localDay,planLength,isoDay,singleRound,timeError,roundsOn}
