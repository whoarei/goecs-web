const {test}=require('node:test')
const assert=require('node:assert/strict')
const data=require('../js/history-data.js')
const example=require('../../docs/history-example.json')

const tests={cpu:'CPU',ping:'Ping',speed:'Bandwidth',tcp:'TCP'}
function sample(){
 return {
  ID:'1797749408510082777',Start:'2026-12-20T06:50:08.510082777Z',Status:'partial',Source:'定时',
  Settings:{Language:'en',Upload:true},FilesCleared:true,
  Triggers:[{ID:'a',Name:'A',Items:['ping','speed'],Steps:[0,1]},{ID:'b',Name:'B',Items:['ping','speed','tcp'],Steps:[0,2,3]}],
  Steps:[
   {Key:'ping',Seconds:1,Status:'ok'},
   {Key:'speed',Seconds:5,Status:'ok',Params:{spnum:'2'}},
   {Key:'speed',Seconds:10,Status:'ok',Params:{spnum:'4'},Variant:2,Speed:{Download:75,Upload:10,Nodes:{B:{Download:75,Upload:10}}}},
   {Key:'tcp',Seconds:3,Status:'timeout',Reason:'timeout'}
  ],
  Ping:{电信:{P50:0,P95:2,Count:5,Missing:1},联通:{P50:0,P95:0,Count:0,Missing:3}},
  Speed:{Download:40,Upload:25,Nodes:{A:{Download:40,Upload:25}}},Success:''
 }
}
const encode=rows=>data.encode(rows,'Asia/Shanghai')
const decode=value=>data.decode(JSON.stringify(value),tests)

test('gap markers reflect the plotted test, not other issues or absent filtered nodes',()=>{
 const run=sample()
 assert.equal(data.trendIssue(run,'speed'),null)
 assert.equal(data.trendIssue(run,'ping'),null)
 assert.equal(data.trendIssue(run,'tcp').step.Status,'timeout')
 assert.equal(data.trendIssue(run,'duration'),null)
 run.Steps[2].Status='error'
 assert.equal(data.trendIssue(run,'speed'),null)
 run.Steps[1].Retries=1
 assert.equal(data.trendIssue(run,'speed'),null)
 delete run.Speed
 assert.equal(data.trendIssue(run,'speed').failed,false)
 for(const status of ['running','waiting','skipped','canceled']){
  run.Steps[1].Status=status
  assert.equal(data.trendIssue(run,'speed'),null)
 }
 run.Steps[0].Params={'ping-scope':'international'}
 run.Steps[0].Status='unavailable'
 assert.equal(data.trendIssue(run,'ping'),null)
})

test('failed prechecks retain time, reason and retries across export and hourly views',()=>{
 const r=sample()
 delete r.Speed
 Object.assign(r.Steps[1],{Status:'unavailable',Reason:'network unavailable',Retries:2,
  Failure:{DNS:'dns_unreachable',At:'2026-12-20T06:51:13.123Z'}})
 const file=JSON.parse(encode([r]))
 const [restored]=decode(file)
 assert.equal(data.trendIssue(restored,'speed').step.Failure.DNS,'dns_unreachable')
 const later={...restored,Start:'2026-12-21T06:52:00Z'}
 const clock={time:d=>d.toISOString()}
 const bucket=data.hourly([restored,later],[{get:r=>r.Speed?.Upload}],clock,'speed')[6]
 assert.equal(bucket.issue.count,2)
 assert.equal(bucket.issue.start,later.Start)
 assert.equal(bucket.readings[0].median,null)
 for(const bad of [{Failure:{At:'broken'}},{Failure:{DNS:'<bad>'}},{Retries:3},{Retries:-1},{RetryPending:true}]){
  const copy=structuredClone(file)
  Object.assign(copy.Runs[0].Steps[1],bad)
  assert.throws(()=>decode(copy),/record/)
 }
})

