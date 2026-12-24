let cleanupClock,sizeRequest
const cleanupLimit=500,cleanupSizes=new Map()

const runTime=r=>cleanupClock.time(new Date(r.Start))+' '+cleanupClock.offset(new Date(r.Start))
function fileSize(bytes){
 let unit=0
 while(bytes>=1024&&unit<4){bytes/=1024;unit++}
 return bytes.toFixed(unit?1:0)+' '+['B','KiB','MiB','GiB','TiB'][unit]
}
function usageText(runs,mode){
 let bytes=0
 for(const r of runs){
  if(mode==='files'&&r.FilesCleared)continue
  const size=cleanupSizes.get(r.ID)
  if(size===undefined)return t('cleanup.calculating')
  if(size===null)return '—'
  if(mode!=='summary')bytes+=size.FileBytes
  if(mode!=='files')bytes+=size.SummaryBytes
 }
 return fileSize(bytes)
}
// One read-only preview per batch covers both scopes. Never add disk
// scans to /state polling or wait for them before letting the user pick.
async function loadSizes(runs,signal){
 for(let i=0;i<runs.length;i+=cleanupLimit){
  const IDs=runs.slice(i,i+cleanupLimit).map(r=>r.ID)
  let sizes
  try{
   const p=JSON.parse(await api('cleanup',{IDs,Mode:'runs',Confirm:false},signal))
   sizes=p.ByID
  }catch{
   // Leave unavailable sizes unknown. A manual preview retries the selection.
  }
  if(signal.aborted)return
  for(const id of IDs){
   if(!cleanupSizes.has(id))cleanupSizes.set(id,sizes?.[id]??null)
  }
  renderSizes(i,i+IDs.length)
 }
}

