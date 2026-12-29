'use strict';
const assert=require('node:assert/strict');const fs=require('node:fs');const vm=require('node:vm');
const sandbox={window:{}};vm.runInNewContext(fs.readFileSync('server/web/admin-system.js','utf8'),sandbox,{filename:'admin-system.js'});
assert.equal(typeof sandbox.window.S5MAdminSystem.createSystem,'function');
const calls=[],messages=[],fetchCalls=[],domCalls=[];let logoutCount=0,confirmResult=true,apiCalls=0,fetchStatus=200;
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {resolve,promise};};
const flush=async()=>{for(let i=0;i<8;i++)await new Promise(resolve=>setImmediate(resolve));};
const firstWs=deferred(),secondWs=deferred();
const wsQueue=[firstWs,secondWs,Promise.resolve({data:{logs:[]}})];
const formItems=[];
const windowRef={
  fetch:async(url,options)=>{fetchCalls.push({url,options});return {status:fetchStatus,ok:fetchStatus===200,blob:async()=>({size:1})};},
  URL:{createObjectURL:()=> 'blob:backup',revokeObjectURL:url=>domCalls.push(['revoke',url])},
  document:{body:{appendChild:link=>domCalls.push(['append',link])},createElement:()=>({click(){domCalls.push(['click']);},remove(){domCalls.push(['link-remove']);}})},
  FormData:class{append(...args){formItems.push(args);}}
};
const mod=sandbox.window.S5MAdminSystem.createSystem({
  ref:value=>({value}),
  sendBrowserWSControl:payload=>{calls.push(payload);const item=wsQueue.shift();return item.promise||item;},
  api:async(path,options)=>{apiCalls++;return {ok:true,status:200,json:async()=>({message:'restore completed'})};},
  authHeaders:()=>({Authorization:'Bearer test-token'}),logout:()=>{logoutCount++;},
  showMsg:(...args)=>messages.push(args),
  ElementPlus:{ElMessageBox:{confirm:async()=>{if(!confirmResult)throw new Error('cancelled');}}},
  windowRef
});
(async()=>{
  const first=mod.loadSystemLogs();await mod.loadSystemLogs();assert.equal(calls.length,1,'system log requests must coalesce');
  firstWs.resolve({data:{logs:'first snapshot'}});await first;await flush();assert.equal(calls.length,2,'queued system log refresh must execute');
  secondWs.resolve({data:{logs:'latest snapshot'}});await flush();assert.equal(mod.systemLogs.value,'latest snapshot');
  await mod.loadSystemLogs();assert.equal(mod.systemLogs.value,'latest snapshot','malformed log data must preserve the last usable snapshot');
  assert.ok(messages.some(x=>String(x[0]).includes('系统日志格式无效')));
  await mod.downloadBackup();assert.equal(fetchCalls[0].url,'/api/v1/backup');assert.equal(fetchCalls[0].options.headers.Authorization,'Bearer test-token');
  assert.ok(domCalls.some(x=>x[0]==='click'));assert.ok(domCalls.some(x=>x[0]==='revoke'));
  fetchStatus=401;await mod.downloadBackup();assert.equal(logoutCount,1,'backup download 401 must logout');fetchStatus=200;
  const oversized={size:128*1024*1024+1,name:'large.dump'};const oversizedEvent={target:{files:[oversized],value:'selected'}};
  const beforeOversized=apiCalls;await mod.restoreBackup(oversizedEvent);assert.equal(oversizedEvent.target.value,'');assert.equal(apiCalls,beforeOversized);
  confirmResult=false;const cancelled={target:{files:[{size:12,name:'backup.dump'}],value:'selected'}};await mod.restoreBackup(cancelled);assert.equal(apiCalls,beforeOversized);
  confirmResult=true;const event={target:{files:[{size:12,name:'backup.dump'}],value:'selected'}};
  await mod.restoreBackup(event);assert.equal(event.target.value,'');assert.equal(apiCalls,beforeOversized+1);assert.equal(formItems[0][0],'file');assert.equal(formItems[0][2],'backup.dump');
  assert.equal(logoutCount,2,'successful restore must logout after completion');assert.equal(mod.restoringBackup.value,false);
  console.log('PASS admin system operations module tests');
})().catch(error=>{console.error(error);process.exitCode=1;});