test('bandwidth groups keep unknown nodes in all and exclude empty measurements',()=>{
 const s={Nodes:{
  '电信上海':{Download:100,Upload:10},'China Telecom':{Download:60,Upload:40},
  '電信北京':{Download:95,Upload:0},'Unicom A':{Download:44,Upload:25},
  '中国移动广州':{Download:4,Upload:20},'Speedtest.net':{Download:12,Upload:0},
  'Tokyo,Japan':{Download:520,Upload:7},'新加坡':{Download:350,Upload:17},
  'Unknown':{Download:999,Upload:1},'电信无读数':{Download:0,Upload:0}
 }}
 const original=structuredClone(s)
 assert.deepEqual(data.bandwidth(s,'telecom','median'),{Download:95,Upload:10,n:3})
 assert.deepEqual(data.bandwidth(s,'telecom','mean'),{Download:85,Upload:16.67,n:3})
 assert.deepEqual(data.bandwidth(s,'telecom','max'),{Download:100,Upload:40,n:3})
 assert.deepEqual(data.bandwidth(s,'telecom','min'),{Download:60,Upload:0,n:3})
 assert.deepEqual(data.bandwidth(s,'international'),{Download:435,Upload:12,n:2})
 assert.equal(data.bandwidth(s,'nearby').Download,12)
 assert.equal(data.bandwidth(s,'unicom').Upload,25)
 assert.equal(data.bandwidth(s,'mobile').Download,4)
 assert.equal(data.bandwidth(s,'all','max').Download,999)
 assert.equal(data.bandwidth(s).n,9)
 assert.equal(data.bandwidth(s,'all','median','Unknown').Upload,1)
 assert.equal(data.bandwidth(s,'telecom','mean','Unknown'),null)
 assert.equal(data.bandwidth(s,'all','median','__proto__'),null)
 assert.equal(data.bandwidth(s,'all','median','电信无读数'),null)
 assert.equal(data.bandwidth({Nodes:{X:{Download:2,Upload:3}}},'nearby'),null)
 assert.equal(data.bandwidth(undefined),null)
 assert.deepEqual(s,original)
})

test('legacy medians use the original raw samples and preserve rounding',()=>{
 const run=sample()
 run.Speed.Nodes={A:{Download:209.19,Upload:145.81},B:{Download:607.98,Upload:187.23}}
 assert.deepEqual(data.bandwidth(run.Speed),{n:2,Download:408.59,Upload:166.52})
 assert.deepEqual(data.speedViews(run,1),[{dimensions:['all'],metrics:['median'],names:['A']}])
})

test('history exports preserve independent summaries for a shared measurement',()=>{
 const run=sample()
 run.Steps[1].Params={spnum:'2',dimensions:'telecom,mobile',metrics:'median,min'}
 run.Steps[1].Traffic={RX:123,TX:456}
 run.Triggers[0].SpeedParams={...run.Steps[1].Params}
 run.Triggers[1].Steps=[0,1,3]
 run.Triggers[1].SpeedParams={spnum:'2',dimensions:'nearby',metrics:'max'}
 const file=JSON.parse(encode([run])),[decoded]=decode(file)
 assert.deepEqual(data.speedViews(decoded,1),[
  {dimensions:['telecom','mobile'],metrics:['median','min'],names:['A']},
  {dimensions:['nearby'],metrics:['max'],names:['B']}
 ])
 assert.deepEqual(decoded.Steps[1].Traffic,run.Steps[1].Traffic)
 for(const bad of [{metrics:''},{dimensions:'all,all'},{metrics:'max,deviation'},{dimensions:1},{metrics:'__proto__'}]){
  const changed=structuredClone(file)
  changed.Runs[0].Triggers[1].SpeedParams=bad
  assert.throws(()=>decode(changed),/record/)
 }
 file.Runs[0].Steps[1].Traffic.RX=-1
 assert.throws(()=>decode(file),/record/)
})

test('documented example loads with 28 runs and one missing Ping test',()=>{
 const runs=decode(example)
 assert.equal(runs.length,28)
 const telecom=data.stats(runs.map(r=>data.latency(r,'电信','P50')))
 assert.equal(telecom.n,27)
 assert.equal(telecom.max,124)
})

test('one snapshot per completed run retains variants and skips live data and settings',()=>{
 const r=sample(),active={...r,ID:'100',Status:'running'}
 const before=structuredClone(r)
 const file=JSON.parse(encode([active,r]))
 assert.deepEqual(r,before)
 assert.deepEqual(Object.keys(file).sort(),['ExportedAt','Format','Runs','TimeZone','Version'])
 assert.equal(file.Format,'goecs-web-history')
 assert.equal(file.Version,1)
 assert.equal(file.TimeZone,'Asia/Shanghai')
 delete before.Settings
 assert.deepEqual(decode(file),[before])
 assert.deepEqual(data.sourceIDs(before),['plan:a','plan:b'])
 assert.deepEqual(data.sourceIDs({Source:'手动'}),['manual'])
 assert.deepEqual(data.sourceIDs({Source:'定时'}),['legacy'])
})

