(() => {
 const brand=document.querySelector('.brand')
 const logo=brand?.querySelector('img[src="/static/logo.svg"]')
 if(!logo)return
 const reduce=matchMedia('(prefers-reduced-motion: reduce)')
 const reset=()=>{logo.getAnimations().forEach(a=>a.cancel())}
 const hello=()=>{
  if(reduce.matches)return
  reset()
  logo.animate([{transform:'scale(1)'},{transform:'translateY(-3px) rotate(-12deg) scale(1.12)',offset:.32},{transform:'rotate(6deg) scale(1.04)',offset:.67},{transform:'none'}],{duration:540,easing:'ease-out'})
 }
 for(const evt of ['pointerenter','focus','pointerdown'])brand.addEventListener(evt,hello)
 reduce.addEventListener('change',reset)
})()
