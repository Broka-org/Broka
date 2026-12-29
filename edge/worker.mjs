// This Worker has no public directory or upload endpoint. Use a private R2 bucket.
const hex = value => Uint8Array.from(value.match(/../g), x => parseInt(x,16));
const reject = (status=403) => new Response(null,{status,headers:{'Cache-Control':'private, no-store'}});
async function deliver(request,env) {
  if(!['GET','HEAD'].includes(request.method)) return reject(405);
  const u=new URL(request.url),expiry=u.searchParams.get('e'),signature=u.searchParams.get('s');
  if(u.protocol!=='https:' || !/^\/broka\/[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/.test(u.pathname))return reject();
  if(!/^\d{10}$/.test(expiry)||!/^[a-f0-9]{64}$/.test(signature)||!/^[a-fA-F0-9]{64}$/.test(env.BROKA_CDN_KEY))return reject();
  const ttl=Number(expiry)-Math.floor(Date.now()/1000);
  if(ttl<1||ttl>100)return reject();
  const key=await crypto.subtle.importKey('raw',hex(env.BROKA_CDN_KEY),{name:'HMAC',hash:'SHA-256'},false,['verify']);
  const input=new TextEncoder().encode('v1\n'+u.origin+u.pathname+'\n'+expiry);
  if(!await crypto.subtle.verify('HMAC',key,hex(signature),input))return reject();
  const id=u.pathname.slice(1);
  const meta=await env.MEDIA.head(id);
  if(!meta)return reject(404);
  const mime=meta.httpMetadata?.contentType||'';
  if(!/^(audio|video)\/[a-z0-9.+-]+$|^image\/jpeg$/.test(mime))return reject(415);
  const headers=new Headers({'Content-Type':mime,'Cache-Control':'private, no-store','Accept-Ranges':'bytes',
    'X-Content-Type-Options':'nosniff','Content-Security-Policy':"default-src 'none'; sandbox",'Referrer-Policy':'no-referrer'});
  const range=request.headers.get('Range');
  let start=0,end=meta.size-1,status=200;
  if(range){
    const matches=/^bytes=(\d{0,12})-(\d{0,12})$/.exec(range);
    if(!matches||(!matches[1]&&!matches[2]))return reject(416);
    start=matches[1]?Number(matches[1]):Math.max(0,meta.size-Number(matches[2]));
    if(matches[1]&&matches[2])end=Math.min(end,Number(matches[2]));
    if(start>end){headers.set('Content-Range','bytes */'+meta.size);return new Response(null,{status:416,headers})}
    status=206;
    headers.set('Content-Range','bytes '+start+'-'+end+'/'+meta.size);
  }
  const length=end-start+1;
  headers.set('Content-Length',String(length));
  if(request.method==='HEAD')return new Response(null,{status,headers});
  const object=await env.MEDIA.get(id,{range:{offset:start,length},onlyIf:{etagMatches:meta.etag}});
  if(!object||!object.body)return reject(404);
  return new Response(object.body,{status,headers});
}
export default {
  async fetch(request,env) {
    try{return await deliver(request,env)}
    catch{console.error({event:'media_read_failed'});return reject(503)}
  }
};
