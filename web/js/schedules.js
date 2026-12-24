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
 return t(escapeHTML(run.Source),run.Source==='手动'?'Manual':'Scheduled')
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
 if(!p.Enabled)return t('已停用','Off')
 const minute=Math.floor(now.getTime()/60000)
 const labels=[t('今天','Today'),t('明天','Tomorrow'),t('后天','In 2 days')]
 for(let d=0;d<labels.length;d++){
  const result=dayWindow(p,cal.today+d*dayMinutes,cal).slots.find(s=>s.minute>=minute)
  if(result)return labels[d]+' '+shortClock(result.at)
 }
 return '—'
}

function slotTimes(slots,limit=2){
 return slots.slice(0,limit).map(s=>shortClock(s.at)).join(t('、',', '))+
  (slots.length>limit?t(' 等 '+slots.length+' 个时刻',' and '+(slots.length-limit)+' more'):'')
}

function renderTimeline(view){
 const {rows,times,shared}=view
 const total=rows.reduce((n,r)=>n+r.slots.length,0)
 $('scheduleTotal').textContent=shared.length?t(total+' 次触发 · 合并后 '+times.size+' 次测评',total+' triggers · '+times.size+' runs after merging'):t('全天 '+total+' 次测评',total+' runs all day')
 for(const b of document.querySelectorAll('[data-day]'))b.setAttribute('aria-pressed',Number(b.dataset.day)===previewDay)
 $('foldTimeline').setAttribute('aria-expanded',!folded)
 $('foldTimeline').setAttribute('aria-label',folded?t('展开时间轴','Expand timeline'):t('收起时间轴','Collapse timeline'))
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
   '<span aria-hidden=true class="laneTrack'+(p.Interval<25?' dense':'')+'">'+grid+bars+hits+'</span><span class=laneTotal>'+slots.length+t(' 次','×')+'</span></button>'
 }).join('')
 $('timelinePlot').innerHTML=lines?'<div class=planAxis aria-hidden=true><div>'+axis+'</div></div>'+lines:'<div class="muted planEmpty">'+t('暂无启用的计划','No enabled schedules')+'</div>'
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
   t('每次合并为 '+unique.length+' 项',unique.length+' tests per run')+(removed?t('，去掉 '+removed+' 个重复项',' · '+removed+' duplicates removed'):'')+
   '</small><small>'+escapeHTML(unique.join(t('、',', ')))+'</small></div><button data-op="shift" data-id="'+escapeHTML(last.ID)+'">'+
   t('将「'+escapeHTML(last.Name)+'」推迟 5 分钟','Shift “'+escapeHTML(last.Name)+'” by 5 min')+planIcon('arrow')+'</button></div>'
 }).join('')
 $('mergeInfo').innerHTML='<button class=mergeButton data-op=merge aria-expanded="'+showMerge+'"><span><i></i>'+slotTimes(shared)+t(' 有计划同时触发',' · simultaneous triggers')+'</span><span>'+
  (showMerge?t('收起详情','Hide details'):t('查看合并','View merge'))+planIcon('arrow')+'</span></button>'+(showMerge?details:'')
}

