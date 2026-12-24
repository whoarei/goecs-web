let cleanupClock,sizeRequest
const cleanupLimit=500,cleanupSizes=new Map()

const runTime=r=>cleanupClock.time(new Date(r.Start))+' '+cleanupClock.offset(new Date(r.Start))
const enCount=(n,noun)=>n+' '+noun+(n===1?'':'s')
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
  if(size===undefined)return t('统计中…','Calculating…')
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
 $('usageScope').textContent=singleID?t('本次测评占用','This run'):t('当前 '+candidates.length+' 条记录合计','Total for '+enCount(candidates.length,'run'))
 $('cleanupZoneTitle').textContent=(runs.length===state.Runs.length?t('按开始时间选择记录','Choose runs by start time'):t('仅当前筛选的测评','Filtered runs only'))+' · '+cleanupClock.zone
 $('singleTime').textContent=singleID?t('测评时间　','Run started at ')+runTime(candidates[0]):''
 $('onlyFiles').disabled=candidates.every(r=>r.FilesCleared)
 $('onlyFiles').checked=!singleID&&!$('onlyFiles').disabled
 $('wholeRuns').checked=!$('onlyFiles').checked
 $('pickList').innerHTML=candidates.map((r,i)=>{
  const source=r.FilesCleared?t('文件已清理','Files removed'):runSource(r)+' · '+t(r.Steps.length+' 项',enCount(r.Steps.length,'test'))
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
 $('keepSummary').textContent=t('保留测评摘要和趋势（'+summary+'）。','Keep summaries and trends ('+summary+').')
 $('sizeWarning').hidden=!candidates.some(r=>cleanupSizes.get(r.ID)===null)
 const cells=$('pickList').getElementsByClassName('runSize'),mode=cleanupMode()
 for(let i=start;i<end;i++)cells[i].textContent=usageText([candidates[i]],mode)
 updateSelection()
}
function updateSelection(){
 const runs=selectedRuns(),n=runs.length
 $('pickCount').textContent=t('已选 '+n+' 条',n+' selected')
 $('pickSize').textContent=t('预计释放 ','Estimated savings ')+usageText(runs,cleanupMode())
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
 if(message==='selection_changed')return t('记录已变化，请关闭后重新选择。','History changed. Close and select again.')
 if(message==='invalid_selection')return t('请重新选择 1 至 500 条记录。','Select 1–500 runs.')
 if(removing)return t('清理未确认完成，部分文件可能已删除。请刷新并检查存储空间和权限后重试。','Cleanup was not confirmed. Some files may be gone. Refresh and check disk space and permissions before retrying.')
 return t('无法读取测评文件，请刷新并检查权限。','Unable to read files. Refresh and check permissions.')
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
  $('selectedSize').textContent=t(p.Count+' 条记录 · '+p.Files+' 个文件 · 预计释放 ',enCount(p.Count,'run')+' · '+enCount(p.Files,'file')+' · estimated savings ')+usageText(runs,payload.Mode)
  $('selectedTime').textContent=runTime(runs.at(-1))+(runs.length>1?' — '+runTime(runs[0]):'')
  $('scopeText').textContent=payload.Mode==='files'?t('将删除报告和日志，保留摘要与趋势。','Delete reports and logs. Keep summaries and trends.'):t('将删除整条记录，包括报告、日志、摘要和趋势数据点。','Delete entire runs, including reports, logs, summaries and trend points.')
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
  $('cleanupDone').textContent=payload.Mode==='files'?t('已清理 '+n+' 条测评的文件，摘要和趋势已保留。','Removed files for '+n+' runs. Summaries and trends kept.'):t('已删除 '+n+' 条测评记录。','Deleted '+n+' runs.')
  clearTimeout(doneTimer)
  doneTimer=setTimeout(()=>$('cleanupDone').textContent='',6000)
  await refresh()
 }catch(e){$('cleanupError').textContent=cleanupError(e,true)}
 finally{cleanupBusy(false)}
}

function initCleanup(){
 $('pickList').onchange=updateSelection
 $('cleanup').oncancel=e=>{if(cleaning)e.preventDefault()}
 $('cleanup').onclose=()=>{if(!$('cleanup').open)sizeRequest?.abort()}
}
