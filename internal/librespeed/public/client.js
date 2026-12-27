'use strict'
const el=id=>document.getElementById(id)
const locale=new Intl.Locale(navigator.language).maximize()
const lang=locale.language==='zh'&&locale.script==='Hant'?'tw':locale.language
const labels={
 en:['Network speed test','Download','Upload','Latency','Jitter','Start test','Stop','Test again','Ready','Connecting…','Testing latency…','Downloading…','Uploading…','Saving…','Complete · Result saved','Stopped','Invalid or expired link','Server busy. Try again shortly.','Test limit reached. Try again in 10 minutes.','Connection interrupted or quota reached. No result confirmed.','The test transfers data in both directions. This server uses your IP locally to estimate location and ISP. It saves the measurements, time, traffic, network and approximate location without storing your full IP.'],
 zh:['网络测速','下载','上传','延迟','抖动','开始测速','停止','再次测速','准备就绪','正在连接…','正在测量延迟…','正在下载…','正在上传…','正在保存…','测速完成，结果已保存','已停止','链接无效或已过期','服务器正忙，请稍后重试','测速次数已达上限，请在 10 分钟后重试','连接中断或流量已用完，未能确认结果','测速会消耗上下行流量。服务器在本地根据出口 IP 估算地区和运营商，保存读数、时间、流量、网络及大致地区，不保存完整 IP。'],
 tw:['網路測速','下載','上傳','延遲','抖動','開始測速','停止','再次測速','準備就緒','正在連線…','正在測量延遲…','正在下載…','正在上傳…','正在儲存…','測速完成，結果已儲存','已停止','連結無效或已過期','伺服器忙碌中，請稍後重試','測速次數已達上限，請在 10 分鐘後重試','連線中斷或流量已用完，未能確認結果','測速會消耗上下行流量。伺服器在本機根據出口 IP 估算地區和電信業者，儲存讀數、時間、流量、網路及大致地區，不儲存完整 IP。'],
 ja:['速度テスト','ダウンロード','アップロード','遅延','ジッター','開始','停止','再測定','準備完了','接続中…','遅延を測定中…','受信中…','送信中…','保存中…','測定完了・保存済み','停止しました','リンクが無効か期限切れです','使用中です。しばらくお待ちください','回数制限に達しました。10 分後にお試しください','接続切断または通信量上限のため結果を確認できません','テストは通信量を消費します。サーバー内で IP から地域と回線事業者を推定し、測定値、日時、通信量、回線と地域を保存します。完全な IP は保存しません。'],
 ko:['네트워크 속도 측정','다운로드','업로드','지연 시간','지터','측정 시작','중지','다시 측정','준비 완료','연결 중…','지연 시간 측정 중…','다운로드 중…','업로드 중…','저장 중…','측정 및 저장 완료','중지됨','잘못되었거나 만료된 링크입니다','서버가 사용 중입니다. 나중에 다시 시도하세요','측정 횟수를 초과했습니다. 10분 후에 다시 시도하세요','연결이 끊겼거나 데이터 한도에 도달하여 결과를 확인하지 못했습니다','측정 시 데이터가 소모됩니다. 서버에서 IP로 지역과 통신사를 추정하고, 측정값, 시간, 데이터 사용량, 네트워크 및 지역을 저장합니다. 전체 IP는 저장하지 않습니다.']
}
const msg=labels[lang]||labels.en
document.documentElement.lang=labels[lang]?navigator.language:'en'
document.title=msg[0]+' · GoECS'
;['title','down','up','latency','variation'].forEach((id,i)=>el(id).textContent=msg[i])
el('down').prepend('↓ ');el('up').prepend('↑ ')
el('privacy').textContent=msg[20]
el('host').textContent=location.host
const button=el('run'),token=location.hash.slice(1)
const info=i=>{el('status').textContent=msg[i]}
info(token?8:16)
button.textContent=msg[5]
button.disabled=!token
let active=null
let queued='',stopWaiting=false
const queueMessage={
 en:n=>'Waiting for a test slot · '+n+' ahead',
 zh:n=>'正在排队，前方 '+n+' 人',
 tw:n=>'正在排隊，前方 '+n+' 人',
 ja:n=>'順番待ち · 前に '+n+' 人',
 ko:n=>'측정 대기 중 · 앞에 '+n+'명'
}
const metrics=['Download','Upload','Ping','Jitter']
function reset(){
 for(const id of metrics)el(id).textContent='—'
 for(const i of [1,3])for(const part of ['curve','area'])el(part+i).removeAttribute('d')
 el('scale').textContent=''
 el('progress').value=0
}
function trace(lines){
 const max=Math.ceil(Math.max(1,...lines[1],...lines[3]))
 el('scale').textContent=max+' Mbps'
 for(const i of [1,3]){
  const points=lines[i]
  if(!points.length)continue
  const path=points.map((value,k)=>(k?'L':'M')+660*k/Math.max(1,points.length-1)+' '+(133-value*125/max)).join(' ')
  el('curve'+i).setAttribute('d',path)
  el('area'+i).setAttribute('d',path+'L660 133H0Z')
 }
}
function post(path,body,headers){
 return fetch(path,{method:'POST',headers,body,signal:AbortSignal.timeout(10000)})
}
function leaveQueue(){
 const key=queued
 queued=''
 if(key)fetch('leave',{method:'POST',keepalive:true,headers:{Authorization:'Bearer '+key}}).catch(()=>{})
}
async function test(){
 button.disabled=true
 stopWaiting=false
 reset()
 info(9)
 let started=false
 try{
  let res=await post('start',null,{Authorization:'Bearer '+token,'X-Goecs-Test':'web'})
  while(res.status===202){
   const wait=await res.json()
   if(!wait.Ticket)throw Error()
   queued=wait.Ticket
   if(stopWaiting){info(15);return}
   el('status').textContent=(queueMessage[lang]||queueMessage.en)(Math.max(0,wait.Position-1))
   button.disabled=false
   button.textContent=msg[6]
   button.classList.add('stop')
   await new Promise(resolve=>setTimeout(resolve,wait.WaitMS))
   if(stopWaiting){info(15);return}
   res=await post('next',null,{Authorization:'Bearer '+queued})
  }
  if(!res.ok){info(res.status===409?17:res.status===429?18:16);return}
  queued=''
  button.disabled=true
  started=true
  if(stopWaiting){info(15);return}
  const geo=await res.json()
  el('region').textContent=[...new Set([geo.Country,geo.Province,geo.City,geo.ISP].filter(Boolean))].join(' · ')
  if(!window.Speedtest)await new Promise((resolve,reject)=>{
   const script=document.createElement('script')
   script.src='speedtest.js';script.onload=resolve;script.onerror=reject;document.head.append(script)
  })
  const engine=new Speedtest()
  active=engine
  if(!geo.Profile)throw Error()
  const config={...geo.Profile,test_order:'P_D_U',url_dl:'download',url_ul:'upload',url_ping:'ping',
   telemetry_level:0,xhr_ignoreErrors:0}
  for(const [name,value] of Object.entries(config))engine.setParameter(name,value)
  let result
  const lines={1:[],3:[]}
  const aborted=await new Promise((resolve,reject)=>{
   let stage
   engine.onupdate=data=>{
    const i=data.testState
    if(i!==stage && i>=1 && i<=3){info([9,11,10,12][i]);stage=i}
    const values=[data.dlStatus,data.ulStatus,data.pingStatus,data.jitterStatus]
    result={}
    metrics.forEach((key,j)=>{
     const n=values[j]===''?NaN:Number(values[j])
     result[key]=n
     if(Number.isFinite(n))el(key).textContent=n.toFixed(2)
    })
    const rate=i===1?result.Download:result.Upload
    if(lines[i]&&Number.isFinite(rate)){lines[i].push(rate);trace(lines)}
    el('progress').value=(data.pingProgress+4*data.dlProgress+4*data.ulProgress)/9
   }
   engine.onend=resolve
   engine.start()
   engine.worker.onerror=reject
   button.disabled=false
   button.classList.add('stop')
   button.textContent=msg[6]
   engine.deadline=setTimeout(reject,80000)
  })
  button.disabled=true
  if(aborted){info(15);return}
  if(!result||!Object.values(result).every(Number.isFinite))throw Error()
  info(13)
  const saved=await post('finish',JSON.stringify(result),{'Content-Type':'application/json'})
  if(!saved.ok)throw Error()
  started=false
  el('progress').value=1
  info(14)
 }catch{info(19)}finally{
  leaveQueue()
  if(active){
   clearInterval(active.updater)
   clearTimeout(active.deadline)
   active.worker?.terminate()
   active=null
  }
  if(started)await post('cancel').catch(()=>{})
  button.disabled=false
  button.classList.remove('stop')
  button.textContent=msg[7]
 }
}
button.onclick=()=>{
 if(queued){stopWaiting=true;button.disabled=true;leaveQueue();return}
 if(active){active.abort();return}
 test()
}
window.addEventListener('pagehide',()=>{
 stopWaiting=true
 leaveQueue()
 if(active)navigator.sendBeacon('cancel')
})
