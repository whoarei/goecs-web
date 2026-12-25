// Calendar values use the shared time zone's civil dates. UTC here is a
// neutral axis for adding days, never the browser's local time zone.
const datePicker=(()=>{
 let mode,one,many,month,batch,expanded,rendered
 const monthStart=date=>date.slice(0,7)+'-01'
 const dateAt=day=>new Date(day*60000)
 const utcDate=date=>dateAt(localDay(date))
 const format=options=>new Intl.DateTimeFormat(ui.language,{timeZone:'UTC',...options})
 function dates(){
  return mode==='once'?[one]:mode==='dates'?[...many].sort():undefined
 }
 function reset(plan){
  mode=plan.Start?'daily':'dates'
  if(plan.Dates?.length)mode=plan.Repeat
  const today=displayClock.time(new Date()).slice(0,10)
  one=mode==='once'?plan.Dates[0]:null
  many=new Set(mode==='dates'?plan.Dates:[])
  batch={dates:mode==='dates'&&!!plan.Start&&!singleRound(plan),daily:mode!=='daily'||!singleRound(plan)}
  $('frequency').value=batch[mode]?'batch':'single'
  month=monthStart(plan.Dates?.find(d=>d>=today)||today)
  expanded=false
  rendered=''
 }
 function shiftDay(){
  if(mode==='once')one=addDays(one,1)
  if(mode==='dates')many=new Set([...many].map(d=>addDays(d,1)))
 }
 function init(changed){
  const buttons=document.querySelectorAll('[data-repeat]')
  for(const button of buttons)button.onclick=()=>{
   if(mode===button.dataset.repeat)return
   mode=button.dataset.repeat
   const today=displayClock.time(new Date()).slice(0,10)
   if(mode==='once'&&!one)one=[...many].sort().find(d=>d>=today)||previewDate($('start').value)
   month=monthStart(dates()?.find(d=>d>=today)||today)
   $('frequency').value=batch[mode]?'batch':'single'
   expanded=false
   changed()
  }
  $('frequency').oninput=()=>{batch[mode]=$('frequency').value==='batch'}
  // Month navigation and expanding chips are presentation changes, not edits.
  for(const [id,n] of [['prevMonth',-1],['thisMonth',0],['nextMonth',1]]){
   $(id).onclick=()=>{
    const d=utcDate(month)
    d.setUTCMonth(d.getUTCMonth()+n)
    month=n?d.toISOString().slice(0,10):monthStart(displayClock.time(new Date()))
    updateWindowPreview()
   }
  }
  $('calendarDays').onclick=e=>{
   const button=e.target.closest('button[data-date]')
   if(!button||button.disabled)return
   const date=button.dataset.date
   if(mode==='once')one=date
   else if(many.has(date))many.delete(date)
   else many.add(date)
   month=monthStart(date)
   changed()
   $('calendarDays').querySelector('[data-date="'+date+'"]')?.focus({preventScroll:true})
  }
  $('clearDates').onclick=()=>{
   many.clear()
   expanded=false
   changed()
   $('calendarDays').querySelector('button:enabled')?.focus({preventScroll:true})
  }
  $('selectedDates').onclick=e=>{
   const b=e.target.closest('button')
   if(!b)return
   if(b.dataset.date){
    const next=b.nextElementSibling?.dataset.date||b.previousElementSibling?.dataset.date
    many.delete(b.dataset.date)
    changed()
    const target=$('selectedDates').querySelector('[data-date="'+next+'"]')||$('calendarDays').querySelector('button:enabled')
    target?.focus({preventScroll:true})
   }else{
    expanded=!expanded
    updateWindowPreview()
    $('selectedDates').querySelector('.link')?.focus({preventScroll:true})
   }
  }
 }
 function render(win,cal){
  const today=isoDay(cal.today),currentMonth=monthStart(today)
  if(month<currentMonth)month=currentMonth
  const continuous=win.Repeat==='continuous',automatic=mode==='daily'
  $('frequencyField').hidden=mode==='once'
  $('batchFields').hidden=mode==='once'||$('frequency').value==='single'
  $('unlimited').parentElement.hidden=!automatic
  $('durationHours').max=automatic?'':23
  for(const b of document.querySelectorAll('[data-repeat]')){
   b.setAttribute('aria-pressed',b.dataset.repeat===mode)
   if(b.dataset.repeat==='daily')b.textContent=continuous?t('plan.longRun'):t('plan.everyDay')
  }
  const anchor=continuous?previewDate(win.Start):today
  const key=JSON.stringify([ui.language,mode,month,today,expanded,win.Dates,anchor,continuous&&win.Start,continuous&&win.DurationMinutes])
  if(rendered===key)return
  rendered=key
  const numbers=win.Dates||[],set=new Set(numbers)
  $('prevMonth').setAttribute('aria-label',t('plan.prevMonth'))
  $('nextMonth').setAttribute('aria-label',t('plan.nextMonth'))
  $('prevMonth').disabled=$('thisMonth').disabled=month===currentMonth
  $('nextMonth').disabled=month>='9999-12-01'
  $('planMonth').textContent=format({year:'numeric',month:'long'}).format(utcDate(month))
  const dayNames=format({weekday:'narrow'}),full=format({dateStyle:'full'})
  const first=localDay(month)-(utcDate(month).getUTCDay()+6)%7*dayMinutes
  const weekdays=[],days=[]
  const end=continuous&&!win.Unlimited?localDay(anchor)+clockMinutes(win.Start)+win.DurationMinutes:Infinity
  for(let i=0;i<42;i++){
   const wall=first+i*dayMinutes,d=dateAt(wall),date=isoDay(wall)
   if(i<7)weekdays.push('<span>'+dayNames.format(d)+'</span>')
   const outside=!date.startsWith(month.slice(0,7))
   const text=outside&&d.getUTCDate()===1?d.getUTCMonth()+1+'/1':d.getUTCDate()
   const active=automatic&&date>=today&&date>=anchor&&wall<end
   const label=full.format(d)
   days.push('<button type=button data-date="'+date+'" class="'+(outside?'adjacent ':'')+(active?'recurring':'')+'"'+
    ' aria-label="'+escapeHTML(label)+'"'+(date===today?' aria-current=date':'')+
    (automatic?'':' aria-pressed="'+set.has(date)+'"')+(automatic||date<today||d.getUTCFullYear()>9999?' disabled':'')+'>'+text+'</button>')
  }
  $('weekDays').innerHTML=weekdays.join('')
  $('calendarDays').innerHTML=days.join('')
  $('dateLabel').textContent=mode==='dates'?t('plan.selected',{count:numbers.length}):t('plan.runDate')
  $('clearDates').hidden=mode!=='dates'||!numbers.length
  const list=$('selectedDates')
  if(automatic){
   list.textContent=continuous?anchor+' · '+t('plan.longRun'):t('plan.allDates')
  }else if(mode==='once'){
   list.textContent=full.format(utcDate(one))
  }else if(!numbers.length){
   list.textContent=t('plan.noDates')
  }else{
   const short=format({month:'short',day:'numeric'}),year=format({year:'numeric',month:'short',day:'numeric'})
   const chips=(expanded?numbers:numbers.slice(0,6)).map(date=>{
    const d=utcDate(date),label=escapeHTML(t('plan.removeDate',{date:full.format(d)}))
    const text=(date.slice(0,4)===today.slice(0,4)?short:year).format(d)
    return '<button type=button class=dateChip data-date="'+date+'" aria-label="'+label+'">'+text+planIcon('close')+'</button>'
   })
   if(numbers.length>6)chips.push('<button type=button class=link aria-expanded="'+expanded+'">'+(expanded?t('plan.less'):t('plan.showMore'))+'</button>')
   list.innerHTML=chips.join('')
  }
 }

 // Group by start date, so the user can see exactly which selected day
 // owns an after-midnight trigger. Continuous plans group by calendar day.
 function preview(){
  const cal=calendar(displayClock,new Date()),p=planWindow()
  if(timeError(p,cal)){updateWindowPreview();return}
  const len=planLength(p),start=clockMinutes(p.Start)
  const continuous=len>=dayMinutes
  if(continuous)p.StartDate=previewDate(p.Start)
  function slotsFor(day){
   const first=day+start
   const slots=continuous?dayWindow(p,day,cal).slots:windowSlots(p,first,first,first+len,day,cal)
   return slots.filter(s=>s.minute>=cal.minute)
  }
  const list=$('previewSlots')
  list.replaceChildren()
  const title=format({dateStyle:'full'})
  const dated=p.Dates?.map(localDay).filter(day=>day+start+len>cal.today)
  let cursor=0,day=cal.today-(continuous?0:dayMinutes)
  function more(){
   let shown=0
   while(dated?cursor<dated.length:day<=cal.today+8*dayMinutes){
    const current=dated?dated[cursor++]:day
    day+=dayMinutes
    const slots=slotsFor(current)
    if(!slots.length){
     if(dated&&current>=cal.today&&!singleRound(p)&&roundsOn(p,isoDay(current),cal)===0){
      const row=document.createElement('div')
      row.textContent=title.format(dateAt(current))+' · '+t('plan.slots',{count:0})
      list.append(row)
      if(++shown===7)break
     }
     continue
    }
    const times=slots.map(s=>(s.at>=dayMinutes?t('time.next')+' ':'')+shortClock(s.at))
    const row=document.createElement(times.length===1?'div':'details')
    const range=times.length===1?times[0]:times[0]+' – '+times.at(-1)
    const summary='<span class=slotTitle><b>'+title.format(dateAt(current))+'</b><span>'+range+'</span><strong>'+t('plan.slots',{count:times.length})+'</strong></span>'
    row.innerHTML=times.length===1?summary:'<summary>'+summary+'</summary><div class=clockList>'+times.map(x=>'<span>'+x+'</span>').join('')+'</div>'
    if(!list.children.length&&times.length<=24)row.open=true
    list.append(row)
    if(++shown===7)break
   }
   if(!list.children.length)list.textContent=t('plan.noFuture')
   $('moreDates').hidden=!dated||cursor>=dated.length
  }
  $('moreDates').onclick=more
  more()
  $('previewName').textContent=[$('planName').value,planSummary(p,cal)].filter(Boolean).join(' · ')
  $('previewZone').textContent=zoneLabel(displayClock.zone)
  $('previewHint').textContent=t('plan.detailHint')
  $('planPreview').showModal()
  $('planPreview').scrollTop=0
 }
 return {init,reset,render,preview,shiftDay,get mode(){return mode},get dates(){return dates()}}
})()
