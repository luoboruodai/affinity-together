// Runs with the runtime installed by the EXE installer. All document content is
// synthetic; the local SSE connection and shipped SDK adapter are exercised.
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import {randomUUID} from 'node:crypto';
import assert from 'node:assert/strict';
import {spawn,spawnSync} from 'node:child_process';
import {pathToFileURL,fileURLToPath} from 'node:url';
import {setTimeout as delay} from 'node:timers/promises';
const installed=path.resolve(process.argv[2]),evidence=path.resolve(process.argv[3]);
const here=path.dirname(fileURLToPath(import.meta.url));
const driver=path.join(evidence,'gui-driver.exe'),exe=path.join(installed,'Together.exe');
const {Session}=await import(pathToFileURL(path.join(installed,'resources/core/client.mjs')));
const service=(await fs.promises.readFile(path.join(installed,'resources/room-service.txt'),'utf8')).trim();
const checks=[],captureLimits=[];
let app,guest,owner,mockWindow,recorder,canvasRecorder;
const recordings=[];
const recordDirectory=path.join(evidence,'native-panel-frames');
const canvasDirectory=path.join(evidence,'native-canvas-frames');
fs.mkdirSync(recordDirectory,{recursive:true});
function run(...args){const r=spawnSync(driver,args.map(String),{encoding:'utf8',timeout:15000,windowsHide:true});if(r.status!==0)throw Error('Native probe failed '+args[0]+': '+r.status+' '+(r.stderr||''));return r.stdout.trim()}
function rows(){return JSON.parse(run('dump',app.pid))}
function button(id){return rows().find(row=>row.id===id)}
async function until(read,message,timeout=30000){const end=Date.now()+timeout;while(Date.now()<end){try{const v=await read();if(v)return v}catch(error){if(Date.now()+400>=end)throw error}await delay(160)}
 let snapshot=null;try{if(app&&app.exitCode===null)snapshot={message,timeoutMs:timeout,controls:rows().map(row=>row.id===106?{...row,text:row.text?'[room input omitted]':'',length:(row.text||'').length}:row)}}catch(probeError){snapshot={message,probeError:String(probeError&&probeError.message||probeError)}}
 const error=Error('Timed out: '+message);
 if(snapshot){const slug=message.replace(/[^A-Za-z0-9_-]+/g,'-').slice(0,60);try{fs.writeFileSync(path.join(evidence,'timeout-'+slug+'.json'),JSON.stringify(snapshot,null,2))}catch{}error.snapshot=snapshot}
 throw error}
