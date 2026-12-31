import {readdir,readFile,writeFile} from 'node:fs/promises';
import {compressAsset} from './compression.mjs';
import {join,basename} from 'node:path';

async function precompress(dir) {
  for (const entry of await readdir(dir,{withFileTypes:true})) {
    const path=join(dir,entry.name);
    if (entry.isDirectory()) await precompress(path);
    else if (/\.(?:html|js|css|txt)$/.test(entry.name)) {
      await writeFile(path+'.gz',await compressAsset(entry.name, await readFile(path)));
    }
  }
}
const lock=JSON.parse(await readFile('package-lock.json','utf8'));
const notices=[];
for(const [path,meta] of Object.entries(lock.packages)){
  if (!path || meta.dev || meta.optional) continue;
  const dirs=[path];
  if(path.endsWith('@novnc/novnc'))dirs.push(join(path,'docs'));
  for(const dir of dirs){
    const files=await readdir(dir,{withFileTypes:true});
    for(const f of files.filter(f=>f.isFile()&&/^(?:licen[cs]e|copying|authors)(?:$|[.-])/i.test(f.name))){
      notices.push(path.replace(/^node_modules\//,'')+' '+meta.version+' · '+basename(f.name)+'\nSource package: '+meta.resolved+'\n\n'+await readFile(join(dir,f.name),'utf8'));
    }
  }
}
await writeFile('dist/third-party-notices.txt',notices.join('\n\n'));
await precompress('dist');
