const test=require('node:test')
const assert=require('node:assert/strict')
const fs=require('node:fs')
const path=require('node:path')
const i18next=require('../vendor/i18next.min.js')
const {detect,languages}=require('../js/i18n.js')

test('browser order, Chinese script and region, and unsupported languages',()=>{
 for(const [tags,expected] of [
  [['zh'],'zh-CN'],[['zh-SG'],'zh-CN'],[['zh-Hans-HK'],'zh-CN'],
  [['zh-TW'],'zh-TW'],[['zh-Hant'],'zh-TW'],[['zh-HK'],'zh-TW'],[['zh-MO'],'zh-TW'],
  [['fr','ja-JP','en'],'ja'],[['bad tag','ko-KR'],'ko'],[['en-GB','zh-CN'],'en'],
  [['fr-FR'],'en'],[[],'en']
 ])assert.equal(detect(tags),expected,tags.join(','))
})

test('the picker and packaged languages agree',()=>{
 const files=fs.readdirSync(path.join(__dirname,'../locales')).filter(n=>n.endsWith('.json'))
 assert.deepEqual(files.sort(),Object.keys(languages).map(k=>k+'.json').sort())
})

for(const lang of Object.keys(languages)){
 test(lang+' resolves every message with the bundled i18next and no fallback',async()=>{
  const messages=require('../locales/'+lang+'.json')
  const instance=i18next.createInstance()
  await instance.init({lng:lang,fallbackLng:false,load:'currentOnly',resources:{[lang]:{translation:messages}}})
  const categories=new Intl.PluralRules(lang).resolvedOptions().pluralCategories
  for(const [group,entries] of Object.entries(messages)){
   for(const [name,text] of Object.entries(entries)){
    const key=group+'.'+name.replace(/_(one|other)$/,'')
    const vars=Object.fromEntries(Array.from(text.matchAll(/\{\{(\w+)\}\}/g),m=>[m[1],'value']))
    if(name.endsWith('_other')){
     for(const form of categories)assert.ok(entries[name.slice(0,-6)+'_'+form],key+' needs '+form)
    }
    for(const count of Object.hasOwn(vars,'count')?[0,1,2]:[null]){
     if(count!==null)vars.count=count
     const label=instance.t(key,vars)
     assert.notEqual(label,key)
     assert.doesNotMatch(label,/\{\{|\}\}/,key)
    }
   }
  }
  if(lang==='en'){
   assert.equal(instance.t('history.total',{count:1}),'1 run')
   assert.equal(instance.t('count.tests',{count:1}),'1 test')
   assert.equal(instance.t('count.tests',{count:2}),'2 tests')
  }
 })
}