function planPeriod(p){
 if(p.Unlimited)return p.Start+t(' 起 · 不限时',' · No end')
 if(p.DurationMinutes>=dayMinutes){
  const min=p.DurationMinutes%60
  return p.Start+t(' 起 · ',' · ')+Math.floor(p.DurationMinutes/60)+t(' 小时',' h')+(min?' '+min+t(' 分',' min'):'')
 }
 return p.Start+' – '+(p.End<p.Start?'<em>'+t('次日','next day')+'</em> ':'')+p.End
}
function renderPlanList(cal,now){
 const plans=state.Plans
 $('scheduleCount').textContent=plans.filter(p=>p.Enabled).length+' / '+plans.length+t(' 已启用',' enabled')
 const headings=[t('计划名称','Schedule'),t('执行时段','Window'),t('间隔','Interval'),t('下次触发','Next trigger'),t('启用','On'),t('操作','Actions')]
 const head='<div class="scheduleRow scheduleLabels">'+headings.map(s=>'<span>'+s+'</span>').join('')+'</div>'
 const rows=plans.map((p,i)=>{
  const label=escapeHTML(p.Name),id=escapeHTML(p.ID)
  const when=planPeriod(p),interval=p.Interval+t(' 分钟',' min'),next=nextSlot(p,cal,now)
  const items=p.Items.map(k=>names[k])
  const icon=(op,verb)=>'<button class=planIcon data-op="'+op+'" data-id="'+id+'" aria-label="'+verb+' '+label+'" title="'+verb+'">'+planIcon(op)+'</button>'
  return '<div class="scheduleRow'+(p.Enabled?'':' disabledPlan')+'" style="--key:'+planColors[i%planColors.length]+'">'+
   '<button class=planTitle data-op=edit data-id="'+id+'" title="'+label+' · '+items.join(', ')+'"><i class=planDot></i><span><strong>'+label+'</strong>'+(p.AutoName?'':'<small>'+items.slice(0,2).join(t('、',', '))+(items.length>2?' +'+(items.length-2):'')+'</small>')+'</span></button>'+
   '<div class=planPeriod>'+when+'<small>'+interval+'</small></div><span>'+interval+'</span><span>'+next+'</span>'+
   '<label class=toggleBox><input type=checkbox role=switch data-toggle="'+id+'" aria-label="'+t('启用','Enable')+' '+label+'" '+(p.Enabled?'checked':'')+'></label>'+
   '<div class=planTools>'+icon('edit',t('编辑','Edit'))+icon('copy',t('复制','Copy'))+'</div>'+
   '<div class=smallSchedule><span>'+when+'</span><span>'+interval+'</span><span>'+(p.Enabled?t('下次 ','Next '):'')+next+'</span></div></div>'
 }).join('')
 $('scheduleList').innerHTML=rows?head+rows:'<div class="muted planEmpty">'+t('暂无计划。新建计划后可在这里单独启停。','Create your first schedule to manage it here.')+'</div>'
}

function renderSchedules(now=new Date()){
 if(page!=='schedule'||planDraft)return
 const key=JSON.stringify([Math.floor(now/60000),state.Settings.Language,displayClock.zone,state.Plans,previewDay,folded,showMerge])
 if(planViewKey===key)return
 planViewKey=key
 $('planZone').textContent=zoneLabel(displayClock.zone)+' · '+displayClock.offset(now)
 const cal=calendar(displayClock,now)
 renderTimeline(daySchedule(state.Plans,cal,previewDay))
 renderPlanList(cal,now)
}

function planSummary({Start,End,DurationMinutes,Interval,Unlimited}){
 const times=Math.ceil(DurationMinutes/Interval)
 if(Unlimited)return previewDate(Start)+' '+Start+t(' 开始 · 持续至停用',' · Runs until disabled')
 const days=endDay(Start,DurationMinutes)
 if(DurationMinutes>=dayMinutes){
  const date=previewDate(Start)
  return date+' '+Start+' – '+addDays(date,days)+' '+End+t(' · 共 '+times+' 次',' · '+times+' runs')
 }
 const finish=(days?dayLabel(days)+' ':'')+End
 return t('每天 '+times+' 次 · '+finish+' 结束',times+(times===1?' run':' runs')+' per day · Ends '+finish)
}

// Keep whole test names inside the server's 40-character limit. The name
// describes the window, not the date on which a continuous plan was enabled.
function suggestedPlanName({Start,End,DurationMinutes,Unlimited},items,suffix=''){
 const days=Unlimited?0:endDay(Start,DurationMinutes)
 const until=Unlimited?t('不限时','No end'):(days?dayLabel(days)+' ':'')+End
 const span=Start+'–'+until
 const labels=items.map(k=>names[k])
 if(!labels.length)return span
 for(let n=labels.length;n>0;n--){
  const rest=n===labels.length?'':t('等'+labels.length+'项',' +'+(labels.length-n))
  const value=span+' · '+labels.slice(0,n).join(t('、',', '))+rest+suffix
  if(value.length<=40)return value
 }
 return (span+' · '+labels.length+t(' 项',' tests')).slice(0,40-suffix.length)+suffix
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
  const times=(day?t('明天','Tomorrow'):t('今天','Today'))+' '+slotTimes(shared,3)
  box.querySelector('span').textContent=t(times+' 与「'+peers+'」同时触发，将合并测评。',times+' · Will merge with '+peers+'.')
  box.hidden=false
  break
 }
}

