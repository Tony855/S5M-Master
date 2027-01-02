'use strict';
const assert=require('node:assert/strict');const fs=require('node:fs');const vm=require('node:vm');
const sandbox={window:{}};vm.runInNewContext(fs.readFileSync('server/web/admin-agents.js','utf8'),sandbox,{filename:'admin-agents.js'});
assert.equal(typeof sandbox.window.S5MAdminAgents.createAgents,'function');
// Root Vue setup must expose every source-routing preview state consumed by index.html.
const appSource=fs.readFileSync('server/web/app.js','utf8');
const sourceRoutingTemplate=fs.readFileSync('server/web/index.html','utf8');
assert.match(sourceRoutingTemplate,/sourceRoutingPreviewErrors\[selectedAgent\.code\]/);
assert.match(sourceRoutingTemplate,/agent-source-bulk-toolbar/,'device source routing UI must expose multi-proxy bulk controls');
assert.match(sourceRoutingTemplate,/applySourceProxyBulkSettings\(selectedAgent\.code\)/,'bulk toolbar must invoke the bulk assignment action');
assert.match(sourceRoutingTemplate,/toggleAllSourceProxies\(selectedAgent\.code\)/,'device proxy batch settings must expose a select-all action');
assert.match(sourceRoutingTemplate,/sourceRoutingAllProxiesSelected\(selectedAgent\.code\)/,'select-all action label must reflect the current selection state');
assert.match(sourceRoutingTemplate,/:disabled=\"sourceRoutingBusy\[selectedAgent\.code\]\" @change=\"toggleSourceProxy/,'proxy selection must be disabled during preview/save');
assert.match(sourceRoutingTemplate,/:disabled=\"sourceRoutingBusy\[selectedAgent\.code\]\" @change=\"setSourceProxyPool/,'per-proxy pool editor must be disabled during preview/save');
assert.match(sourceRoutingTemplate,/:disabled=\"sourceRoutingBusy\[selectedAgent\.code\]\" @change=\"setSourceProxyMode/,'per-proxy mode editor must be disabled during preview/save');
const rootSetupReturn=appSource.slice(appSource.lastIndexOf('    return {'));
assert.match(rootSetupReturn,/sourceRoutingPreviewErrors,/,'root Vue setup return must expose the state consumed by index.html');
assert.match(rootSetupReturn,/sourceRoutingBulkDrafts,/,'root Vue setup return must expose bulk assignment drafts');
assert.match(rootSetupReturn,/toggleAllSourceProxies,/,'root Vue setup return must expose select-all proxy action');
assert.match(rootSetupReturn,/sourceRoutingSelectableProxyIDs,/,'root Vue setup return must expose selectable proxy candidates');
assert.match(rootSetupReturn,/sourceRoutingAllProxiesSelected,/,'root Vue setup return must expose select-all state');

const apiCalls=[],wsCalls=[],messages=[],confirmations=[];let statusRevision=0,bindingRevision=0,projectQueue=[];let sourcePreviewQueue=[],confirmationQueue=[];
let proxyModeResponse={A:'rule',B:'game'};let hostState={generation:7,enabled:true,policy:{trusted_sources:{ipv4:['192.0.2.1'],ipv6:['2001:db8::1/64']}}};
const response=data=>({ok:true,status:200,json:async()=>data});
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {resolve,promise};};
const flush=async()=>{for(let i=0;i<8;i++)await new Promise(resolve=>setImmediate(resolve));};
let listQueue=[];
const api=async(path,options={})=>{
 apiCalls.push({path,options});
 if(path==='/api/v1/nodes/proxy-modes')return response(proxyModeResponse);
 if(path.endsWith('/source-routing/preview')){const pending=sourcePreviewQueue.shift();return pending?pending.promise:response({revision:3,allocations:null,added_proxy_ids:null,removed_proxy_ids:null,changed_proxy_ids:null});}
 if(path.endsWith('/source-routing'))return response({revision:3,pools:[{id:1,name:'LAN',cidr:'192.168.1.0/24',enabled:true}],proxies:[{proxy_id:11,name:'Proxy 11',enabled:true,mode:'rule',selected:true,pool_id:1,allocation_mode:'single'},{proxy_id:12,name:'Proxy 12',enabled:true,mode:'rule',selected:false,pool_id:0,allocation_mode:''}]});
 if(path.includes('/host-isolation/audit'))return response({items:[{event:'enabled'}]});
 if(path.endsWith('/host-isolation')&&options.method==='PUT'){hostState={...hostState,enabled:true};return response({message:'saved'});}
 if(path.endsWith('/host-isolation'))return response(hostState);
 if(path.endsWith('/host-isolation/retry'))return response({message:'retry queued'});
 if(path.endsWith('/proxy-mode'))return response({message:'mode saved'});
 return response({message:'ok'});
};
const win={confirm:()=>true,fetch:async()=>({ok:true,status:200,json:async()=>({token:'subscription-token'})}),URL:class{constructor(path){this.path=path;this.searchParams={set(){}}}toString(){return this.path;}},location:{href:'https://master.example/'},console:{warn(){},error(){}}};
const selectedConfigNode={value:''},configYaml={value:''},pageRef={value:'dashboard'},pageWatchers=[];
const agents=sandbox.window.S5MAdminAgents.createAgents({
 ref:value=>({value}),reactive:value=>value,computed:getter=>Object.defineProperty({},'value',{get:getter}),watch(source,callback){if(source===pageRef)pageWatchers.push(callback);},
 api,sendBrowserWSControl:async payload=>{wsCalls.push(payload);if(payload.type==='agents.list.get'){const item=listQueue.shift();return item?(item.promise||item):{data:{A:{server_time:1000}}};}if(payload.type==='agent.binding.generate')return {data:{token:'generated-token'}};if(payload.type==='agent.binding.revoke')return {message:'revoked'};if(payload.type==='agent.mihomo.update')return {message:'update queued'};return {data:{ok:true,message:'done'}};},
 showMsg:(...args)=>messages.push(args),ElementPlus:{ElMessageBox:{confirm:async(...args)=>{confirmations.push(args);const pending=confirmationQueue.shift();if(pending)return pending.promise;},prompt:async()=>({value:'remark'})}},
 windowRef:win,adminAgentSnapshot:{project:()=>projectQueue.length?projectQueue.shift():[{code:'A',authorized:true,online:true}]},page:pageRef,
 getAgentBindingRevision:()=>bindingRevision,getAgentStatusRevision:()=>statusRevision,
 syncServerClock(){},serverNowSeconds:()=>1000,isAgentHeartbeatOnline:()=>true,normalizeTelemetryFields:x=>x,
 normalizeMihomoVersion:x=>x,formatAgentTimestamp:x=>String(x),
 selectedConfigNode,configYaml,safeCopy:async()=>true,authHeaders:()=>({Authorization:'Bearer x'}),logout(){},consoleRef:win.console
});
(async()=>{
 agents.agentEntries.value=[{code:'keep'}];
 const one=deferred(),two=deferred();listQueue=[one,two];projectQueue=[[{code:'stale'}],[{code:'fresh'}]];
 const first=agents.loadAgentsData();statusRevision=1;
 one.resolve({data:{A:{server_time:1000}}});await first;await flush();
 assert.deepEqual(Array.from(agents.agentEntries.value).map(x=>x.code),['keep'],'stale list must not overwrite a newer live status');
 assert.equal(wsCalls.filter(x=>x.type==='agents.list.get').length,2,'status revision changes must schedule one fresh list');
 two.resolve({data:{A:{server_time:1000}}});await flush();
 assert.deepEqual(Array.from(agents.agentEntries.value).map(x=>x.code),['fresh']);

 agents.hostIsolationInput.value='192.0.2.1\n198.51.100.0/24\n2001:db8::1/64\n2001:db8:1::/48\n192.0.2.1\nbad';
 assert.deepEqual(Array.from(agents.hostIsolationParsed.value.ipv4),['192.0.2.1','198.51.100.0/24']);
 assert.deepEqual(Array.from(agents.hostIsolationParsed.value.ipv6),['2001:db8::1/64','2001:db8:1::/48']);
 assert.deepEqual(Array.from(agents.hostIsolationParsed.value.duplicates),['192.0.2.1']);
 assert.equal(agents.hostIsolationParsed.value.invalid[0].line,6);
 agents.hostIsolationMachineCode.value='A';agents.hostIsolationState.value={generation:7,enabled:true,policy:{}};
 agents.hostIsolationInput.value='';const beforeEmpty=apiCalls.length;await agents.saveAgentHostIsolation(true);
 assert.equal(apiCalls.length,beforeEmpty,'empty allowlist must never be sent to enable Host Isolation');
 assert.match(agents.hostIsolationError.value,/白名单为空时保持网络隔离关闭/);
 agents.hostIsolationInput.value='10.0.0.1\n2001:db8::5/64';await agents.saveAgentHostIsolation(true);
 const put=apiCalls.find(x=>x.path.endsWith('/host-isolation')&&x.options.method==='PUT');
 const body=JSON.parse(put.options.body);assert.equal(body.expected_generation,7);assert.deepEqual(body.policy.trusted_sources.ipv4,['10.0.0.1']);assert.deepEqual(body.policy.trusted_sources.ipv6,['2001:db8::5/64']);

 await agents.loadAgentSourceRouting('A');assert.equal(agents.sourceRoutingDrafts.A[0].proxy_id,11);
 agents.toggleSourceProxy('A',12,true);
 assert.equal(agents.sourceRoutingSelectedCount('A'),2,'two proxy nodes should be selectable for batch configuration');
 agents.sourceRoutingBulkDrafts.A.pool_id=1;agents.sourceRoutingBulkDrafts.A.mode='pool';
 assert.equal(agents.applySourceProxyBulkSettings('A'),true,'bulk assignment should apply to the selected proxy nodes');
 assert.deepEqual(Array.from(agents.sourceRoutingDrafts.A).map(item=>({proxy_id:item.proxy_id,pool_id:item.pool_id,mode:item.mode})),[
   {proxy_id:11,pool_id:1,mode:'pool'},{proxy_id:12,pool_id:1,mode:'pool'}
 ],'bulk settings must update only selected proxy assignment drafts');
 agents.setSourceProxyMode('A',12,'single');
 assert.equal(agents.sourceProxyAssignment('A',11).mode,'pool','single-proxy edit must leave other assignments unchanged');
 assert.equal(agents.sourceProxyAssignment('A',12).mode,'single','single-proxy edit must remain available after bulk changes');
 assert.deepEqual(Array.from(agents.sourceRoutingSelectableProxyIDs('A')),[11,12],
   'select-all candidates must match the authorized configurable proxy rows rendered for the device');
 assert.equal(agents.sourceRoutingAllProxiesSelected('A'),true,'all rendered configurable proxies should be recognized as selected');
 assert.equal(agents.toggleAllSourceProxies('A'),true,'select-all toggle should clear a fully selected proxy set');
 assert.equal(agents.sourceRoutingSelectedCount('A'),0,'cancel select-all should clear all matching proxy drafts');
 assert.equal(agents.sourceRoutingAllProxiesSelected('A'),false,'cleared proxy set must no longer report all selected');
 assert.equal(agents.toggleAllSourceProxies('A'),true,'select-all toggle should select every eligible proxy');
 assert.equal(agents.sourceRoutingSelectedCount('A'),2,'select-all should add every eligible proxy to the draft');
 assert.equal(agents.sourceRoutingAllProxiesSelected('A'),true,'select-all should mark all eligible proxy rows selected');
 agents.toggleAllSourceProxies('A');
 agents.toggleSourceProxy('A',12,true);
 await agents.previewAgentSourceRouting('A');
 assert.deepEqual(Array.from(agents.sourceRoutingPreviews.A.allocations),[],'null allocation arrays must normalize to empty arrays instead of breaking preview rendering');
 assert.deepEqual(Array.from(agents.sourceRoutingPreviews.A.added_proxy_ids),[]);
 assert.deepEqual(Array.from(agents.sourceRoutingPreviews.A.removed_proxy_ids),[]);
 assert.deepEqual(Array.from(agents.sourceRoutingPreviews.A.changed_proxy_ids),[]);
 assert.equal(agents.sourceRoutingPreviewErrors.A,undefined);

 // A device refresh while preview is in flight must invalidate its captured draft version.
 const stalePreviewGate=deferred();sourcePreviewQueue.push(stalePreviewGate);
 const stalePreviewPromise=agents.previewAgentSourceRouting('A');
 await agents.loadAgentSourceRouting('A');
 stalePreviewGate.resolve(response({revision:3,allocations:[],added_proxy_ids:[],removed_proxy_ids:[],changed_proxy_ids:[]}));
 await stalePreviewPromise;
 assert.equal(agents.sourceRoutingPreviews.A,undefined,'preview response captured before a device refresh must be discarded');
 assert.match(agents.sourceRoutingPreviewErrors.A,/草稿或设备版本已变化/,'obsolete preview must request a fresh preview');

 agents.toggleSourceProxy('A',12,true);
 // Edits made while the confirmation dialog is open must invalidate the preview.
 await agents.previewAgentSourceRouting('A');
 const confirmGate=deferred();confirmationQueue.push(confirmGate);
 const saveCountBeforeRace=apiCalls.filter(x=>x.path.endsWith('/source-routing')&&x.options.method==='PUT').length;
 const saveRace=agents.saveAgentSourceRouting('A');await flush();
 agents.setSourceProxyMode('A',12,'single');
 confirmGate.resolve();await saveRace;
 assert.equal(apiCalls.filter(x=>x.path.endsWith('/source-routing')&&x.options.method==='PUT').length,saveCountBeforeRace,
   'save must not submit a preview after the draft changes during confirmation');
 assert.equal(agents.sourceRoutingPreviews.A,undefined,'stale preview must be cleared after confirmation race');

 // Method-level busy guards protect against changes even if a UI event slips through.
 const modeBeforeBusy=agents.sourceProxyAssignment('A',12).mode;
 agents.sourceRoutingBusy.A=true;agents.setSourceProxyMode('A',12,'pool');
 assert.equal(agents.sourceProxyAssignment('A',12).mode,modeBeforeBusy,'single edits must be ignored while preview/save is busy');
 agents.sourceRoutingBusy.A=false;

 const beforePageReturn=apiCalls.filter(x=>x.path.endsWith('/source-routing')).length;
 pageRef.value='proxies';
 pageRef.value='instances';
 pageWatchers[0]('instances');
 await flush();
 assert.equal(apiCalls.filter(x=>x.path.endsWith('/source-routing')).length,beforePageReturn+1,
   'returning to device management must refresh authorization-backed proxy candidates');
 proxyModeResponse={A:'rule',B:'game'};await agents.loadMachineProxyModes([{code:'A'},{code:'B'}]);
 assert.equal(agents.machineProxyModes.A,'rule');assert.equal(agents.machineProxyModes.B,'game');
 proxyModeResponse={A:'rule'};await agents.loadMachineProxyModes([{code:'A'},{code:'B'}]);
 assert.ok(agents.machineProxyModeLoadErrors.A);
 const beforeBlocked=apiCalls.length;await agents.saveMachineProxyMode('A');assert.equal(apiCalls.length,beforeBlocked,'mode save must be blocked while source mode load is uncertain');
 delete agents.machineProxyModeLoadErrors.A;agents.machineProxyModes.A='rule';await agents.saveMachineProxyMode('A');
 assert.ok(apiCalls.some(x=>x.path.endsWith('/proxy-mode')&&x.options.method==='PUT'));

 agents.kernelUpdateMachineCode.value='A';agents.kernelUpdateInfo.value={arch:'x86_64',current_version:'v1.0.0'};
 agents.kernelUpdateVersion.value='v1.2.3';agents.kernelUpdateSHA256.value='a'.repeat(64);
 await agents.queueAgentKernelUpdate();assert.ok(wsCalls.some(x=>x.type==='agent.mihomo.update'&&x.sha256==='a'.repeat(64)));
 const updatesBefore=wsCalls.filter(x=>x.type==='agent.mihomo.update').length;agents.kernelUpdateSHA256.value='bad';await agents.queueAgentKernelUpdate();
 assert.equal(wsCalls.filter(x=>x.type==='agent.mihomo.update').length,updatesBefore,'invalid SHA-256 must block kernel update queueing');

 agents.newMachineCode.value='NEW';await agents.generateAgentToken();assert.equal(agents.generatedToken.value,'generated-token');assert.equal(agents.newMachineCode.value,'');
 selectedConfigNode.value='A';configYaml.value='old yaml';await agents.deleteAgent('A');assert.equal(selectedConfigNode.value,'');assert.equal(configYaml.value,'');
 
 // Config detail reads are automatic for authorized first-page devices and
 // share one in-flight request per machine code.
 pageRef.value='instances';
 const configGate=deferred();
 let activeConfigReads=0,maxConfigReads=0;
 const configCalls=[];
 const originalSend=agents.loadAgentConfigDetail;
 // Drive the same scheduler through the public list refresh path.
 const configEntries=Array.from({length:8},(_,i)=>({code:'CFG'+i,authorized:i!==2,online:i!==1}));
 agents.agentEntries.value=[];
 // The loader is stubbed at the transport boundary for deterministic concurrency checks.
 const configAgents=sandbox.window.S5MAdminAgents.createAgents({
   ref:value=>({value}),reactive:value=>value,computed:getter=>Object.defineProperty({},'value',{get:getter}),watch(){},
   api,sendBrowserWSControl:async payload=>{
     if(payload.type==='node.config.get'){
       configCalls.push(payload.machine_code);activeConfigReads++;maxConfigReads=Math.max(maxConfigReads,activeConfigReads);
       await new Promise(resolve=>setImmediate(resolve));activeConfigReads--;
       return {data:{config_yaml:'secret: test\\ntun:\\n  enable: false\\ndns:\\n  enable: false',candidate_sha256:'a'.repeat(64),needs_review:false}};
     }
     if(payload.type==='agents.list.get')return {data:{A:{server_time:1000}}};
     return {data:{ok:true}};
   },
   showMsg(){},ElementPlus:{ElMessageBox:{confirm:async()=>{},prompt:async()=>({value:'x'})}},windowRef:win,
   adminAgentSnapshot:{project:()=>configEntries},page:pageRef,getAgentBindingRevision:()=>0,getAgentStatusRevision:()=>0,
   syncServerClock(){},serverNowSeconds:()=>1000,isAgentHeartbeatOnline:()=>true,normalizeTelemetryFields:x=>x,
   normalizeMihomoVersion:x=>x,formatAgentTimestamp:x=>String(x),selectedConfigNode,configYaml,safeCopy:async()=>true,
   authHeaders:()=>({}),logout(){},consoleRef:win.console
 });
 await configAgents.loadAgentsData();await flush();
 assert.equal(configCalls.length,7,'all authorized first-page devices should be auto-read');
 assert.ok(maxConfigReads<=3,'configuration reads must obey the global concurrency cap');
 assert.equal(configAgents.agentConfigStatus('CFG0').label,'已加载');
 assert.equal(configAgents.agentConfigStatus('CFG1').label,'已加载','offline Agents must still report server-stored config');
 assert.equal(configAgents.agentConfigStatus('CFG2').label,'未授权','unauthorized devices must not be read');
 configAgents.invalidateAgentConfigDetail('CFG0');
 const duplicateA=configAgents.loadAgentConfigDetail('CFG0');
 const duplicateB=configAgents.loadAgentConfigDetail('CFG0');
 assert.equal(duplicateA,duplicateB,'duplicate config reads must share the in-flight promise');
 await Promise.all([duplicateA,duplicateB]);
 const beforeForce=configCalls.length;
 await configAgents.loadAgentConfigDetail('CFG0',{force:true});
 assert.equal(configCalls.length,beforeForce+1,'manual force reload must bypass the successful cache');

 console.log('PASS Agent management module regression tests');
})().catch(e=>{console.error(e);process.exitCode=1;});
