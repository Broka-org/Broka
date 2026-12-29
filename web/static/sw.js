const key='broka-shell-2'
self.addEventListener('install',ev=>ev.waitUntil(caches.open(key).then(cache=>cache.addAll(['/static/offline.html','/static/logo.svg']))))
self.addEventListener('activate',ev=>ev.waitUntil(self.clients.claim()))
// Never cache authenticated responses, user uploads, or private discussions.
self.addEventListener('fetch',ev=>{
 if(ev.request.mode==='navigate'&&ev.request.method==='GET')ev.respondWith(fetch(ev.request).catch(()=>caches.match('/static/offline.html')))
})
self.addEventListener('push',ev=>{
 const fa=self.navigator.language.startsWith('fa')
 ev.waitUntil(self.registration.showNotification(fa?'بروکا':'Broka',{body:fa?'اعلان تازه‌ای دارید':'You have a new notification',icon:'/static/app192.png',tag:'broka-alert'}))
})
self.addEventListener('notificationclick',ev=>{ev.notification.close();ev.waitUntil(self.clients.openWindow('/notifications'))})
