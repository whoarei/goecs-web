const {test}=require('node:test')
const assert=require('node:assert/strict')
const {group,filter,places,libreWindow}=require('../js/librespeed.js')
const now=Date.parse('2026-12-25T23:00:00Z')
const row=(hour,speed,ISP='A')=>({
 At:new Date(now+(hour-23)*3600000).toISOString(),Country:'中国',Province:'上海市',City:'上海市',ISP,
 Download:speed,Upload:speed/2,Ping:10,Jitter:1
})
const options={now,days:1,hours:'all',time:d=>d.toISOString()}

const plan={Count:100,IntervalSeconds:900,DownloadSeconds:8,UploadSeconds:8}
test('automatic opening uses start-to-start intervals, setup time and whole hours',()=>{
 assert.deepEqual(libreWindow(plan,now),{seconds:99*900+22,hours:26,problem:''})
 assert.equal(libreWindow({...plan,Count:1},now).hours,1)
 const halfHour={...plan,Count:2,IntervalSeconds:1778}
 assert.equal(libreWindow(halfHour,now).hours,1)
 assert.equal(libreWindow({...halfHour,UploadSeconds:9},now).hours,2)
 const start=delta=>new Date(now+delta).toISOString()
 assert.equal(libreWindow({...halfHour,StartAt:start(1)},now).hours,2)
 assert.equal(libreWindow({...halfHour,StartAt:start(-30000)},now).seconds,1800)
 assert.equal(libreWindow({...plan,Count:1000,IntervalSeconds:86400,StartAt:start(86400000)},now).hours,24001)
})

test('short manual windows show the automatic suggestion while unlimited and invalid plans keep their rules',()=>{
 assert.deepEqual(libreWindow(plan,now,1440),{seconds:89122,hours:26,problem:'shortWindow'})
 assert.equal(libreWindow({...plan,Count:96},now,1440).problem,'')
 assert.equal(libreWindow(plan,now,0).problem,'')
 assert.equal(libreWindow({...plan,IntervalSeconds:99},now).problem,'invalidInterval')
 assert.equal(libreWindow({...plan,StartAt:new Date(now+86400001).toISOString()},now).problem,'invalidStart')
})

test('filter clients by stable ID, even after a rename, without mixing legacy and web tests',()=>{
 const old=row(19,5)
 const web={...old,Platform:'web'}
 const a={...old,Platform:'linux',ClientID:'device1',ClientName:'work'}
 const b={...a,ClientID:'device2'}
 const c={...a,ClientName:'home'}
 const rows=[a,b,c,old,web]
 assert.deepEqual(filter(rows,{...options,device:'device1'}),[a,c])
 assert.deepEqual(filter(rows,{...options,device:'old'}),[old])
 assert.deepEqual(filter(rows,{...options,device:'web'}),[web])
})

test('city/provider medians keep both directions and include unknowns',()=>{
 const rows=[row(19,30),row(20,5),row(20,60,'B'),row(21,20,'B'),row(22,15),row(22,15,'')]
 const stats=group(rows)
 assert.deepEqual(places(rows[0]),['中国','上海市'])
 assert.equal(stats.length,3)
 assert.deepEqual(stats.map(s=>s.Count),[3,2,1])
 assert.deepEqual(stats.map(s=>s.Download),[15,40,15])
 assert.deepEqual(stats.map(s=>s.Upload),[7.5,20,7.5])
 assert.deepEqual(filter(rows,{...options,place:'上海市',isp:'B'}),rows.slice(2,4))
 assert.equal(filter(rows,{...options,place:'深圳市'}).length,0)
})

test('time filters respect the dashboard clock and half-open peak interval',()=>{
 const data=[-2,18,19,22,23].map(h=>row(h,10))
 assert.deepEqual(filter(data,{...options,hours:'peak'}),data.slice(2,4))
 assert.deepEqual(filter(data,{...options,hours:'off'}),[data[1],data[4]])
 assert.equal(filter(data,{...options,days:0}).length,5)
 assert.deepEqual(filter(data,{...options,hours:'peak',time:d=>new Date(+d+3600000).toISOString()}),data.slice(1,3))
})
