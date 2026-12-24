// The UI preference belongs to this browser. Settings.Language is the
// engine's report language and must never be sent by the language picker.
const ui=(()=>{
 const languages={'zh-CN':'简体中文','zh-TW':'繁體中文',en:'English',ja:'日本語',ko:'한국어'}
 const storageKey='goecs.uiLanguage'
 let picker,preference='auto'
 // Keep in-place feedback (including errors and Undo) in the same language
 // as the controls without replaying the action that produced it.
 const messages=new Map()
 function message(el,translate){
  if(translate)messages.set(el,translate)
  else messages.delete(el)
  el.textContent=translate?translate():''
 }
 function detect(tags){
  for(const tag of tags){
   let locale
   try{locale=new Intl.Locale(tag)}catch{continue}
   if(locale.language==='zh')return locale.maximize().script==='Hant'?'zh-TW':'zh-CN'
   if(Object.hasOwn(languages,locale.language))return locale.language
  }
  return 'en'
 }
 function resolve(value){
  return value==='auto'?detect(navigator.languages?.length?navigator.languages:[navigator.language]):value
 }
 async function load(lang){
  if(i18next.hasResourceBundle(lang,'translation'))return
  const res=await fetch('/locales/'+lang+'.json')
  if(!res.ok)throw Error('locale unavailable')
  i18next.addResourceBundle(lang,'translation',await res.json())
 }
 function translatePage(){
  const lang=i18next.language
  document.documentElement.lang=lang
  for(const el of document.querySelectorAll('[data-i18n]'))el.textContent=t(el.dataset.i18n)
  for(const [el,translate] of messages)el.textContent=translate()
  picker.value=preference
  picker.setAttribute('aria-label',t('nav.language'))
  picker.title=t('nav.language')+' · '+languages[lang]
  document.getElementById('languageName').textContent=languages[lang]
 }
 async function select(value){
  if(picker.disabled)return
  picker.disabled=true
  const error=document.getElementById('languageError')
  error.textContent=''
  const lang=resolve(value)
  try{
   await load(lang)
  }catch{
   picker.value=preference
   error.textContent=t('nav.loadFailed')
   return
  }finally{picker.disabled=false}
  await i18next.changeLanguage(lang)
  preference=value
  try{localStorage.setItem(storageKey,value)}catch{}
  translatePage()
  if(state.Settings)render()
  else updateNavLabels()
 }
 async function init(){
  picker=document.getElementById('uiLanguage')
  try{
   const saved=localStorage.getItem(storageKey)
   if(Object.hasOwn(languages,saved))preference=saved
  }catch{}
  // A translation is plain text. Use textContent, or escape user data
  // explicitly when composing the few templates which use innerHTML.
  await i18next.init({lng:'en',fallbackLng:'en',load:'currentOnly',resources:{},
   interpolation:{escapeValue:false},returnEmptyString:false})
  const lang=resolve(preference)
  const [selected,english]=await Promise.allSettled([load(lang),lang==='en'?null:load('en')])
  if(selected.status==='rejected'){
   if(lang==='en'||english.status==='rejected')throw selected.reason
   preference='en'
   document.getElementById('languageError').textContent=t('nav.loadFailed')
  }else await i18next.changeLanguage(lang)
  for(const [key,name] of Object.entries(languages)){
   const option=new Option(name,key)
   option.lang=key
   picker.add(option)
  }
  picker.disabled=false
  picker.onchange=()=>select(picker.value)
  window.addEventListener('languagechange',()=>{
   if(preference!=='auto')return
   const modal=document.querySelector('dialog[open]')
   if(modal)modal.addEventListener('close',()=>select('auto'),{once:true})
   else select('auto')
  })
  translatePage()
 }
 return {init,detect,languages,message,get language(){return i18next.language}}
})()
const t=(key,values)=>i18next.t(key,values)

if(typeof module!=='undefined')module.exports=ui
