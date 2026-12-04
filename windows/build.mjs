// Package the Win32 panel with the same Node host adapter used by the Mac bundle.
import { readFile, mkdir, copyFile, cp, access, writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { execFileSync } from "node:child_process";

const project = fileURLToPath(new URL("../", import.meta.url));
const profile = process.argv[2] ?? "entry";
if (!["full","entry"].includes(profile)) throw Error("Expected full or entry");
const runtime = process.env.TOGETHER_WINDOWS_NODE_DIST;
if (!runtime) throw Error("Set TOGETHER_WINDOWS_NODE_DIST to the extracted official x64 Windows Node distribution");
await access(path.join(runtime,"node.exe"));
const plist = await readFile(path.join(project,"native/Info.plist"),"utf8");
const service = plist.match(/<key>TogetherRoomService<\/key>\s*<string>([^<]+)<\/string>/)?.[1];
if (!service || new URL(service).protocol !== "https:") throw Error("Expected a secure release room service");
const version=JSON.parse(await readFile(path.join(project,"package.json"),"utf8")).version;
const dest=path.join(project,"build",profile==="entry"?"Together Windows Entry":"Together Windows");
const resources=path.join(dest,"resources");
await mkdir(path.join(dest,"runtime"),{recursive:true});await mkdir(resources,{recursive:true});
execFileSync("go",["build","-trimpath","-ldflags","-H windowsgui -s -w -X main.roomOrigin="+service+" -X main.waitProfile="+profile+" -X main.appVersion="+version,"-o",path.join(dest,"Together.exe"),"."],{cwd:path.join(project,"windows"),env:{...process.env,CGO_ENABLED:"0",GO111MODULE:"off",GOOS:"windows",GOARCH:"amd64"},stdio:"inherit"});
for(const dir of ["core","host"]) await cp(path.join(project,dir),path.join(resources,dir),{recursive:true});
await copyFile(path.join(project,"package.json"),path.join(resources,"package.json"));
await writeFile(path.join(resources,"room-service.txt"),service+"\n");
for(const file of ["node.exe","LICENSE"]) await copyFile(path.join(runtime,file),path.join(dest,"runtime",file));
await copyFile(path.join(project,"examples","会合.svg"),path.join(dest,"会合.svg"));
await copyFile(path.join(project,"windows","使用说明.md"),path.join(dest,"使用说明.md"));
await copyFile(path.join(project,"relay","README.md"),path.join(dest,"房间服务.md"));
console.log(dest);
