// Opt-in real-host test: node tests/live-two-documents.mjs
// Creates, changes and closes only the documents made by this test. No UI automation.
import assert from "node:assert/strict";
import { rm } from "node:fs/promises";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { createHost } from "../host/index.mjs";
import { scriptFor } from "../host/script.mjs";
import mcp from "../host/affinity-mcp.cjs";
import { Session } from "../core/client.mjs";

const control = new mcp.AffinityMCP();
const publicRelay = process.env.TOGETHER_TEST_PUBLIC_RELAY;
const ids = [];
let guestFile;
const checks = [];
const statesA = [], statesB = [];
const productionA = createHost(), productionB = createHost();
const a = new Session(productionA, event => { if (event.type === "state") statesA.push(event); });
const b = new Session(productionB, event => { if (event.type === "state") statesB.push(event); });
for (const client of [a, b]) {
  // Deterministic stepping of the actual Session/HTTP room path, without timers.
  client.schedulePresence = () => {};
  client.scheduleHost = () => {};
}
function noActiveCompanionRoom() {
  const processes = execFileSync("ps", ["-axo", "pid=,command="], { encoding: "utf8" });
  const helpers = processes.split("\n").filter(line =>
    line.includes(".app/Contents/") && line.includes("/core/main.mjs"));
  for (const line of helpers) {
    const pid = line.trim().split(/\s+/)[0];
    let connections = "";
    try { connections = execFileSync("lsof", ["-nP", "-a", "-p", pid, "-iTCP"], { encoding: "utf8" }); }
    catch (error) { if (error.status !== 1) throw error; }
    assert.equal(connections.trim(), "", "Together has an active TCP room/connection; leave it before live QA");
  }
}
async function text(script) {
  return mcp.toolText(await control.callTool("execute_script", { script }));
}
async function run(script) { return JSON.parse((await text(script)).trim()); }
function fixtureLookup(id) {
  assert.ok(ids.includes(id), "Only a UUID created by this test can be addressed");
  return `const {Document}=require('/document.js');const doc=Document.all.find(d=>String(d.sessionUuid)===${JSON.stringify(id)});if(!doc)throw Error('Test document closed');`;
}
async function fixture(selectedIndex) {
  noActiveCompanionRoom();
  const { id } = await run(`const {Document,NewDocumentOptions}=require('/document.js');const opt=NewDocumentOptions.createDefault();opt.width=320;opt.height=240;opt.dpi=72;const d=Document.create(opt);console.log(JSON.stringify({id:String(d.sessionUuid)}));`);
  ids.push(id);
  await run(`${fixtureLookup(id)}const {ShapeNodeDefinition}=require('/nodes.js');const {ShapeRectangle}=require('/shapes.js');const {Colour}=require('/colours.js');const {Selection}=require('/selections.js');for(let i=0;i<2;i++){const shape=ShapeNodeDefinition.create(ShapeRectangle.create(),{x:24+i*150,y:31+i*100,width:100-i*20,height:80-i*20},Colour.createRGBA8({r:48+i*50,g:119,b:107,alpha:255}));shape.userDescription='Test leaf '+i;doc.addNode(shape,null,undefined,false);}doc.selection=Selection.create(doc,[doc.currentSpread.children.toArray()[${selectedIndex}]]);console.log(JSON.stringify({created:true}));`);
  return id;
}
async function closeFixture(id) {
  assert.ok(ids.includes(id));
  const { closed } = await run(`${fixtureLookup(id)}doc.close();console.log(JSON.stringify({closed:!Document.all.some(d=>String(d.sessionUuid)===${JSON.stringify(id)})}));`);
  assert.ok(closed, "Test document did not close");
  ids.splice(ids.indexOf(id), 1);
}
async function select(id, indices) {
  assert.ok(indices.every(i => Number.isInteger(i) && i >= 0 && i < 2));
  return run(`${fixtureLookup(id)}const {Selection}=require('/selections.js');const nodes=doc.currentSpread.children.toArray();doc.selection=Selection.create(doc,${JSON.stringify(indices)}.map(i=>nodes[i]));console.log(JSON.stringify({selected:doc.selection.items.toArray().map(item=>nodes.findIndex(n=>n.isSameNode(item.node)))}));`);
}
async function nativeSelection(id) {
  return (await run(`${fixtureLookup(id)}const nodes=doc.currentSpread.children.toArray();console.log(JSON.stringify({selected:doc.selection.items.toArray().map(item=>nodes.findIndex(n=>n.isSameNode(item.node)))}));`)).selected;
}
async function activeIs(id) {
  const result = await run(`const {Document}=require('/document.js');console.log(JSON.stringify({same:String(Document.current?.sessionUuid)===${JSON.stringify(id)}}));`);
  assert.equal(result.same, true, "The active document changed during addressed testing");
}
async function localEdit(host, id, index, changes) {
  const snap = await host.snapshot({ preview: false });
  assert.equal(snap.documentId, id);
  const layer = snap.layers[index];
  return host.apply({ documentId: id, layerId: layer.id, changes,
    expected: Object.fromEntries(Object.keys(changes).map(k => [k, layer[k]])) });
}
async function sync(client) {
  client.accept(await client.request({ op: "sync", cursor: client.cursor, selection: client.selection }));
  client.publish();
}
function peerView(states, id) {
  const result = states.at(-1)?.peers.find(peer => peer.id === id);
  assert.ok(result, "Peer was absent from emitted native-view state");
  return result;
}
function expectedBox(client, index) {
  const layer = client.local.layers[index], bounds = client.local.bounds;
  return { x: (layer.x - bounds.x) / bounds.width, y: (layer.y - bounds.y) / bounds.height,
    w: layer.width / bounds.width, h: layer.height / bounds.height };
}
// Test-only addressing shim. It reuses the complete production scriptFor capture,
// guard, command and readback logic, changing only its Document.current lookup.
// It is not a claim that production createHost supports background targeting.
function addressedHost(id, foregroundId) {
  assert.ok(ids.includes(id));
  let raw;
  const idOf = key => id + ":" + key;
  const present = value => {
    raw = value;
    const { guard, selected, ...metadata } = value;
    return { ...metadata, layers: value.layers.map(({ key, parentKey, ...layer }) => ({
      ...layer, id: idOf(key), parentId: parentKey === null ? null : idOf(parentKey)
    })), selected: selected.map(idOf) };
  };
  async function execute(request) {
    await activeIs(foregroundId);
    const generated = scriptFor(request);
    const lookup = "const doc = Document.current;";
    assert.equal(generated.split(lookup).length, 2, "Production document lookup changed; review this test shim");
    const source = generated.replace(lookup,
      `const doc = Document.all.find(d=>String(d.sessionUuid)===${JSON.stringify(id)});`);
    const result = (await text(source)).split(/\r?\n/).find(line => line.startsWith("AFFINITY_TOGETHER_RESULT "));
    assert.ok(result, "Production script did not return structured output");
    const response = JSON.parse(result.slice("AFFINITY_TOGETHER_RESULT ".length));
    assert.equal(response.ok, true, response.error);
    assert.equal(response.value.documentId, id);
    await activeIs(foregroundId);
    return response.value;
  }
  return {
    async snapshot() { return present(await execute({ action: "snapshot" })); },
    async apply({ documentId, layerId, changes, expected }) {
      assert.equal(documentId, id);
      const layer = raw?.layers.find(layer => idOf(layer.key) === layerId);
      assert.ok(layer, "Test addressed layer was not bound");
      return present(await execute({ action: "apply", documentId, key: layer.key,
        changes, expected, guard: raw.guard }));
    },
    close() {}
  };
}

