'use strict';
const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const sandbox={window:{}};
vm.runInNewContext(fs.readFileSync('server/web/admin-realtime.js','utf8'),sandbox,{filename:'admin-realtime.js'});
assert.equal(typeof sandbox.window.S5MAdminRealtime.createRealtime,'function');
const entries={value:[{code:'node-A',online:true,last_seen:990},{code:'node-B',online:false,last_seen:0}]};
const overview={value:{remote_nodes:[{machine_code:'node-A',online:true,last_seen:990},{machine_code:'node-B',online:false,last_seen:0}]}};
const selectedAgentCode={value:'node-A'},page={value:'instances'};
const calls=[],history=[],invalidated=[],resolved=[],rejected=[],clock=[];
let timerCallback=null,clearedTimer=null,realtimeStatus='connected';
let bindingRevision=0,statusRevision=0;
const revisions={getBindingRevision:()=>bindingRevision,getStatusRevision:()=>statusRevision,bumpBindingRevision:()=>++bindingRevision,bumpStatusRevision:()=>++statusRevision};
const realtime=sandbox.window.S5MAdminRealtime.createRealtime({
 browserWSRPC:{resolve:value=>resolved.push(value),rejectAll:value=>rejected.push(value)},revisions,consoleRef:{warn(){},error(){}},
 page,overview,agentEntries:entries,selectedAgentCode,
 findAgentEntryIndex:code=>entries.value.findIndex(item=>item.code===code),
 appendAgentSessionHistory:(...args)=>history.push(args),
 appendAgentCommandHistory:(...args)=>history.push(args),
 invalidateAgentConfigDetail:code=>invalidated.push(code),
 loadAgentsData:()=>calls.push('agents'),loadOverview:()=>{calls.push('overview');return Promise.resolve();},
 loadProxies:()=>calls.push('proxies'),loadAgentSourceRouting:code=>calls.push('routing:'+code),
 loadMihomoTemplate:()=>calls.push('templates'),loadDnsSettings:()=>calls.push('dns'),loadSystemLogs:()=>calls.push('system'),
 syncServerClock:value=>clock.push(value),serverNowSeconds:()=>1000,getRealtimeStatus:()=>realtimeStatus,
 isAgentHeartbeatOnline:(lastSeen,now)=>Number(lastSeen)>0&&now-Number(lastSeen)<=90,
 normalizeTelemetryFields:(status,receivedAt)=>({connections:Number(status.connections)||0,uploadSpeed:Number(status.upload_speed)||0,downloadSpeed:Number(status.download_speed)||0,telemetryUpdatedAt:receivedAt}),
 normalizeMihomoVersion:value=>String(value||''),formatAgentTimestamp:value=>'t'+value,
 withRemoteNodeCounts:(current,nodes)=>({...current,remote_nodes:nodes,agent_online:nodes.filter(x=>x.online&&x.connection_state!=='unknown').length,remote_online:nodes.filter(x=>x.online&&x.connection_state!=='unknown').length,mihomo_healthy:nodes.filter(x=>x.healthy&&x.connection_state!=='unknown').length,remote_mihomo_healthy:nodes.filter(x=>x.healthy&&x.connection_state!=='unknown').length}),
 expireStaleRemoteNodes:(nodes,now)=>({changed:true,nodes:nodes.map(item=>({...item,online:false,connection_state:'offline',healthy:false,mihomo_api_online:false})),online:0,mihomoHealthy:0}),
 setIntervalRef:callback=>{timerCallback=callback;return 77;},clearIntervalRef:id=>{clearedTimer=id;}
});
(async()=>{
 const request={type:'request.result',request_id:'req-1',ok:true,data:{accepted:true}};
 realtime.onMessage({data:JSON.stringify(request)});
 assert.equal(resolved.length,1,'request.result envelopes must resolve the existing browser RPC request');
 assert.equal(resolved[0].request_id,request.request_id);
 assert.equal(resolved[0].type,request.type);
 assert.equal(resolved[0].ok,true);
 assert.equal(resolved[0].data.accepted,true);
 realtime.onMessage({data:'not-json'});
 assert.equal(resolved.length,1,'malformed frames must be ignored safely');

 realtime.onMessage({data:JSON.stringify({type:'agent.binding.revoked',machine_code:'node-A'})});
 assert.equal(entries.value.some(item=>item.code==='node-A'),false,'revoked Agent must be removed from the unique list');
 assert.equal(selectedAgentCode.value,'','revoking the selected Agent must clear selection');
 assert.deepEqual(invalidated,['node-A']);
 assert.ok(calls.includes('agents'));
 assert.equal(realtime.getAgentBindingRevision(),1);

 realtime.onMessage({data:JSON.stringify({type:'agent.binding.updated',machine_code:'node-B'})});
 assert.equal(realtime.getAgentBindingRevision(),2,'binding updates must invalidate older list snapshots');
 assert.ok(invalidated.includes('node-B'));

 entries.value=[{code:'node-B',online:false,last_seen:0}];
 overview.value={remote_nodes:[{machine_code:'node-B',online:false,last_seen:0}]};
 realtime.onMessage({data:JSON.stringify({type:'agent.status.updated',machine_code:'node-B',server_time:1000,last_seen:1000,status:{hostname:'edge-b',mihomo_process_running:true,mihomo_api_healthy:true,mihomo_version:'v1.20.0'}})});
 assert.deepEqual(clock,[1000]);
 assert.equal(entries.value[0].online,true);
 assert.equal(entries.value[0].hostname,'edge-b');
 assert.equal(entries.value[0].mihomoApiHealthy,true);
 assert.equal(overview.value.remote_nodes[0].healthy,true);
 assert.equal(realtime.getAgentStatusRevision(),1);
 assert.ok(history.some(item=>item[1]==='连接状态已恢复'));

 realtime.onMessage({data:JSON.stringify({type:'agent.status.updated',machine_code:'node-B',last_seen:999,status:{hostname:'stale'}})});
 assert.equal(entries.value[0].hostname,'edge-b','older heartbeat events must not roll state backwards');
 assert.equal(realtime.getAgentStatusRevision(),1);

 const telemetry={type:'agent.telemetry.updated',machine_code:'node-B',received_at_ms:1000500,event_seq:1,status:{connections:4,upload_speed:12,download_speed:34}};
 realtime.onMessage({data:JSON.stringify(telemetry)});
 assert.equal(entries.value[0].connections,4);
 assert.equal(overview.value.remote_nodes[0].connections,4);
 assert.equal(entries.value[0].telemetryUpdatedAt,1000500);
 assert.equal(realtime.getAgentStatusRevision(),2);
 realtime.onMessage({data:JSON.stringify({...telemetry,received_at_ms:1000600,status:{connections:99}})});
 assert.equal(entries.value[0].connections,4,'duplicate telemetry sequence numbers must be rejected');
 assert.equal(realtime.getAgentStatusRevision(),2);

 realtime.onMessage({data:JSON.stringify({type:'agent.command.queued',machine_code:'node-B',command_id:'cmd-1',command_type:'mihomo.update',at_ms:1001000,version:'1.20.0'})});
 assert.equal(entries.value[0].pendingCommand.id,'cmd-1');
 realtime.onMessage({data:JSON.stringify({type:'agent.command.updated',machine_code:'node-B',command_id:'cmd-1',command_type:'mihomo.update',status:'success',message:'updated',at_ms:1002000})});
 assert.equal(entries.value[0].pendingCommand,null);
 assert.equal(entries.value[0].commandResult.status,'success');
 assert.equal(entries.value[0].lastCommandAtMs,1002000);

 selectedAgentCode.value='node-B';
 calls.length=0;realtime.onOpen();
 assert.ok(calls.includes('agents')&&calls.includes('proxies')&&calls.includes('routing:node-B'),
   'reconnect on the instances page must refresh Agent, proxy, and selected source-routing snapshots');
 calls.length=0;page.value='templates';realtime.onOpen();
 assert.ok(calls.includes('templates')&&calls.includes('dns'),'template reconnect must refresh both template and Master DNS state');
 calls.length=0;page.value='system';realtime.onOpen();assert.ok(calls.includes('system'));
 // A new socket epoch resets per-Agent telemetry sequence and render watermarks.
 realtime.onMessage({data:JSON.stringify({type:'agent.telemetry.updated',machine_code:'node-B',received_at_ms:1000700,event_seq:1,status:{connections:6,upload_speed:56,download_speed:78}})});
 assert.equal(entries.value[0].connections,6,'first telemetry frame in a new socket epoch must be accepted after sequence reset');
 assert.equal(entries.value[0].telemetryUpdatedAt,1000700);

 entries.value=[{code:'expired',online:true,last_seen:800}];
 overview.value={remote_nodes:[{machine_code:'expired',online:true,last_seen:800}]};
 realtime.startStaleStatusTimer();assert.equal(typeof timerCallback,'function');
 const beforeExpiry=realtime.getAgentStatusRevision();timerCallback();
 assert.equal(entries.value[0].online,false,'stale heartbeat timer must mark expired Agent rows offline');
 assert.equal(entries.value[0].connectionState,'offline','confirmed heartbeat expiry sets connection state offline');
 assert.equal(overview.value.remote_nodes[0].online,false,'stale heartbeat timer must expire dashboard rows');
 assert.equal(overview.value.remote_nodes[0].connection_state,'offline','confirmed dashboard heartbeat expiry sets connection state offline');
 assert.equal(realtime.getAgentStatusRevision(),beforeExpiry+1);
 assert.ok(history.some(item=>item[0]==='expired'&&item[1]==='连接状态已变为离线'));
 realtime.stopStaleStatusTimer();assert.equal(clearedTimer,77);

 entries.value=[{code:'master-unknown',online:true,connectionState:'online',last_seen:800}];
 overview.value={remote_nodes:[{machine_code:'master-unknown',online:true,connection_state:'online',last_seen:800,healthy:true}],master_connection_state:'connected'};
 realtimeStatus='reconnecting';
 realtime.onClose();
 assert.equal(entries.value[0].online,true,'Master realtime loss preserves last-known Agent liveness');
 assert.equal(entries.value[0].connectionState,'unknown','Master realtime loss exposes connection certainty as unknown');
 assert.equal(overview.value.remote_nodes[0].online,true,'Master realtime loss must not bulk-mark dashboard Agents offline');
 assert.equal(overview.value.remote_nodes[0].connection_state,'unknown');
 assert.equal(overview.value.master_connection_state,'unknown');
 realtime.startStaleStatusTimer();
 timerCallback();
 assert.equal(entries.value[0].online,true,'heartbeat expiry is suspended while Master realtime is unavailable');
 assert.equal(entries.value[0].connectionState,'unknown');
 realtimeStatus='connected';
 timerCallback();
 assert.equal(entries.value[0].online,false,'stale heartbeat becomes offline only after Master realtime recovers');
 assert.equal(entries.value[0].connectionState,'offline');
 realtime.stopStaleStatusTimer();
 assert.equal(rejected.length,1,'socket close must reject pending browser RPCs');
 console.log('PASS admin realtime event coordination regression tests');
})().catch(error=>{console.error(error);process.exitCode=1;});
