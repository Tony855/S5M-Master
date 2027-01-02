'use strict';
const assert=require('node:assert/strict');const fs=require('node:fs');const vm=require('node:vm');
const sandbox={window:{}};vm.runInNewContext(fs.readFileSync('server/web/admin-templates.js','utf8'),sandbox,{filename:'admin-templates.js'});
assert.equal(typeof sandbox.window.S5MAdminTemplates.createTemplates,'function');
const calls=[],messages=[],confirmations=[];let listCalls=0,profileYaml='base: true',currentVersion=1,firstListResolve;
const response=data=>({ok:true,status:200,json:async()=>data});
const firstList=new Promise(resolve=>{firstListResolve=resolve;});
const api=async(path,options={})=>{calls.push({path,options});if(path==='/api/v1/mihomo/templates'){listCalls++;return listCalls===1?firstList:response({templates:[{template_id:'default',platform_scope:'linux'}]});}
if(path==='/api/v1/mihomo/templates/default')return response({draft_yaml:profileYaml,current_version:currentVersion});
if(path.endsWith('/versions'))return response({versions:[{version:1},{version:2}]});
if(path.endsWith('/nodes'))return response({nodes:[{machine_code:'linux-1',runtime_platform:'linux'},{machine_code:'win-1',runtime_platform:'windows'}]});
if(path==='/api/v1/mihomo/template/validate')return response({ok:true,message:'validated'});
if(path.endsWith('/draft')){profileYaml=JSON.parse(options.body).yaml;return response({message:'draft saved'});}
if(path.endsWith('/publish')){currentVersion=2;return response({version:2,message:'published'});}
if(path.endsWith('/apply-batch'))return response({results:[{machine_code:'linux-1',ok:true}],succeeded_count:1,failed_count:0});
if(path.endsWith('/template/rollback'))return response({message:'rolled back'});
if(path.includes('/versions/'))return response({message:'deleted'});
if(path==='/api/v1/settings')return response({message:'settings saved'});
throw new Error('unexpected API path '+path);
};
const ws=async payload=>({data:{bootstrap_dns:'1.1.1.1',mihomo_dns_nameservers:'223.5.5.5',mihomo_dns_proxy_enabled:'false'}});
const ref=value=>({value}),computed=getter=>Object.defineProperty({},'value',{get:getter});
const mod=sandbox.window.S5MAdminTemplates.createTemplates({ref,computed,api,sendBrowserWSControl:ws,showMsg:(...x)=>messages.push(x),ElementPlus:{ElMessageBox:{confirm:async(...x)=>{confirmations.push(x);}}}});
(async()=>{
const load=mod.loadMihomoTemplate();const duplicate=mod.loadMihomoTemplate();assert.equal(load,duplicate,'template refreshes must share one in-flight promise');
firstListResolve({ok:true,json:async()=>({templates:[{template_id:'default',platform_scope:'linux'}]})});await load;
assert.equal(listCalls,2,'a queued refresh must execute after the first template load');
assert.deepEqual(Array.from(mod.templateEligibleNodes.value).map(x=>x.machine_code),['linux-1']);
mod.templateDraftYaml.value='unsaved local draft';await mod.loadMihomoTemplate();assert.equal(mod.templateDraftYaml.value,'unsaved local draft','same-template refresh must preserve unsaved draft');
mod.templateDraftYaml.value='validated yaml';await mod.validateMihomoTemplateDraft();assert.equal(mod.templateValidation.value.ok,true);
await mod.saveMihomoTemplateDraft();assert.equal(mod.templateSavedYaml.value,'validated yaml');
const beforePublish=calls.length;await mod.publishMihomoTemplate();const publishCalls=calls.slice(beforePublish).map(x=>x.path).filter(x=>x.includes('/template/validate')||x.endsWith('/draft')||x.endsWith('/publish'));
assert.deepEqual(publishCalls,['/api/v1/mihomo/template/validate','/api/v1/mihomo/templates/default/draft','/api/v1/mihomo/templates/default/publish'],'publish must validate, save the exact draft, then publish');
mod.templateSelectedNodeCodes.value=['linux-1'];await mod.applyMihomoTemplateToNode(2);assert.equal(mod.templateBatchResults.value.length,1);
mod.templateSelectedNode.value='linux-1';await mod.rollbackMihomoNodeTemplate();assert.ok(confirmations.length>=3);
const beforeDelete=calls.length;await mod.deleteMihomoTemplateVersion(2);assert.equal(calls.length,beforeDelete,'current published version must not be deletable');
await mod.deleteMihomoTemplateVersion(1);assert.ok(calls.some(x=>x.path.endsWith('/versions/1')));
await mod.loadDnsSettings();assert.equal(mod.dnsBootstrapResolversText.value,'1.1.1.1');assert.equal(mod.dnsProxyEnabled.value,false);
mod.dnsBootstrapResolversText.value='9.9.9.9';mod.dnsProxyEnabled.value=true;await mod.saveDnsSettings();const dnsSave=calls.find(x=>x.path==='/api/v1/settings'&&x.options.method==='PUT');assert.ok(dnsSave);assert.equal(JSON.parse(dnsSave.options.body).mihomo_dns_proxy_enabled,'true');
console.log('PASS Mihomo template and Master DNS module tests');
})().catch(e=>{console.error(e);process.exitCode=1;});
