import {createRequire} from 'node:module';
/** Normal CLI and App share the existing Library identity and public desktop lease. */
import {readFile,lstat,mkdir,open} from 'node:fs/promises';import{homedir}from'node:os';import{resolve,join}from'node:path';import{spawn}from'node:child_process';
const repo=resolve(import.meta.dirname,'..'),id='audio-annotation',application='dsh-'+id,root=join(homedir(),'Library/Application Support/FPL',application),action=process.argv[2]||'status',path=join(root,'.desktop-runtime.json');
if(!['start','open','status','stop'].includes(action)||process.argv.length>3)throw Error('用法: node scripts/local-source.mjs start|open|status|stop');
const identity=JSON.parse(await readFile(join(root,'identity.json'),'utf8'));if(identity.id!==application||identity.mode!=='embedded')throw Error('原应用身份不可用；未初始化替代数据');
async function lease(){try{const s=await lstat(path);if(!s.isFile()||s.isSymbolicLink()||s.mode&0o077)throw Error('运行租约必须仅所有者可读');const r=JSON.parse(await readFile(path,'utf8'));if(!Number.isInteger(r.pid)||!Number.isInteger(r.port)||typeof r.token!=='string')throw Error('运行租约无效');try{process.kill(r.pid,0)}catch(e){if(e.code==='ESRCH')return;throw e}return r}catch(e){if(e.code!=='ENOENT')throw e}}
async function status(){const r=await lease();return {application,root,running:Boolean(r),mode:r?.mode||'stopped',pid:r?.pid}}
if(action==='status')console.log(JSON.stringify(await status()));
else if(action==='stop'){
 const deadline=Date.now()+300000;
 while(await lease()){
  const r=await lease();if(!r)break;
  const response=await fetch(`http://127.0.0.1:${r.port}/switch`,{method:'POST',headers:{'x-fpl-runtime':r.token},signal:AbortSignal.timeout(10000)});if(!response.ok)throw Error('公开停机身份核对失败；保留实例');const state=(await response.json()).state;
  if(['dirty','busy','unavailable'].includes(state))throw Error('当前应用有未保存内容或活动任务；保留运行实例');
  if(Date.now()>deadline)throw Error('等待公开停机超时；未强制结束实例');await new Promise(r=>setTimeout(r,500));
 }
 console.log(JSON.stringify(await status()));
}else{
 await mkdir(root,{recursive:true,mode:0o700});const log=await open(join(root,'desktop-launch.log'),'a',0o600),env={...process.env};delete env.ELECTRON_RUN_AS_NODE;
 const child=spawn(await (await import(createRequire(resolve(repo,'desktop/package.json')).resolve('@fpl/desktop-runtime/development-app'))).developmentDesktopExecutable({root:repo,id:'audio-annotation',title:'录音标注工坊'}),[resolve(repo,'desktop/main.mjs')],{cwd:repo,env,detached:true,stdio:['ignore',log.fd,log.fd]});await new Promise((ok,fail)=>{child.once('spawn',ok);child.once('error',fail)});child.unref();await log.close();console.log(JSON.stringify({application,root,launch_requested:true,pid:child.pid}));
}
