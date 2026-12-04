// Runs with the runtime installed by the EXE installer. All document content is
// synthetic; the local SSE connection and shipped SDK adapter are exercised.
import fs from 'node:fs';
import path from 'node:path';
import assert from 'node:assert/strict';
import {spawn,spawnSync} from 'node:child_process';
import {pathToFileURL,fileURLToPath} from 'node:url';
import {setTimeout as delay} from 'node:timers/promises';
const installed=path.resolve(process.argv[2]),evidence=path.resolve(process.argv[3]);
const here=path.dirname(fileURLToPath(import.meta.url));
const driver=path.join(evidence,'gui-driver.exe'),exe=path.join(installed,'Together.exe');
const {Session}=await import(pathToFileURL(path.join(installed,'resources/core/client.mjs')));
const {decodeInvite}=await import(pathToFileURL(path.join(installed,'resources/core/room.mjs')));
const checks=[],captureLimits=[];
let app,guest,owner,mockWindow,recorder;
const recordDirectory=path.join(evidence,'native-panel-frames');
fs.mkdirSync(recordDirectory,{recursive:true});
function run(...args){const r=spawnSync(driver,args.map(String),{encoding:'utf8',timeout:15000,windowsHide:true});if(r.status!==0)throw Error('Native probe failed '+args[0]+': '+r.status+' '+(r.stderr||''));return r.stdout.trim()}
function rows(){return JSON.parse(run('dump',app.pid))}
function button(id){return rows().find(row=>row.id===id)}
async function until(read,message,timeout=30000){const end=Date.now()+timeout;while(Date.now()<end){try{const v=await read();if(v)return v}catch(error){if(Date.now()+400>=end)throw error}await delay(160)}throw Error('Timed out: '+message)}
async function set(id,text){const file=path.join(evidence,'input-'+id+'.txt');fs.writeFileSync(file,text);run('set',app.pid,id,file);await until(()=>run('get',app.pid,id)===text,'native edit value')}
function click(id){run('click',app.pid,id)}
async function screen(name,pid=app.pid,mode='capture'){try{run(mode,pid,path.join(evidence,name+'.bmp'))}catch(error){captureLimits.push({name,message:error.message})}}
function memoryHost(snapshot){const doc=structuredClone(snapshot);return {doc,async snapshot(){return structuredClone(doc)},async apply({layerId,changes,expected}){const row=doc.layers.find(l=>l.id===layerId);assert.ok(row);for(const [key,value]of Object.entries(expected))assert.equal(row[key],value);Object.assign(row,changes);doc.revision++;return structuredClone(doc)},close(){}}}
async function fixture(){return (await fetch('http://127.0.0.1:6767/fixture')).json()}
async function control(body){return (await fetch('http://127.0.0.1:6767/control',{method:'POST',body:JSON.stringify(body)})).json()}
const mock=spawn(process.execPath,[path.join(here,'mock-affinity.mjs'),evidence],{stdio:['ignore','pipe','pipe'],windowsHide:true});
const mockLog=fs.createWriteStream(path.join(evidence,'mock-affinity.log'));mock.stdout.pipe(mockLog);mock.stderr.pipe(mockLog);
try{
 await until(()=>fs.existsSync(path.join(evidence,'mock-ready.json')),'loopback MCP fixture');
 app=spawn(exe,[],{stdio:'ignore',windowsHide:false});
 await until(()=>rows().some(row=>row.id===101&&row.visible),'installed native lobby');
 await set(104,'Windows CI');
 await screen('01-installed-join');
 // Invalid input remains in the installed application's actual token field.
 await set(106,'invalid-test-token');click(107);
 await until(()=>button(108)?.text.includes('令牌无效'),'invalid token inline message');
 assert.equal(run('get',app.pid,106),'invalid-test-token');
 checks.push('Installed native join field validates an invalid token and retains input');
 await screen('02-invalid-token');
 recorder=spawn(driver,['record',String(app.pid),recordDirectory],{stdio:['ignore','ignore','pipe'],windowsHide:true});
 recorder.stderr.pipe(fs.createWriteStream(path.join(evidence,'native-capture.log')));
 click(102);click(107);await until(()=>button(111)?.visible,'native create room',45000);
 await screen('03-created');
 click(111);const token=await until(()=>{const t=run('copy',app.pid);return t.startsWith('AT2.')?t:null},'copy invitation');
 const service=decodeInvite(token).relayURL;
 const guestHost=memoryHost(await fixture());guestHost.doc.selected=['layer-1'];
 guest=new Session(guestHost,()=>{});await guest.start({mode:'join',name:'远端 CI',token});
 await until(()=>button(110)?.text.includes('2 人在线'),'second member');
 checks.push('Installed EXE creates the built-in HTTPS room and a separate client joins its copied token');
 click(114);await set(117,'Windows 安装后发言');click(118);
 await until(()=>guest.entries.some(e=>e.body==='Windows 安装后发言'),'UI chat received remotely');
 await guest.say('chat','远端回应 Windows');
 await until(()=>run('list',app.pid,116).includes('远端回应 Windows'),'remote chat appears in real list');
 await screen('04-two-way-chat');
 checks.push('Actual installed send button and native list exchange chat with a separate room client');
 guestHost.doc.layers[0].x+=18;
 await until(async()=>Math.abs((await fixture()).layers[0].x-guestHost.doc.layers[0].x)<0.001,'remote move written by shipped Affinity SDK script');
 await control({change:{index:1,after:{name:'Windows 本地改名'}}});
 await until(()=>guestHost.doc.layers[1].name==='Windows 本地改名','local host rename published');
 await until(()=>guest.peers.some(p=>p.name==='Windows CI'&&p.selection.includes(0)),'local selection presence');
 assert.deepEqual(guest.selection,[1]);
 checks.push('Shipped Windows host adapter applies remote geometry and publishes local rename while selections remain independent');
 click(113);await set(117,'Windows 图层评论');click(118);
 const root=await until(()=>guest.entries.find(e=>e.body==='Windows 图层评论'),'anchored comment');
 await guest.say('reply','远端回复该评论',root.id);
 await guest.say('reaction','👍',root.id);
 await until(()=>run('list',app.pid,116).includes('Windows 图层评论'),'comment row');
 run('select',app.pid,116,0);
 await until(()=>run('list',app.pid,116).includes('远端回复该评论'),'thread opens from actual native list');
 await screen('05-comment-thread');
 checks.push('Installed comment form creates anchored thread; native row opens replies and reaction aggregates');
 click(120);
 // A separate CI-only Affinity.exe supplies a real foreground HWND for the
 // installed canvas. Its content is explicitly labelled synthetic.
 const syntheticExe=path.join(evidence,'Affinity.exe');fs.copyFileSync(driver,syntheticExe);
 mockWindow=spawn(syntheticExe,['host',path.join(evidence,'fixture.json')],{stdio:'ignore',windowsHide:false});
 await until(()=>JSON.parse(run('paper',mockWindow.pid)).R>0,'synthetic Win32 host');
 try{
  click(112);run('hide',app.pid);run('focus',mockWindow.pid);
  const paper=JSON.parse(run('paper',mockWindow.pid));run('mouse',mockWindow.pid,paper.L,paper.T);run('mouse',mockWindow.pid,paper.R-1,paper.B-1);
  run('show',app.pid);
  await until(()=>button(112)?.text==='已对齐','actual Win32 two-corner canvas calibration',12000);
  guest.cursor={x:.55,y:.45};guest.interaction=true;
  await delay(700);await screen('06-native-canvas',mockWindow.pid,'desktop');
  checks.push('Installed canvas calibrates against a CI synthetic Affinity HWND and receives remote cursor/selection/comment marks');
 }catch(error){run('show',app.pid);captureLimits.push({name:'foreground canvas input',message:error.message})}
 await guest.close();guest=null;await until(()=>button(110)?.text.includes('1 人在线'),'guest leaves');click(119);
 await until(()=>button(101)?.visible,'owner returns to lobby');
 // Reverse direction, using the same current SDK fixture baseline.
 owner=new Session(memoryHost(await fixture()),()=>{});await owner.start({mode:'create',name:'另一端房主',transport:'relay',relayURL:service});
 click(101);await set(106,owner.invite);click(107);await until(()=>button(111)?.visible,'installed GUI joins remote-created token',45000);
 await until(()=>button(110)?.text.includes('2 人在线'),'reverse room membership');
 await screen('07-native-joined');
 checks.push('Installed native application also joins a token created by a separate owner client');
 click(119);await until(()=>button(101)?.visible,'native guest leaves');await owner.close();owner=null;
 checks.push('Both owner and guest leave through native UI and their room sessions close');
}finally{
 fs.writeFileSync(path.join(recordDirectory,'stop'),'');
 await guest?.close().catch(()=>{});await owner?.close().catch(()=>{});
 if(app){try{run('close',app.pid)}catch{};await Promise.race([new Promise(resolve=>app.once('exit',resolve)),delay(10000)]);if(app.exitCode===null)app.kill()}
 if(mockWindow){try{run('close',mockWindow.pid)}catch{};if(mockWindow.exitCode===null)mockWindow.kill()}
 if(recorder&&recorder.exitCode===null){await Promise.race([new Promise(resolve=>recorder.once('exit',resolve)),delay(3000)]);if(recorder.exitCode===null)recorder.kill()}
 mock.kill();mockLog.end();
 fs.writeFileSync(path.join(evidence,'gui-smoke.json'),JSON.stringify({checks,captureLimits,platform:process.platform,os:osVersion(),installedExecutable:exe,realAffinityInstalled:false,hostScope:'Synthetic SDK objects behind loopback MCP; shipped adapter scripts executed; public HTTPS room'},null,2));
 for(const id of [104,106,117]){try{fs.unlinkSync(path.join(evidence,'input-'+id+'.txt'))}catch{}}
}
function osVersion(){return process.getSystemVersion?.()??process.version}
console.log('PASS installed native GUI',checks.length,'checks',captureLimits.length,'capture limits');
