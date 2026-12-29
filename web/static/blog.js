const q=s=>document.querySelector(s)
q('#blog-theme').onclick=()=>{
 const light=document.documentElement.classList.toggle('light')
 try{localStorage.setItem('broka:blog:theme',light?'light':'dark')}catch{}
}
q('[data-prefs]')?.addEventListener('submit',()=>{try{localStorage.removeItem('broka:blog:theme')}catch{}})
const form=q('#write')
if(form){
 const title=form.elements.title,slug=form.elements.slug
 let typed=!!slug.value
 slug.oninput=()=>typed=!!slug.value
 title.oninput=()=>{if(!typed)slug.value=title.value.trim().toLowerCase().replace(/[^\p{L}\p{N}_]+/gu,'-').replace(/^-+|-+$/g,'').slice(0,120)}
 q('[data-preview]').onclick=async()=>{
  const area=q('#render')
  const res=await fetch(form.action.replace(/\/edit$/,'/preview'),{method:'POST',body:new URLSearchParams({body:form.elements.body.value,csrf:form.elements.csrf.value})})
  if(res.ok){area.innerHTML=await res.text();area.hidden=false;area.scrollIntoView({behavior:'smooth',block:'center'})}
 }
}
document.addEventListener('click',ev=>{
 const b=ev.target.closest('[data-confirm]')
 if(b&&!confirm(b.textContent.trim()+'?'))ev.preventDefault()
})
