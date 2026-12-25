const test=require('node:test')
const assert=require('node:assert/strict')
const {calendar,dayWindow,daySchedule,candidateDays,windowSlots,localDay,planLength,isoDay,singleRound,timeError,roundsOn}=require('../js/schedules.js')

function clock(zone,now){
 const format=new Intl.DateTimeFormat('sv-SE',{timeZone:zone,year:'numeric',month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',hourCycle:'h23'})
 return calendar({time:date=>format.format(date)},new Date(now))
}

test('only the selected start dates produce slots, including tails across New Year',()=>{
 const cal=clock('Asia/Shanghai','2026-12-25T17:00Z')
 const p={Repeat:'dates',Dates:['2026-12-31','2027-01-04'],Start:'20:00',End:'02:00',Interval:30,DurationMinutes:360,Enabled:true}
 assert.equal(isoDay(cal.today),'2026-12-26')
 assert.deepEqual(candidateDays(p,cal),[5,6,9,10])
 assert.equal(daySchedule([p],cal,4).times.size,0)
 assert.equal(daySchedule([p],cal,5).times.size,8)
 assert.equal(daySchedule([p],cal,7).times.size,0)
 const day=localDay('2027-01-01')
 assert.deepEqual(dayWindow(p,day,cal).slots.map(s=>s.at),[0,30,60,90])
 const first=day-240
 const group=windowSlots(p,first,first,first+planLength(p),day-1440,cal)
 assert.equal(group.length,12)
 assert.equal(group.at(-1).at,1440+90)
 const other={Repeat:'once',Dates:['2027-01-01'],Start:'00:30',End:'',Interval:0,Enabled:true}
 const merged=daySchedule([other,p],cal,6)
 assert.equal(merged.times.size,4)
 assert.deepEqual(merged.shared.map(s=>s.at),[30])
})

test('a single round has no interval or end and cannot be inferred from an invalid batch',()=>{
 const cal=clock('UTC','2026-01-01T00:00Z')
 const p={Repeat:'dates',Dates:['2026-02-11','2026-12-31'],Start:'23:59',End:'',Interval:0,Enabled:true}
 assert.ok(singleRound(p))
 assert.equal(planLength(p),1)
 assert.equal(dayWindow(p,cal.today,cal).slots.length,0)
 assert.deepEqual(candidateDays(p,cal),[41,364])
 assert.equal(daySchedule([p],cal,41).times.size,1)
 assert.equal(daySchedule([p],cal,42).times.size,0)
 const batch={...p,End:'00:59',DurationMinutes:60}
 assert.ok(!singleRound(batch))
 global.t=key=>key
 try{
  assert.equal(timeError(batch,cal),'plan.intervalError')
  assert.equal(timeError({...batch,Interval:15,DurationMinutes:1440},cal),'plan.tooLong')
  assert.equal(timeError({...p,Dates:[p.Dates[0]]},cal),'plan.pickDates')
 }finally{delete global.t}
})

test('look up offsets on the selected date, keeping both folded slots only for interval windows',()=>{
 const cal=clock('America/New_York','2026-01-01T05:10Z')
 const at=date=>localDay(date)+90
 const p={Repeat:'daily',Start:'01:30',Interval:0,End:''}
 assert.equal(cal.instants(at('2026-07-01'))[0],Date.parse('2026-07-01T05:30Z')/60000)
 assert.deepEqual(cal.instants(at('2026-03-08')+60),[])
 const fold=localDay('2026-11-01')
 const slots=dayWindow(p,fold,cal).slots
 assert.deepEqual(slots.map(s=>s.minute),[Date.parse('2026-11-01T05:30Z')/60000])
 const sequence={...p,Repeat:'dates',Dates:['2026-10-28','2026-11-01'],End:'01:40',Interval:10,DurationMinutes:10}
 assert.equal(dayWindow(sequence,fold,cal).slots.length,2)
 assert.equal(roundsOn(sequence,'2026-11-01',cal),2)
 assert.equal(roundsOn({...sequence,Start:'02:00',End:'04:00',DurationMinutes:120,Interval:30},'2026-03-08',cal),2)
})

test('legacy daily and continuous plans keep their original boundaries',()=>{
 const cal=clock('UTC','2026-12-31T00:00Z')
 const p={Start:'23:50',End:'00:20',Interval:15}
 assert.deepEqual(dayWindow(p,cal.today,cal).slots.map(s=>s.at),[5,1430])
 const long={...p,StartDate:'2026-12-31',DurationMinutes:1470}
 assert.equal(dayWindow(long,cal.today,cal).slots.length,1)
 assert.equal(dayWindow(long,cal.today+1440,cal).slots.length,96)
 assert.deepEqual(dayWindow(long,cal.today+2880,cal).slots.map(s=>s.at),[5])
 assert.equal(dayWindow({...long,Unlimited:true},cal.today+2880,cal).slots.length,96)
})