// Keep the list fixed while the dialog is open. A scheduled run finishing
// during preview must never join an existing selection.
let candidates=[],pendingCleanup=null,cleaning=false,doneTimer
function openCleanup(singleID,runs=state.Runs){
 candidates=runs.filter(r=>r.Status!=='running'&&(!singleID||r.ID===singleID))
 if(!candidates.length)return
 sizeRequest?.abort()
 sizeRequest=new AbortController()
 cleanupSizes.clear()
 $('bulkPicker').hidden=!!singleID
 cleanupClock=displayClock
 $('usageScope').textContent=singleID?t('cleanup.single'):t('cleanup.total',{count:candidates.length})
 $('cleanupZoneTitle').textContent=(runs.length===state.Runs.length?t('cleanup.byStart'):t('cleanup.filtered'))+' · '+cleanupClock.zone
 $('singleTime').textContent=singleID?t('cleanup.start',{time:runTime(candidates[0])}):''
 $('onlyFiles').disabled=candidates.every(r=>r.FilesCleared)
 $('onlyFiles').checked=!singleID&&!$('onlyFiles').disabled
 $('wholeRuns').checked=!$('onlyFiles').checked
 $('pickList').innerHTML=candidates.map((r,i)=>{
  const source=r.FilesCleared?t('cleanup.removed'):runSource(r)+' · '+t('count.tests',{count:r.Steps.length})
  return '<label><input type=checkbox value="'+i+'" '+(singleID?'checked':'')+'><span>'+runTime(r)+'</span><small>'+source+'</small><b class=runSize></b></label>'
 }).join('')
 editCleanup()
 $('cleanup').showModal()
 loadSizes(candidates,sizeRequest.signal)
}
const pickBoxes=()=>[...$('pickList').querySelectorAll('input')]
const selectedRuns=()=>pickBoxes().filter(b=>b.checked&&!b.disabled).map(b=>candidates[b.value])
function selectAge(days,limitCount=Infinity){
 const limit=Date.now()-days*86400000
 for(const b of pickBoxes().reverse()){
  b.checked=limitCount>0&&!b.disabled&&days!==null&&(days===0||Date.parse(candidates[b.value].Start)<limit)
  if(b.checked)limitCount--
 }
 updateSelection()
}
const cleanupMode=()=>$('onlyFiles').checked?'files':'runs'
function updateScope(){
 let eligible=0
 for(const b of pickBoxes()){
  b.disabled=$('onlyFiles').checked&&!!candidates[b.value].FilesCleared
  if(b.disabled)b.checked=false
  else eligible++
 }
 $('oldestBatch').hidden=eligible<=cleanupLimit
 renderSizes()
}
function renderSizes(start=0,end=candidates.length){
 $('filesSize').textContent=usageText(candidates,'files')
 $('runsSize').textContent=usageText(candidates,'runs')
 const summary=usageText(candidates,'summary')
 $('keepSummary').textContent=t('cleanup.keep',{size:summary})
 $('sizeWarning').hidden=!candidates.some(r=>cleanupSizes.get(r.ID)===null)
 const cells=$('pickList').getElementsByClassName('runSize'),mode=cleanupMode()
 for(let i=start;i<end;i++)cells[i].textContent=usageText([candidates[i]],mode)
 updateSelection()
}
function updateSelection(){
 const runs=selectedRuns(),n=runs.length
 $('pickCount').textContent=t('cleanup.selected',{count:n})
 $('pickSize').textContent=t('cleanup.savings',{size:usageText(runs,cleanupMode())})
 $('previewBtn').disabled=cleaning||!n||n>cleanupLimit
}
function editCleanup(){
 pendingCleanup=null
 $('cleanupError').textContent=''
 $('cleanupOptions').hidden=$('previewBtn').hidden=false
 $('cleanupReview').hidden=$('deleteBtn').hidden=$('goBack').hidden=true
 updateScope()
}
function cleanupBusy(busy){
 cleaning=busy
 for(const key of ['cleanupCancel','previewBtn','goBack','deleteBtn'])$(key).disabled=busy
 $('cleanupOptions').inert=busy
}
function cleanupError(e,removing){
 const message=e.message.trim()
 if(message==='selection_changed')return t('cleanup.changed')
 if(message==='invalid_selection')return t('cleanup.invalid')
 if(removing)return t('cleanup.failed')
 return t('cleanup.read')
}
async function previewCleanup(){
 const runs=selectedRuns()
 if(cleaning||!runs.length||runs.length>cleanupLimit)return
 const payload={IDs:runs.map(r=>r.ID),Mode:cleanupMode()}
 cleanupBusy(true)
 $('cleanupError').textContent=''
 try{
  const p=JSON.parse(await api('cleanup',payload))
  for(const id of payload.IDs)cleanupSizes.set(id,p.ByID[id])
  pendingCleanup=payload
  $('selectedSize').textContent=[t('count.runs',{count:p.Count}),t('count.files',{count:p.Files}),t('cleanup.savings',{size:usageText(runs,payload.Mode)})].join(' · ')
  $('selectedTime').textContent=runTime(runs.at(-1))+(runs.length>1?' — '+runTime(runs[0]):'')
  $('scopeText').textContent=payload.Mode==='files'?t('cleanup.confirmFiles'):t('cleanup.confirmRuns')
  $('cleanupOptions').hidden=$('previewBtn').hidden=true
  $('cleanupReview').hidden=$('deleteBtn').hidden=$('goBack').hidden=false
 }catch(e){$('cleanupError').textContent=cleanupError(e,false)}
 finally{cleanupBusy(false);if(pendingCleanup)$('goBack').focus()}
}
async function deleteSelected(){
 if(cleaning||!pendingCleanup)return
 const payload=pendingCleanup
 cleanupBusy(true)
 try{
  await api('cleanup',{...payload,Confirm:true})
  pendingCleanup=null
  $('cleanup').close()
  const n=payload.IDs.length
  ui.message($('cleanupDone'),()=>payload.Mode==='files'?t('cleanup.filesDone',{count:n}):t('cleanup.runsDone',{count:n}))
  clearTimeout(doneTimer)
  doneTimer=setTimeout(()=>ui.message($('cleanupDone')),6000)
  await refresh()
 }catch(e){$('cleanupError').textContent=cleanupError(e,true)}
 finally{cleanupBusy(false)}
}

function initCleanup(){
 $('pickList').onchange=updateSelection
 $('cleanup').oncancel=e=>{if(cleaning)e.preventDefault()}
 $('cleanup').onclose=()=>{if(!$('cleanup').open)sizeRequest?.abort()}
}