function planError(e){
 const code=e.message.trim()
 if(code==='invalid_time_zone')return t('服务器不支持此时区，请选择其他时区。','Unsupported time zone. Choose another.')
 if(code==='plan_changed')return t('计划已变化，请返回列表查看最新状态。','The schedule changed. Return to the list for the latest version.')
 if(code==='invalid_plan')return t('请检查计划名称、项目、时间和间隔。','Check the name, tests, times and interval.')
 if(code==='invalid_params')return t('测评参数无效，请检查选项及数值范围。','Check the test options and numeric ranges.')
 if(code==='save_failed')return t('保存失败，请检查磁盘空间和权限。','Save failed. Check disk space and permissions.')
 return e.message
}

function planNotice(message,token='',error=false){
 undoToken=token
 $('planNotice').hidden=!message
 $('planNotice').classList.toggle('danger',error)
 $('planNotice').querySelector('span').textContent=message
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
function askPlan(remove){
 $('planQuestion').hidden=false
 $('planActions').hidden=true
 $('planQuestion').querySelector('span').textContent=remove?t('删除「'+planDraft.Name+'」？已启动的测评和历史记录会保留。','Delete “'+planDraft.Name+'”? Active runs and history will be kept.'):t('放弃本次修改？','Discard changes?')
 $('planConfirm').textContent=remove?t('确认删除','Delete'):t('放弃修改','Discard')
 $('planConfirm').onclick=()=>remove?changePlan('delete',planDraft):returnToPlans()
 $('planContinue').focus()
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
 planNotice('')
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
  const msg=op==='undo'?t('已撤销上次计划修改。','Schedule change undone.'):
   op==='delete'?t('已删除','Deleted'):enabled?t('已启用','Enabled'):t('已停用','Disabled')
  await finishPlan(result,p?msg+' · '+p.Name:msg)
 }catch(e){
  if(planDraft){closePlanQuestion();feedback(formPages.schedule,planError(e),true)}
  else planNotice(planError(e),'',true)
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
 return days===1?t('次日','Next day'):t(days+' 天后','+'+days+' days')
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
 const suffix=t(' · 每 ',' · every ')+interval+t(' 分钟',' min')
 if(unlimited)return date+' '+start+t(' 起 · 不限时',' · No end')+suffix
 if(duration>=dayMinutes)return date+' '+start+' – '+addDays(date,endDay(start,duration))+' '+end+suffix
 return t('每日 ','Daily ')+start+' – '+(end<start?t('次日 ','next day '):'')+end+suffix
}
function planWindow(){
 const Start=$('start').value,Unlimited=$('unlimited').checked,Interval=$('interval').valueAsNumber
 const DurationMinutes=Unlimited?0:durationValue()
 const End=Start&&DurationMinutes?shortClock(clockMinutes(Start)+DurationMinutes%dayMinutes):''
 return {Start,End,Unlimited,DurationMinutes,Interval}
}
function timeError({Start,Unlimited,DurationMinutes,Interval}){
 if(!Start)return t('请选择开始时间。','Choose a start time.')
 if(!Unlimited&&!DurationMinutes)return t('时长至少 1 分钟，分钟栏为 0 至 59。','Enter a positive duration with 0–59 in the minutes field.')
 if(!Number.isInteger(Interval)||Interval<5||Interval>240)return t('间隔须为 5 至 240 分钟的整数。','Enter a whole number from 5 to 240 minutes.')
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
 const zone=displayClock.zone===defaultZone?t('北京时间','Beijing time'):displayClock.zone
 const preview=error||planSummary(win)+' · '+zone
 if($('windowPreview').textContent!==preview)$('windowPreview').textContent=preview
 syncPlanName(win)
 previewOverlaps(error,win)
 $('savePlan').disabled=!!error||!itemsOf(formPages.schedule).length
}
