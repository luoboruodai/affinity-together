// Opt-in interop check using the client modules and Node runtime from each installer.
// Both endpoints use disposable in-memory layers. No user document or clipboard is used.
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import { randomUUID } from "node:crypto";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { setTimeout as delay } from "node:timers/promises";

const platform = process.argv[2];
assert.equal(process.platform, platform);
const resources = process.env.TOGETHER_INSTALLED_RESOURCES;
assert.ok(resources && path.isAbsolute(resources), "Choose the installed application resources");
const moduleURL = name => pathToFileURL(path.join(resources, "core", name));
const { Session } = await import(moduleURL("client.mjs"));
const { isRoomCode } = await import(moduleURL("document-protocol.mjs"));
const relayURL = process.env.TOGETHER_TEST_PUBLIC_RELAY || (await readFile(path.join(resources,"room-service.txt"),"utf8")).trim();
const directory = await mkdtemp(path.join(os.tmpdir(),"together-interop-"));
const sessions = [];
function endpoint(name, selected) {
  const owner = name.endsWith("owner");
  const document = owner ? { marker:randomUUID(), documentId: name, spreadIndex: 0, title: "Interop fixture",
    bounds: { x: 0, y: 0, width: 320, height: 240 }, selected: [selected],
    layers: ["cover", "caption"].map((id, i) => ({ id, name: id, parentId: null, type: "ShapeNode",
      x: 20 + i * 120, y: 30, width: 90, height: 60, visible: true })) } : {};
  const host = { documentDirectory:async()=>directory,
    async exportDocument(file) { assert.ok(owner); await writeFile(file,JSON.stringify(document)); },
    async openDocument(file) {
      assert.equal(Object.keys(document).length,0);
      const shared = JSON.parse(await readFile(file,"utf8"));
      assert.match(shared.marker,/^[0-9a-f-]{36}$/);
      assert.equal(shared.documentId, name.startsWith("Mac") ? "Windows owner" : "Mac owner");
      Object.assign(document,shared,{documentId:name,selected:[selected]}); return name;
    }, snapshot: async () => structuredClone(document),
    async apply({ layerId, changes, expected }) {
      const layer = document.layers.find(row => row.id === layerId);
      for (const [key,value] of Object.entries(expected)) assert.equal(layer[key], value);
      Object.assign(layer, changes);
      return this.snapshot();
    }, close() {} };
  const session = new Session(host, () => {});
  sessions.push(session);
  return { session, document };
}
async function waitFor(label, test, seconds = 75) {
  const until = Date.now() + seconds * 1000;
  while (Date.now() < until) {
    const value = test();
    if (value) return value;
    await delay(150);
  }
  throw Error("Timed out waiting for " + label);
}
const message = (room, body) => room.entries.find(e => e.body === body);
const coords = { x: 0.23, y: 0.38 };
try {
  if (platform === "darwin") {
    const {session: room, document} = endpoint("Mac owner", "cover");
    await room.start({ mode: "create", name: "Mac owner", transport: "relay", relayURL });
    assert.ok(isRoomCode(room.invite));
    await writeFile(process.env.TOGETHER_TEST_INVITE_FILE, room.invite, { flag: "wx", mode: 0o600 });
    console.log("Mac created a disposable public room");
    const comment = await waitFor("native Windows guest", () => message(room, "Windows reviewed the cover"), 1200);
    await waitFor("Windows cursor and selection", () => room.peers.some(p => p.name === "Windows guest" &&
      p.cursor?.x === coords.x && p.selection?.includes(1)));
    await room.say("reply", "Mac confirmed the review", comment.id);
    await waitFor("Windows layer movement", () => document.layers[1].x === 154);
    assert.deepEqual(document.selected, ["cover"]);
    const invitation = await waitFor("return invitation", () => room.entries.find(e => e.kind === "chat" && isRoomCode(e.body)));
    const {session: guest} = endpoint("Mac guest", "cover");
    await guest.start({ mode: "join", name: "Mac guest", token: invitation.body, relayURL });
    await guest.say("chat", "Mac joined the Windows room");
    await waitFor("Windows reply", () => message(guest, "Windows received the Mac message"));
    await guest.say("chat", "Mac acknowledged the reply");
    await waitFor("Windows completion", () => message(room, "Two directions verified"));
    console.log("PASS Mac received Windows comment, cursor, independent selection and edit; joined Windows-owned room and exchanged acknowledgements");
  } else {
    assert.equal(platform, "win32");
    const {session: guest, document} = endpoint("Windows guest", "caption");
    const token = process.env.TOGETHER_INTEROP_INVITE;
    assert.ok(token, "Missing private interop invitation");
    await guest.start({ mode: "join", name: "Windows guest", token, relayURL });
    guest.cursor = coords;
    await guest.say("comment", "Windows reviewed the cover", undefined, coords);
    await waitFor("Mac reply", () => message(guest, "Mac confirmed the review"));
    document.layers[1].x = 154;
    const {session: owner} = endpoint("Windows owner", "caption");
    await owner.start({ mode: "create", name: "Windows owner", transport: "relay", relayURL });
    // The first private test room carries the return invite, never the public Actions log.
    await guest.say("chat", owner.invite);
    await waitFor("Mac guest", () => message(owner, "Mac joined the Windows room"));
    await owner.say("chat", "Windows received the Mac message");
    await waitFor("Mac acknowledgement", () => message(owner, "Mac acknowledged the reply"));
    await guest.say("chat", "Two directions verified");
    console.log("PASS installed Windows client joined the Mac-owned room, synchronized selection and edit, and accepted the Mac client into a Windows-owned room");
  }
} finally {
  for (const session of sessions.reverse()) await session.close().catch(() => {});
  await rm(directory,{recursive:true,force:true});
}
