// CI-only loopback Affinity MCP fixture. This executes the shipped host script
// against synthetic SDK objects, and never opens a user's Affinity documents.
import http from 'node:http';
import fs from 'node:fs';
import vm from 'node:vm';
import path from 'node:path';
import {randomUUID} from 'node:crypto';

const directory=path.resolve(process.argv[2]);fs.mkdirSync(directory,{recursive:true});
let revision=0,selected=[0],active=true,loads=0,lastLoaded="";
const desktop=path.join(directory,"synthetic-desktop");fs.mkdirSync(desktop,{recursive:true});
const values=[{name:'封面',x:24,y:31,width:100,height:80,visible:true},{name:'图注',x:174,y:131,width:80,height:60,visible:true}];
const bounds={x:0,y:0,width:320,height:240};
let nodes;
function bindNodes(){nodes=values.map((v,index)=>({
 [Symbol.toStringTag]:'ShapeNode',children:{toArray:()=>[]},isEditable:true,isLocalEditable:true,
 get userDescription(){return v.name},get isVisible(){return v.visible},
 getSpreadBaseBox:()=>({...v}),isSameNode(other){return other===this},get selfSelection(){return this},index
}));}
bindNodes();
const spread={children:{toArray:()=>nodes},isSameNode:other=>other===spread,getSpreadExtents:()=>bounds};
const document={saveAsPackage(file){fs.writeFileSync(file,Buffer.concat([Buffer.from([0,255,75,65]),Buffer.from(JSON.stringify(snapshot()))]))},sessionUuid:'together-ci-synthetic-document',title:'Windows CI 合成文档',currentSpread:spread,spreads:{toArray:()=>[spread]},dpi:72,
 get selection(){return {items:{toArray:()=>selected.map(i=>({node:nodes[i]}))}}},history:{get position(){return revision}},
 setLayerDescription(name,node){values[node.index].name=name;revision++;save()},
 setVisible(visible,node){values[node.index].visible=visible;revision++;save()},
 applyTransform(offset,node){values[node.index].x+=offset.x;values[node.index].y+=offset.y;revision++;save()}
};
function snapshot(){return {active,loads,lastLoaded,documentId:document.sessionUuid,title:document.title,bounds,layers:values.map((v,i)=>({id:'layer-'+i,parentId:null,type:'ShapeNode',locked:false,...v,supportedChanges:['name','visible','x','y']})),selected:selected.map(i=>'layer-'+i),spreadIndex:0,revision}}
function save(){fs.writeFileSync(path.join(directory,'fixture.json'),JSON.stringify(snapshot()))}
save();
const channels=new Map();
const server=http.createServer(async(req,res)=>{
 try{
  if(req.method==='GET'&&req.url==='/sse'){
   const id=randomUUID();channels.set(id,res);res.writeHead(200,{'Content-Type':'text/event-stream','Cache-Control':'no-cache','Connection':'keep-alive'});res.write('event: endpoint\ndata: /messages/'+id+'\n\n');req.on('close',()=>channels.delete(id));return;
  }
  if(req.method==='GET'&&req.url==='/fixture'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify(snapshot()));return}
  if(req.method!=='POST'){res.writeHead(404);res.end();return}
  const chunks=[];for await(const chunk of req)chunks.push(chunk);const body=JSON.parse(Buffer.concat(chunks).toString());
  if(req.url==='/control'){
   if(Array.isArray(body.selected))selected=body.selected;
   if(body.change){Object.assign(values[body.change.index],body.change.after);revision++}
   if(body.empty===true)active=false;
   if(body.empty===false)active=true;
   save();res.setHeader('Content-Type','application/json');res.end(JSON.stringify(snapshot()));return;
  }
  if(!req.url?.startsWith('/messages/'))throw Error('Unknown fixture path');
  let result={};
  if(body.method==='initialize')result={protocolVersion:'2025-11-25',capabilities:{tools:{}},serverInfo:{name:'Together CI synthetic Affinity MCP',version:'1'}};
  if(body.method==='tools/list')result={tools:[{name:'execute_script'},{name:'read_sdk_documentation_topic'}]};
  if(body.method==='tools/call'){
   if(body.params.name==='read_sdk_documentation_topic')result={content:[{type:'text',text:'CI synthetic SDK preamble'}]};
   else if(body.params.name==='execute_script'){
    const lines=[];
    vm.runInNewContext(body.params.arguments.script,{require(name){if(name==='/document.js')return {PackageResourcesPolicy:{None:0},Document:{get current(){return active?document:null},load(file){
     const incoming=JSON.parse(fs.readFileSync(file).subarray(4).toString('utf8'));
     values.splice(0,values.length,...incoming.layers.map(({name,x,y,width,height,visible})=>({name,x,y,width,height,visible})));
     Object.assign(bounds,incoming.bounds);selected=(incoming.selected??[]).map(id=>incoming.layers.findIndex(row=>row.id===id)).filter(i=>i>=0);
     document.title=incoming.title;document.sessionUuid='together-ci-loaded-'+randomUUID();revision=0;active=true;loads++;lastLoaded=path.basename(file);bindNodes();save();return document;
    }}};
    if(name==='/application.js')return {Application:{userDesktopPath:desktop}};if(name==='/geometry.js')return {Transform:{createTranslate:(x,y)=>({x,y})}};throw Error('Unexpected SDK module')},console:{log:line=>lines.push(line)}},{timeout:2000});
    result={content:[{type:'text',text:lines.join('\n')}]};
   }else throw Error('Unexpected fixture tool');
  }
  res.setHeader('Content-Type','application/json');res.end(JSON.stringify({jsonrpc:'2.0',id:body.id,result}));
 }catch(error){res.writeHead(400,{'Content-Type':'application/json'});res.end(JSON.stringify({error:String(error.message)}))}
});
server.listen(process.env.TOGETHER_CI_MCP_PORT===undefined?6767:Number(process.env.TOGETHER_CI_MCP_PORT),'127.0.0.1',()=>fs.writeFileSync(path.join(directory,'mock-ready.json'),JSON.stringify({pid:process.pid,url:'http://127.0.0.1:'+server.address().port,scope:'Synthetic SDK model only; real Windows Affinity is not installed'})));
for(const sig of ['SIGTERM','SIGINT'])process.once(sig,()=>{for(const stream of channels.values())stream.end();server.close();process.exit(0)});
