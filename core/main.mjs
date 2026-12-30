import { createInterface } from "node:readline";
import { Session } from "./client.mjs";
import { createHost } from "../host/index.mjs";
const send = (value) => process.stdout.write(JSON.stringify(value) + "\n");
let session = null, pendingStart = null;
async function command(msg) {
  if (msg.op === "start") {
    if (msg.intent?.cancelled) return;
    if (session) throw Error("请先离开当前房间");
    if (!msg.name?.trim()) throw Error("请填写昵称");
    session = new Session(createHost(), send);
    try {
      await session.start({
        ...msg,
        address: process.env.TOGETHER_ORIGIN,
        port: Number(process.env.TOGETHER_PORT) || 0,
        relayURL: msg.relayURL?.trim() || process.env.TOGETHER_RELAY_URL,
      });
    } catch (e) {
      await session.close({ silent: true });
      session = null;
      if (e.code === "HOST_UNAVAILABLE")
        throw Error(
          "无法连接本机 Affinity。请打开 Affinity，在设置中启用本机 MCP 和脚本执行，然后重试。",
        );
      throw e;
    } finally { if (pendingStart === msg.intent) pendingStart = null; }
  } else if (msg.op === "say") {
    if (!session) throw Error("请先加入房间");
    await session.say(msg.kind, msg.text, msg.target, msg.at, msg.requestId);
    if (typeof msg.requestId === "string") send({ type: "sent", requestId: msg.requestId });
  } else if (msg.op === "resume" && session) {
    await session.resume();
  } else if (msg.op === "leave" && session) {
    await session.close();
    session = null;
    send({ type: "left" });
  }
}
const lines = createInterface({ input: process.stdin, crlfDelay: Infinity });
let queue = Promise.resolve();
lines.on("line", (line) => {
  let msg;
  try {
    msg = JSON.parse(line);
  } catch {
    return;
  }
  if (msg.op === "cancel") {
    if (pendingStart && !pendingStart.cancelled) {
      pendingStart.cancelled = true;
      session?.cancel();
      send({ type: "cancelled", operation: "start" });
    }
    return;
  }
  if (msg.op === "start") {
    msg.intent = { cancelled: false };
    pendingStart = msg.intent;
  }
  if (msg.op === "interaction") {
    if (session && typeof msg.active === "boolean") session.interaction = msg.active;
    return;
  }
  if (msg.op === "cursor") {
    if (session) {
      session.cursor = msg.at;
      if (msg.at) session.lastPoint = msg.at;
      if (msg.reset) session.lastPoint = null;
    }
    return;
  }
  if (msg.op === "viewReporting") {
    if (session) session.setViewReporting(msg.enabled === true);
    return;
  }
  if (msg.op === "view") {
    if (session) session.setLocalView(msg.view && typeof msg.view === "object" ? msg.view : null);
    return;
  }
  queue = queue
    .then(() => command(msg))
    .catch((e) => {
      if (e.code !== "CANCELLED") send({ type: "error", message: e.message, operation: msg.op, field: e.field, code: e.code,
        ...(typeof msg.requestId === "string" ? { requestId: msg.requestId } : {}) });
    });
});
// Keep stray async errors from killing the helper process (which looked like a crash).
process.on("unhandledRejection", (reason) => {
  send({ type: "error", code: "ASYNC_RECOVERED", message: String(reason?.message || reason || "后台任务异常，已继续运行") });
});
process.on("uncaughtException", (error) => {
  send({ type: "error", code: "RUNTIME_RECOVERED", message: String(error?.message || error || "运行异常，已继续运行") });
});
lines.on("close", async () => {
  try {
    await queue;
    await session?.close({ silent: true });
  } catch {} finally {
    process.exit(0);
  }
});
send({ type: "ready", relayURL: process.env.TOGETHER_RELAY_URL || "" });