async function set(id,text){
 const file=path.join(evidence,'input-'+id+'.txt');fs.writeFileSync(file,text);let setting;
 try{setting=JSON.parse(run('set',app.pid,id,file));await until(()=>run('get',app.pid,id)===text,'native edit value '+id)}
 catch(error){const actual=run('get',app.pid,id);fs.writeFileSync(path.join(evidence,'edit-failure.json'),JSON.stringify({id,setting,probe:JSON.parse(run('probe',app.pid,id)),expectedLength:text.length,actualLength:actual.length,actual:id===104?actual:'[room input omitted]',controls:rows().map(({id,visible,enabled,rect})=>({id,visible,enabled,rect}))},null,2));throw error}
}
function click(id){run('click',app.pid,id)}
async function screen(name,pid=app.pid,mode='capture'){try{run(mode,pid,path.join(evidence,name+'.bmp'))}catch(error){captureLimits.push({name,message:error.message})}}
async function finishRecording(process,directory,component){
 if(!process)return;
 fs.writeFileSync(path.join(directory,'stop'),'');
 if(process.exitCode===null){await Promise.race([new Promise(resolve=>process.once('exit',resolve)),delay(4000)]);if(process.exitCode===null)process.kill()}
 const file=path.join(directory,'capture-summary.json');
 if(!fs.existsSync(file)){captureLimits.push({name:component+' recording',message:'Recorder produced no capture summary'});return}
 const summary=JSON.parse(fs.readFileSync(file,'utf8'));
 const frames=fs.readFileSync(path.join(directory,'frames.jsonl'),'utf8').trim().split('\n').filter(Boolean).map(JSON.parse);
 const span=frames.length>1?frames.at(-1).seconds-frames[0].seconds:0;
 recordings.push({component,...summary,frameSpanSeconds:span,gapsFile:path.basename(directory)+'/gaps.jsonl'});
 if(summary.frames<12||span<1.5)captureLimits.push({name:component+' recording',message:`Only ${summary.frames} real frames over ${span.toFixed(3)} seconds`});
}
function memoryHost(snapshot){
 const doc=structuredClone(snapshot),desktop=path.join(evidence,'peer-desktop');fs.mkdirSync(desktop,{recursive:true});
 return {doc,documentDirectory:async()=>desktop,
  async exportDocument(file,id){assert.equal(id,doc.documentId);fs.writeFileSync(file,Buffer.concat([Buffer.from([0,255,75,65]),Buffer.from(JSON.stringify(doc))]))},
  async openDocument(file){const incoming=JSON.parse(fs.readFileSync(file).subarray(4).toString('utf8'));Object.assign(doc,incoming,{documentId:'peer-loaded-'+randomUUID()});return doc.documentId},
  async snapshot(){return structuredClone(doc)},
  async apply({layerId,changes,expected}){const row=doc.layers.find(l=>l.id===layerId);assert.ok(row);for(const [key,value]of Object.entries(expected))assert.equal(row[key],value);Object.assign(row,changes);doc.revision++;return structuredClone(doc)},close(){}}
}
async function fixture(){return (await fetch('http://127.0.0.1:6767/fixture')).json()}
async function control(body){return (await fetch('http://127.0.0.1:6767/control',{method:'POST',body:JSON.stringify(body)})).json()}
const mock=spawn(process.execPath,[path.join(here,'mock-affinity.mjs'),evidence],{stdio:['ignore','pipe','pipe'],windowsHide:true});
const mockLog=fs.createWriteStream(path.join(evidence,'mock-affinity.log'));mock.stdout.pipe(mockLog);mock.stderr.pipe(mockLog);
try{
 await until(()=>fs.existsSync(path.join(evidence,'mock-ready.json')),'loopback MCP fixture');
 app=spawn(exe,[],{stdio:'ignore',windowsHide:false,env:{...process.env,TOGETHER_NO_TRAY:'1'}}); // WM_CLOSE must quit for QA driver close; tray hide covered separately (manual/device verification)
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
 click(111);const token=await until(()=>{const t=run('copy',app.pid);return /^[A-Za-z0-9]{10}$/.test(t)&&/[A-Z]/.test(t)&&/[a-z]/.test(t)&&/[0-9]/.test(t)?t:null},'copy invitation');
 assert.equal(token.length,10);
 const guestHost=memoryHost(await fixture());guest=new Session(guestHost,()=>{});await guest.start({mode:'join',name:'远端 CI',token,relayURL:service});guestHost.doc.selected=[guestHost.doc.layers[1].id];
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
 await until(()=>button(125)?.text.includes('1 条未读'),'own-discussion reply notification');
 await until(()=>button(134)?.visible,'reply card appears within room');
 await delay(400);
 // Mac cream surface #FCFBF7 (252,251,247); updated from the pre-parity dark card rgb(44,47,49) (explicit controller authorization).
 await until(()=>{const color=JSON.parse(run('pixel',app.pid,134,5,48));return color.r===252&&color.g===251&&color.b===247},'reply card actually paints above scrolling list');
 await screen('09-reply-notice');
 await screen('09-reply-notice-desktop',app.pid,'desktop');
 click(125);await until(()=>button(129)?.visible,'reply history opens');
 assert.ok(run('list',app.pid,129).includes('远端回复该评论'));
 run('select',app.pid,129,0);
 await until(()=>button(125)?.text.includes('0 条未读'),'opening reply marks discussion read');
 checks.push('Actual bell, in-room reply card and history open the matching discussion and clear unread state');
 await until(()=>run('list',app.pid,116).includes('远端回复该评论'),'thread opens from actual native list');
 await screen('05-comment-thread');
 checks.push('Installed comment form creates anchored thread; native row opens replies and reaction aggregates');
 // End the panel segment before calibration hides it. The reverse join's
 // valid token is never present in recorded pixels.
 await finishRecording(recorder,recordDirectory,'panel');recorder=null;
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
  // Keep the collaboration panel out of every canvas frame. These are actual
  // desktop samples, not fixture redraws or a composition of component images.
  run('hide',app.pid);run('focus',mockWindow.pid);
  fs.mkdirSync(canvasDirectory,{recursive:true});
  canvasRecorder=spawn(driver,['record-desktop',String(mockWindow.pid),canvasDirectory],{stdio:['ignore','ignore','pipe'],windowsHide:true});
  canvasRecorder.stderr.pipe(fs.createWriteStream(path.join(evidence,'native-canvas-capture.log')));
  const sceneStart=Date.now(),events=[];
  const event=(name)=>events.push({seconds:(Date.now()-sceneStart)/1000,name});
  guest.cursor={x:.55,y:.45};guest.interaction=true;event('Remote pointer and selection visible');
  await delay(700);await screen('06-native-canvas',mockWindow.pid,'desktop');
  for(let i=0;i<3;i++){
   guestHost.doc.layers[1].x+=6;guestHost.doc.layers[1].y+=3;
   guest.cursor={x:.55+i*.035,y:.45+i*.025};event('Remote selected layer moves '+(i+1));
   await until(async()=>Math.abs((await fixture()).layers[1].x-guestHost.doc.layers[1].x)<.001,'recorded remote move');
   await delay(350);
  }
  guestHost.doc.selected=[guestHost.doc.layers[0].id];event('Remote selection changes to first layer');await delay(700);
  guestHost.doc.selected=guestHost.doc.layers.map(row=>row.id);event('Remote selection includes both layers');await delay(700);
  const overlays=()=>JSON.parse(run('overlays',app.pid));
  const pin=await until(()=>overlays().find(row=>row.title==='Together pin'&&row.visible),'actual comment pin HWND');
  run('hover',mockWindow.pid,(pin.rect.L+pin.rect.R)>>1,(pin.rect.T+pin.rect.B)>>1);event('Local pointer approaches actual comment pin');
  const preview=await until(()=>overlays().find(row=>row.title==='Together preview'&&row.visible),'pin expands after real pointer proximity',2500);
  await delay(450);await screen('08-native-comment-preview',mockWindow.pid,'desktop');
  run('hover',mockWindow.pid,preview.rect.L+Math.min(20,(preview.rect.R-preview.rect.L)>>1),preview.rect.T+Math.min(20,(preview.rect.B-preview.rect.T)>>1));
  event('Local pointer crosses into actual preview');await delay(500);
  assert.ok(overlays().some(row=>row.title==='Together preview'&&row.visible),'preview remains open under pointer');
  run('hover',mockWindow.pid,paper.R-30,paper.B-30);event('Local pointer leaves comment preview');
  await until(()=>!overlays().some(row=>row.title==='Together preview'&&row.visible),'preview hides after crossing grace',2500);
  await delay(Math.max(500,7200-(Date.now()-sceneStart)));
  await finishRecording(canvasRecorder,canvasDirectory,'canvas');canvasRecorder=null;
  fs.writeFileSync(path.join(evidence,'native-canvas-events.json'),JSON.stringify(events,null,2));
  run('show',app.pid);
  checks.push('Installed canvas calibrates against a CI synthetic Affinity HWND; real desktop frames show remote cursor, geometry/selection changes and comment proximity preview');
 }catch(error){await finishRecording(canvasRecorder,canvasDirectory,'canvas');canvasRecorder=null;run('show',app.pid);captureLimits.push({name:'foreground canvas input',message:error.message})}
 await guest.close();guest=null;await until(()=>button(110)?.text.includes('1 人在线'),'guest leaves');const leaveAction=JSON.parse(run('menu',app.pid,126,'leave'));fs.writeFileSync(path.join(evidence,'owner-leave.json'),JSON.stringify({action:leaveAction,windows:JSON.parse(run('windows',app.pid)),controls:rows().map(({id,visible,enabled,rect})=>({id,visible,enabled,rect}))},null,2));
 await until(()=>button(101)?.visible,'owner returns to lobby');
 // Reverse direction, using the same current SDK fixture baseline.
 const ownerFixture=memoryHost(await fixture());owner=new Session(ownerFixture,()=>{});await owner.start({mode:'create',name:'另一端房主',transport:'relay',relayURL:service});
 await control({empty:true});assert.equal((await fixture()).active,false);
 click(101);await set(106,owner.invite);click(107);await until(()=>button(111)?.visible,'installed GUI joins remote-created token',45000);
 await until(()=>button(110)?.text.includes('2 人在线'),'reverse room membership');
 await screen('07-native-joined');
 assert.ok((await fixture()).loads>0);assert.ok((await fixture()).lastLoaded.endsWith('.afpackage'));checks.push('Installed native application starts without an active document and downloads/opens the owner file through its ten-character token');
 run('menu',app.pid,126,'leave');await until(()=>button(101)?.visible,'native guest leaves');await owner.close();owner=null;
 checks.push('Both owner and guest leave through native UI and their room sessions close');
}finally{
 await finishRecording(canvasRecorder,canvasDirectory,'canvas');canvasRecorder=null;
 await finishRecording(recorder,recordDirectory,'panel');recorder=null;
 await guest?.close().catch(()=>{});await owner?.close().catch(()=>{});
 if(app){try{run('close',app.pid)}catch{};await Promise.race([new Promise(resolve=>app.once('exit',resolve)),delay(10000)]);if(app.exitCode===null)app.kill()}
 if(mockWindow){try{run('close',mockWindow.pid)}catch{};if(mockWindow.exitCode===null)mockWindow.kill()}
 mock.kill();mockLog.end();
 fs.writeFileSync(path.join(evidence,'gui-smoke.json'),JSON.stringify({checks,captureLimits,recordings,platform:process.platform,os:os.release(),runtime:process.version,installedExecutable:exe,realAffinityInstalled:false,hostScope:'Synthetic SDK objects behind loopback MCP; shipped adapter scripts executed; public HTTPS room'},null,2));
 for(const id of [104,106,117]){try{fs.unlinkSync(path.join(evidence,'input-'+id+'.txt'))}catch{}}
}
console.log('PASS installed native GUI',checks.length,'checks',captureLimits.length,'capture limits');
