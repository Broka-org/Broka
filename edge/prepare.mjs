import {writeFileSync} from 'node:fs';
const bucket = process.env.BROKA_S3_BUCKET || '';
if (!/^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$/.test(bucket)) throw new Error('Set BROKA_S3_BUCKET to the private R2 bucket name');
const configuration = {
  name:'broka-media', main:'worker.mjs', compatibility_date:'2026-12-27',
  workers_dev:false, preview_urls:false,
  observability:{enabled:true,logs:{enabled:true,invocation_logs:false},traces:{enabled:true,head_sampling_rate:0.01}},
  r2_buckets:[{binding:'MEDIA',bucket_name:bucket}]
};
writeFileSync(new URL('./wrangler.json',import.meta.url),JSON.stringify(configuration,null,2)+'\n',{flag:'wx'});