try {
  noActiveCompanionRoom();
  await control.connect();
  await control.callTool("read_sdk_documentation_topic", { filename: "preamble" });
  const initial = await run(`const {Document}=require('/document.js');const {Application}=require('/application.js');console.log(JSON.stringify({existing:Document.all.map(d=>String(d.sessionUuid)),version:Application.shortVersion}));`);

  assert.match(initial.version, /^3\.3\.1\./);

  const first = await fixture(0);
  await a.start({ mode: "create", name: "QA A", ...(publicRelay ? {transport: "relay", relayURL: publicRelay} : {address: "http://127.0.0.1"}) });
  assert.equal(a.doc, first);
  assert.deepEqual(a.selection, [0]);
  await sync(a);
  const firstX = a.local.layers[0].x + 12.25;
  await localEdit(productionA, first, 0, { x: firstX, name: "Shared title" });
  await a.step(); await sync(a);
  checks.push("production A native selection, rename and fractional move published");

  let second;
  if (publicRelay) {
    const open = productionB.openDocument.bind(productionB);
    productionB.openDocument = async (file, spread) => {
      const desktop = await productionB.documentDirectory();
      assert.equal(path.dirname(path.dirname(file)), path.join(desktop, "Affinity Together"));
      assert.match(path.basename(path.dirname(file)), /^Room-/);
      const id = await open(file, spread);
      assert.ok(id && id !== first && !initial.existing.includes(id));
      ids.push(id);
      guestFile = file;
      return id;
    };
    await b.start({ mode: "join", name: "QA B", token: a.invite, relayURL: publicRelay });
    second = b.doc;
    assert.ok(ids.includes(second));
    await select(second, [1]);
  } else {
    second = await fixture(1);
    const token = "AT1." + Buffer.from(JSON.stringify(a.relay.local)).toString("base64url");
    await b.start({ mode: "join", name: "QA B", token });
    assert.equal(b.doc, second);
  }
  assert.notEqual(first, second);
  // Production keeps sending presence during the file download. Refresh the
  // manually stepped owner before checking the guest's view of the room.
  await b.step(); await sync(a); await sync(b); await sync(a);
  const copied = await productionB.snapshot({ preview: false });
  assert.equal(copied.layers[0].name, "Shared title");
  assert.equal(copied.layers[0].x, firstX);
  assert.deepEqual(b.selection, [1]);
  assert.deepEqual(await nativeSelection(first), [0]);
  assert.deepEqual(await nativeSelection(second), [1]);
  checks.push("production A→B writeback preserves distinct native selections");

  const colorA = peerView(statesB, a.id).color, colorB = peerView(statesA, b.id).color;
  assert.match(colorA, /^#[0-9A-Fa-f]{6}$/); assert.match(colorB, /^#[0-9A-Fa-f]{6}$/);
  assert.notEqual(colorA, colorB);
  assert.deepEqual(peerView(statesB, a.id).boxes, [expectedBox(b, 0)]);
  assert.deepEqual(peerView(statesA, b.id).boxes, [expectedBox(a, 1)]);
  checks.push("both emitted peer views carry correct distinct colors and normalized selection boxes");

  // A is inactive while B remains the native foreground document. All subsequent
  // A SDK operations address only the exact UUID created above.
  a.host = addressedHost(first, second);
  const oldBox = structuredClone(peerView(statesB, a.id).boxes[0]);
  await localEdit(a.host, first, 0, { x: firstX + 8.125, y: a.local.layers[0].y + 6.5 });
  await a.step(); await sync(a); await sync(b); await b.step(); b.publish();
  assert.deepEqual(peerView(statesB, a.id).boxes, [expectedBox(b, 0)]);
  assert.notDeepEqual(peerView(statesB, a.id).boxes[0], oldBox);
  assert.equal(peerView(statesB, a.id).color, colorA);
  assert.deepEqual(await nativeSelection(first), [0]);
  assert.deepEqual(await nativeSelection(second), [1]);
  checks.push("addressed inactive-A move updates real B geometry and peer box without switching current document");

  await select(first, []); await a.step(); await sync(a); await sync(b); b.publish();
  assert.deepEqual(peerView(statesB, a.id).boxes, []);
  assert.deepEqual(peerView(statesB, a.id).selection, []);
  assert.deepEqual(await nativeSelection(second), [1]);
  checks.push("A deselection removes peer box while B native selection remains independent");

  await select(first, [0]); await a.step(); await sync(a);
  await select(second, []); await b.step(); await sync(b); await sync(a);
  assert.deepEqual(peerView(statesA, b.id).boxes, []);
  assert.deepEqual(await nativeSelection(first), [0]);
  checks.push("B deselection removes peer box while A native selection remains independent");

  await a.say("comment", "Please review this test layer");
  const comment = a.feed.at(-1);
  assert.equal(comment.index, 0); assert.equal(comment.color, colorA);
  await sync(b); await b.say("reaction", "👍", comment.id); await b.say("chat", "Test discussion received");
  await sync(a);
  assert.equal(a.feed.at(-2).target, comment.id); assert.equal(a.feed.at(-2).color, colorB);
  assert.equal(a.feed.at(-1).kind, "chat"); assert.equal(a.feed.at(-1).body, "Test discussion received");
  assert.ok(statesA.at(-1).marks.some(mark => mark.text === "👍" && mark.color === colorB));
  assert.deepEqual(await nativeSelection(first), [0]); assert.deepEqual(await nativeSelection(second), []);
  checks.push("same-room layer comment, targeted emoji and discussion preserve local selections");

  await localEdit(productionB, second, 0, { visible: false }); await b.step(); await sync(b);
  await activeIs(second);
  await b.close(); await closeFixture(second);
  a.host = productionA;
  await sync(a); await a.step();
  const back = await productionA.snapshot({ preview: false });
  assert.equal(back.documentId, first); assert.equal(back.layers[0].visible, false);
  assert.deepEqual(a.selection, [0]);
  checks.push("production B→A visibility writeback after closing only test B");
  console.log(JSON.stringify({ result: "PASS", affinityVersion: initial.version, checks,
    scope: { realDocuments: 2, realSDK: true, productionHostBothDirections: true,
      inactiveDocumentAddressing: "test-only lookup shim around production scriptFor",
      network: publicRelay ? "one Mac, two real Session clients over public HTTPS" : "two real Session clients and HTTP room on one Mac over loopback",
      coordinates: "native spread points → emitted normalized peer boxes",
      physicalMouseDrag: false, twoPhysicalComputers: false, nativeOverlayPixelsInspected: false } }, null, 2));
} finally {
  await b.close(); await a.close();
  productionA.close(); productionB.close();
  const errors = [];
  for (const id of [...ids].reverse()) {
    try { await closeFixture(id); } catch (error) { errors.push(error); }
  }
  control.close();
  if (errors.length) throw new AggregateError(errors, "Failed to close an exact test document");
  if (guestFile) await rm(path.dirname(guestFile), { recursive: true, force: true });
}