test('bad files fail as a whole, even if the first row is valid',()=>{
 const file=JSON.parse(encode([sample()]))
 assert.throws(()=>data.decode('{',tests),SyntaxError)
 assert.throws(()=>decode({Runs:file.Runs}),/format/)
 assert.throws(()=>decode({...file,Version:9}),/version/)
 assert.throws(()=>decode({...file,Runs:[]}),/empty/)
 assert.throws(()=>decode({...file,Runs:[sample(),sample()]}),/duplicate/)
 for(const change of [
  {Start:'2026-02-30T14:00:00Z'},{Start:'2026-01-01'},{Status:'running'},{ID:123},
  {Ping:{电信:{Count:1,Missing:2,P50:2,P95:9999}}},{Speed:{Download:'0',Upload:10,Nodes:{}}},
  {Speed:{Download:1,Upload:1,Nodes:{X:{Download:-1,Upload:2}}}},{Success:'101%'},{Success:99},
  {Steps:[]},{Steps:[{Key:'__proto__',Status:'ok',Seconds:1}]},{Steps:[{Key:'cpu',Status:'waiting',Seconds:0}]},
  {Triggers:[null]},{Triggers:[{ID:'a',Name:'A',Steps:[999]}]},
  {Steps:[{Key:'cpu',Status:'ok',Seconds:10,Reason:{}}]}
 ]){
  assert.throws(()=>decode({...file,Runs:[sample(),{...sample(),ID:'2',...change}]}),/record/)
 }
})

test('missing readings do not become zero or change the denominator',()=>{
 const r=sample()
 assert.equal(data.latency(r,'电信','P50'),0)
 assert.equal(data.latency(r,'联通','P95'),null)
 assert.equal(data.latency(r,'移动','P50'),null)
 assert.equal(data.tcp(r),null)
 assert.equal(data.tcp({Success:'0%'}),0)
 assert.equal(data.tcp({Success:'98.50%'}),98.5)
 assert.deepEqual(data.stats([0,null,2,undefined,6,12]),{n:4,min:0,median:4,mean:5,max:12})
 assert.deepEqual(data.stats([null,undefined]),{n:0,min:null,median:null,mean:null,max:null})
 assert.equal(data.stats([2,7,3]).median,3)
})

test('hourly medians use local start hour and keep gaps and sample sizes',()=>{
 const clock={time:d=>new Date(+d+8*3600000).toISOString()}
 const runs=[
  {Start:'2026-12-23T16:30Z',Success:'80%'},{Start:'2026-12-24T16:45Z',Success:'100%'},
  {Start:'2026-12-25T16:20Z'},{Start:'2026-12-23T15:00Z',Success:'0%'}
 ]
 const buckets=data.hourly(runs,[{get:data.tcp}],clock)
 assert.equal(buckets.length,24)
 assert.equal(buckets[0].n,3)
 assert.equal(buckets[0].readings[0].n,2)
 assert.equal(buckets[0].readings[0].median,90)
 assert.equal(buckets[1].readings[0].median,null)
 assert.equal(buckets[23].readings[0].median,0)
})

test('duration and outcomes count executed variants, cancellations and skips separately',()=>{
 const r=sample()
 const canceled={Status:'canceled',Steps:[{Key:'cpu',Seconds:0,Status:'canceled'},{Key:'speed',Seconds:0,Status:'skipped'}]}
 assert.equal(data.isIssue(r),true)
 assert.equal(data.isIssue(canceled),false)
 assert.equal(data.duration(r),19)
 assert.equal(data.duration(canceled),0)
 assert.equal(data.duration({Steps:[canceled.Steps[1]]}),null)
 const results=data.outcomes([r,canceled])
 assert.deepEqual(results.get('speed'),{ok:2,issues:0,other:1,seconds:15,timed:2})
 assert.deepEqual(results.get('tcp'),{ok:0,issues:1,other:0,seconds:3,timed:1})
})
