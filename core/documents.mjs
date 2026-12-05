import { createHash } from "node:crypto";
import { createReadStream, createWriteStream } from "node:fs";
import { mkdir, mkdtemp, rm, stat } from "node:fs/promises";
import path from "node:path";
import os from "node:os";
import { Readable, Transform } from "node:stream";
import { pipeline } from "node:stream/promises";
import { documentInfo, maxDocumentBytes } from "./document-protocol.mjs";

function filename(title) {
  let name = String(title || "Together").normalize("NFC").replace(/\.[a-z0-9]{1,12}$/i,"")
    .replace(/[\\/:*?"<>|\x00-\x1f\x7f]/g,"_").replace(/^[. ]+|[. ]+$/g,"").slice(0,90);
  if (!name || /^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(\.|$)/i.test(name)) name = "Together-" + name;
  return name + ".afpackage";
}
async function localCopy(host,title,prefix) {
  const desktop = host.documentDirectory ? await host.documentDirectory() : os.tmpdir();
  if (typeof desktop !== "string" || !path.isAbsolute(desktop)) throw Error("无法定位 Affinity 的协作文档目录");
  const base = path.join(desktop,"Affinity Together");
  await mkdir(base,{recursive:true,mode:0o700});
  const dir = await mkdtemp(path.join(base,prefix));
  return {dir,file:path.join(dir,filename(title)), remove:() => rm(dir,{recursive:true,force:true})};
}
export async function exportCopy(host,snap,signal) {
  const copy = await localCopy(host,snap.title,"Share-");
  try {
    signal.throwIfAborted();
    await host.exportDocument(copy.file,snap.documentId);
    signal.throwIfAborted();
    const {size} = await stat(copy.file);
    if (!size || size>maxDocumentBytes) throw Error("协作文档须在 64 MiB 以内");
    const hash = createHash("sha256");
    for await (const block of createReadStream(copy.file,{signal})) hash.update(block);
    return {...copy,document:documentInfo({size,spread:snap.spreadIndex,sha256:hash.digest("hex"),name:path.basename(copy.file)})};
  } catch(error) {
    await copy.remove();
    if (/PERMISSION_DENIED|NOT_ALLOWED/.test(error.message)) throw Error("请在 Affinity 设置中允许脚本访问桌面文件，然后重试");
    throw error;
  }
}
async function transfer(endpoint,options,signal) {
  const response = await fetch(endpoint.origin+"/document",{...options,redirect:"error",
    signal:AbortSignal.any([signal,AbortSignal.timeout(180000)])});
  if (!response.ok) throw Error("房间文档传输失败，请检查网络或让房主重新建房");
  return response;
}
function makeMeter(total, onProgress) {
  let sent = 0, lastAt = 0;
  const startedAt = Date.now();
  return new Transform({
    transform(chunk, encoding, done) {
      sent += chunk.length;
      if (onProgress) {
        const now = Date.now();
        if (sent >= total || now - lastAt >= 120) {
          lastAt = now;
          const elapsed = (now - startedAt) / 1000;
          const eta = elapsed >= 1 && sent > 0 && sent < total ? Math.max(1, Math.round(((total - sent) * elapsed) / sent)) : null;
          onProgress({ loaded: Math.min(sent, total), total, eta });
        }
      }
      done(null, chunk);
    }
  });
}
export async function uploadCopy(copy,endpoint,ownerKey,signal,onProgress) {
  const source = createReadStream(copy.file);
  const meter = onProgress ? makeMeter(copy.document.size, onProgress) : null;
  const body = meter ? source.pipe(meter) : source;
  try {
    await transfer(endpoint,{method:"PUT",duplex:"half",body,headers:{
      Authorization:"Bearer "+ownerKey,"Content-Type":"application/octet-stream","Content-Length":String(copy.document.size)
    }},signal);
  } finally {
    source.destroy();
    meter?.destroy();
  }
}
export async function receiveCopy(host,endpoint,raw,signal,onOpen,onProgress) {
  const info = documentInfo(raw), copy = await localCopy(host,info.name,"Room-");
  let opening = false;
  try {
    const res = await transfer(endpoint,{headers:{Authorization:"Bearer "+endpoint.key}},signal);
    if (!res.body) throw Error("房间文档为空");
    const hash = createHash("sha256");
    let received = 0, lastAt = 0;
    const startedAt = Date.now();
    const verify = new Transform({transform(chunk,encoding,done) {
      received += chunk.length;
      if (received>info.size) return done(Error("房间文档大小不符"));
      hash.update(chunk);
      if (onProgress) {
        const now = Date.now();
        if (received >= info.size || now - lastAt >= 120) {
          lastAt = now;
          const elapsed = (now - startedAt) / 1000;
          const eta = elapsed >= 1 && received > 0 && received < info.size ? Math.max(1, Math.round(((info.size - received) * elapsed) / received)) : null;
          onProgress({ loaded: received, total: info.size, eta });
        }
      }
      done(null,chunk);
    }});
    await pipeline(Readable.fromWeb(res.body),verify,createWriteStream(copy.file,{flags:"wx",mode:0o600}),{signal});
    if (received!==info.size || hash.digest("hex")!==info.sha256) throw Error("房间文档校验失败，请重新加入");
    signal.throwIfAborted();
    onOpen();
    opening = true;
    return await host.openDocument(copy.file,info.spread ?? 0);
  } catch(error) {
    // Once Affinity may have opened the file, preserve its on-disk backing.
    if (!opening) await copy.remove();
    throw error;
  }
}
