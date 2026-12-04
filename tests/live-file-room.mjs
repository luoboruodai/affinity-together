// Opt-in. Uses two disposable documents in real Affinity and the configured HTTPS room.
import assert from "node:assert/strict";
import { readFile, rm } from "node:fs/promises";
import path from "node:path";
import { pathToFileURL } from "node:url";
const root = process.env.TOGETHER_INSTALLED_RESOURCES;
if (!root || !path.isAbsolute(root)) throw Error("Specify an installed application Resources directory");
const load = name => import(pathToFileURL(path.join(root,name)));
const { default:mcp } = await load("host/affinity-mcp.cjs");
const { createHost } = await load("host/index.mjs");
const { Session } = await load("core/client.mjs");
const { isRoomCode } = await load("core/document-protocol.mjs");
const service = process.env.TOGETHER_TEST_PUBLIC_RELAY;
const control = new mcp.AffinityMCP(), ids=[];
let downloaded;
const run = async script => JSON.parse(mcp.toolText(await control.callTool("execute_script",{script})).trim());
const host = createHost(), guest = createHost();
const ownerRoom = new Session(host,()=>{}), guestRoom = new Session(guest,()=>{});
for (const room of [ownerRoom,guestRoom]) { room.schedulePresence=()=>{}; room.scheduleHost=()=>{}; }
try {
  await control.connect();
  await control.callTool("read_sdk_documentation_topic",{filename:"preamble"});
  const id = await run(`const {Document,NewDocumentOptions}=require('/document.js');const opt=NewDocumentOptions.createDefault();opt.isMultiPage=true;opt.isFacing=false;opt.createMaster=false;opt.pageCount=2;const d=Document.create(opt);const spreads=d.spreads.toArray();if(spreads.length!==2){d.close();throw Error('Two-spread QA setup failed')}const {DocumentCommand}=require('/commands.js');d.executeCommand(DocumentCommand.createSetCurrentSpread(spreads[1]),false);const {ShapeNodeDefinition}=require('/nodes.js');const {ShapeRectangle}=require('/shapes.js');const {Colour}=require('/colours.js');const shape=ShapeNodeDefinition.create(ShapeRectangle.create(),{x:20,y:24,width:100,height:80},Colour.createRGBA8({r:40,g:116,b:157,alpha:255}));shape.userDescription="Unsaved cover";d.addNode(shape,null,undefined,false);console.log(JSON.stringify(String(d.sessionUuid)));`);
  ids.push(id);
  await ownerRoom.start({mode:"create",name:"Mac owner",transport:"relay",relayURL:service});
  assert.ok(isRoomCode(ownerRoom.invite));
  const snap = await host.snapshot({preview:false});
  await host.apply({documentId:id,layerId:snap.layers[0].id,changes:{name:"Changed after upload"},expected:{name:"Unsaved cover"}});
  await ownerRoom.step();
  await guestRoom.start({mode:"join",name:"Mac guest",token:ownerRoom.invite,relayURL:service});
  assert.notEqual(guestRoom.doc,id);
  ids.push(guestRoom.doc);
  const result=await run(`const {Document}=require('/document.js');const d=Document.current;const owner=Document.all.find(v=>String(v.sessionUuid)===${JSON.stringify(id)});console.log(JSON.stringify({path:d.path,editable:!d.isReadOnly,ownerPath:owner.path,ownerNeedsSaving:owner.needsSaving}));`);
  assert.equal(result.ownerPath,""); assert.equal(result.ownerNeedsSaving,true);
  assert.equal(result.editable,true);
  downloaded=result.path;
  assert.equal((await readFile(downloaded)).subarray(0,4).toString("hex"),"00ff4b41");
  assert.equal(guestRoom.spread,1);
  assert.equal(guestRoom.local.layers[0].name,"Unsaved cover");
  await guestRoom.step();
  assert.equal((await guest.snapshot({preview:false})).layers[0].name,"Changed after upload");
  await guestRoom.say("chat","Received the room document");
  ownerRoom.accept(await ownerRoom.request({op:"sync"}));
  assert.ok(ownerRoom.entries.some(e=>e.body==="Received the room document"));
  console.log("PASS installed Mac exported the unsaved native document without rebinding the original. A second Mac session downloaded, verified and opened the host’s second spread in a fresh editable document, caught up a rename and sent chat.");
} finally {
  for (const r of [guestRoom,ownerRoom]) await r.close().catch(()=>{});
  for (const id of ids.reverse()) await run(`const {Document}=require('/document.js');const d=Document.all.find(v=>String(v.sessionUuid)===${JSON.stringify(id)});if(d)d.close();console.log("true");`).catch(()=>{});
  if (downloaded && path.basename(path.dirname(path.dirname(downloaded)))==="Affinity Together" && path.basename(path.dirname(downloaded)).startsWith("Room-"))
    await rm(path.dirname(downloaded),{recursive:true,force:true});
  control.close();
}
