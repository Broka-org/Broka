const $=s=>document.querySelector(s), $$=s=>document.querySelectorAll(s)
const labels=document.getElementById("ui-text").dataset
$('[data-theme]').onclick=()=>{
 const light=document.documentElement.classList.toggle('light')
 try{localStorage.setItem("broka:theme",light?"light":"dark")}catch{}
}
$$('[data-nav]').forEach(x=>x.onclick=()=>document.body.classList.toggle('nav-open'))
function search(){ $('.search').classList.add('open');$('.search input').focus() }
$('[data-search]').onclick=()=>$('.search').classList.contains('open')?$('.search').classList.remove('open'):search()
document.addEventListener("keydown",ev=>{
 if((ev.metaKey||ev.ctrlKey)&&ev.code==="KeyK"){ev.preventDefault();search()}
 if(ev.key==="Escape"){
  document.body.classList.remove("nav-open");$('.search').classList.remove("open")
  $$(".drop").forEach(d=>d.open=false)
 }
})
document.addEventListener("click",ev=>{
 $$(".drop").forEach(d=>{if(!d.contains(ev.target))d.open=false})
 const confirmation=ev.target.closest("[data-confirm]")
 if(confirmation&&!confirm(confirmation.closest(".identity")?confirmation.textContent.trim()+"?":labels.textHide))ev.preventDefault()
})
const form=$('form[data-draft]')
if(form){
 const area=$('[data-body]'), key="broka:"+form.dataset.draft
 let timer
 const fields=["title","body","tags","poll","prefix","kind","days","category"]
 function save(){
  try{
   const data={}
   for(const k of fields)if(form.elements[k])data[k]=form.elements[k].value
   localStorage.setItem(key,JSON.stringify(data))
   $('[data-saved]').textContent=labels.textDraft
  }catch{}
 }
 try{
  const draft=JSON.parse(localStorage.getItem(key))
  if(draft)for(const k of fields)if(form.elements[k]&&draft[k])form.elements[k].value=draft[k]
 }catch{}
 form.oninput=()=>{clearTimeout(timer);timer=setTimeout(save,400)}
 form.onsubmit=()=>{clearTimeout(timer);try{localStorage.removeItem(key)}catch{}}
 function insert(before,after){
  area.setRangeText(before+area.value.slice(area.selectionStart,area.selectionEnd)+after,area.selectionStart,area.selectionEnd,'end')
  area.focus();save()
 }
 $$('[data-wrap]').forEach(b=>b.onclick=()=>{
  const start=b.dataset.wrap
  insert(start,start==='@['?']':start==='['?'](https://)':start.endsWith(' ')?'':start)
 })
 $('[data-bold]').onclick=()=>insert('**','**')
 $('[data-code]').onclick=()=>insert('\x60','\x60')
 $$('[data-quote]').forEach(b=>b.onclick=()=>{
  const text=b.closest('article').querySelector('.rich').innerText
  insert("> "+text.slice(0,1500).replaceAll("\n","\n> ")+"\n\n","")
  area.scrollIntoView({block:"center"})
 })
 form.querySelector('button[data-preview]').onclick=async()=>{
  const box=$('[data-render]')
  if(!box.hidden){box.hidden=true;return}
  box.hidden=false
  try{
   const res=await fetch('/preview',{method:'POST',body:new URLSearchParams({csrf:form.elements.csrf.value,body:area.value})})
   if(!res.ok)throw Error('preview')
   const json=await res.json()
   box.innerHTML=json.html
  }catch{box.textContent=labels.textPreview}
 }

}
if($('#recover')&&/^#[a-zA-Z0-9_-]{43}$/.test(location.hash)){
 $('#forgot').hidden=true
 $('#recover').hidden=false
 $('#recover [name=token]').value=location.hash.slice(1)
 history.replaceState(null,"","/recover")
}
if($('#email-token')){
 $('#email-token').value=location.hash.slice(1)
 history.replaceState(null,"","/verify")
}
$('[data-share]')?.addEventListener('click',async ev=>{
 const url=$('link[rel=canonical]').href
 try{
  if(navigator.share){await navigator.share({url,title:document.title});return}
  await navigator.clipboard.writeText(url)
  ev.currentTarget?.blur()
  $('[data-share]').textContent=labels.textCopied
 }catch(e){if(e.name!=='AbortError')prompt(labels.textLink,url)}
})
if('serviceWorker' in navigator&&window.isSecureContext){
 navigator.serviceWorker.register('/sw.js').catch(()=>{})
 const count=Number(document.body.dataset.unread)
 if(navigator.setAppBadge) (count>0?navigator.setAppBadge(count):navigator.clearAppBadge()).catch(()=>{})

}

document.querySelector('[data-prefs]')?.addEventListener('submit',()=>{try{localStorage.removeItem('broka:theme')}catch{}})
const live=$('.live[data-live=true]')
if(live){
 const box=$('#chat-scroll'),write=$('#chat-write'),status=$('#chat-status')
 const uri='/chat?room='+live.dataset.room
 let pending=false,again=false,stream
 box.scrollTop=box.scrollHeight
 async function update(scroll=false){
  if(pending){again=true;return}
  pending=true
  try{
   const res=await fetch(uri+'&partial=1',{cache:'no-store'})
   if([401,403,404].includes(res.status)){stream?.close();location.replace('/chat');return}
   if(!res.ok)throw Error()
   const html=await res.text(),bottom=box.scrollHeight-box.scrollTop-box.clientHeight<65
   if(!html.includes('data-version='))throw Error()
   box.innerHTML=html
   await window.brokaDecrypt?.(box)
   if(scroll||bottom)box.scrollTop=box.scrollHeight
  }catch{live.classList.remove('online')}
  finally{pending=false;if(again){again=false;update(true)}}
 }
 if('EventSource' in window){
  stream=new EventSource(uri+'&events=1')
  stream.onmessage=ev=>{live.classList.add('online');if(ev.data!==box.firstElementChild.dataset.version)update()}
  stream.onerror=()=>{
   live.classList.remove('online')
   if(stream.readyState===EventSource.CLOSED){update();setInterval(()=>update(),5000)}
  }
  stream.addEventListener('closed',()=>{stream.close();location.replace('/chat')})
  addEventListener('pagehide',()=>stream.close())
  addEventListener('pageshow',e=>{if(e.persisted)location.reload()})
 }else setInterval(()=>update(),4000)
 if(write){
  const msg=write.querySelector("[data-plain]"),reply=write.elements.reply,quote=$('.chat-quote')
  box.onclick=ev=>{
   const b=ev.target.closest('[data-reply]')
   if(!b)return
   reply.value=b.dataset.reply
   quote.textContent='×  '+b.closest('.bubble').querySelector('p').textContent.slice(0,90)
   quote.hidden=false;msg.focus()
  }
  quote.onclick=()=>{reply.value='';quote.hidden=true}
  msg.onkeydown=e=>{if(e.key==='Enter'&&!e.shiftKey&&!e.isComposing){e.preventDefault();write.requestSubmit()}}
  write.addEventListener("delivered",()=>{quote.click();msg.focus();update(true)})
 }
}

;(()=>{
 const search=document.querySelector('#find-admin')
 search?.addEventListener('input',()=>{for(const a of search.parentElement.querySelectorAll('a'))a.hidden=!a.textContent.toLowerCase().includes(search.value.trim().toLowerCase())})
 const el=id=>document.getElementById(id)
 el('label-add')?.addEventListener('click',()=>{
   const t=el('site-labels'),k=el('label-key').value.trim(),v=el('label-value').value.trim()
   if(!k||!v)return
   try{let m=JSON.parse(t.value||'{}');m[el('label-lang').value+'.'+k]=v;t.value=JSON.stringify(m,null,2);t.focus()}catch{t.focus();t.reportValidity()}
 })
})()
