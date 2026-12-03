export {};

const params=new URLSearchParams(location.search);
const ns=params.get('namespace'),vm=params.get('vm'),mode=params.get('mode');
const screen=document.querySelector<HTMLElement>('#screen')!;
const status=document.querySelector<HTMLElement>('#status')!;
const again=document.querySelector<HTMLButtonElement>('#again')!;
const keys=document.querySelector<HTMLButtonElement>('#keys')!;
let dispose: (()=>void)|undefined;
function disconnected(message:string){status.textContent=message;again.hidden=false;keys.hidden=true}
again.onclick=()=>location.reload();
async function connect(){
 if(!ns||!vm||!(mode==='vnc'||mode==='serial'))throw Error('Missing namespace, virtual machine or console type.');
 document.querySelector('#heading')!.textContent=vm+' / '+(mode==='vnc'?'Graphical console':'Serial console');
 const path='/api/v1/namespaces/'+encodeURIComponent(ns)+'/vms/'+encodeURIComponent(vm)+'/consoles/'+mode;
 // Load the renderer before acquiring a short-lived connection ticket.
 const viewer=mode==='vnc'?await import('@novnc/novnc'):null;
 const serial=mode==='serial'?await Promise.all([import('@xterm/xterm'),import('@xterm/addon-fit'),import('@xterm/xterm/css/xterm.css')]):null;
 const res=await fetch(path+'/tickets',{method:'POST',headers:{'X-ClusterDesk-Request':'1'}});
 if(!res.ok){const problem=await res.json();throw Error(problem.message||'Console access denied')}
 const url=new URL(path+'/stream',location.origin);url.protocol=location.protocol==='https:'?'wss:':'ws:';url.searchParams.set('ticket',(await res.json()).ticket);
 if(viewer){const rfb=new viewer.default(screen,url.href,{wsProtocols:['binary']});rfb.scaleViewport=true;
 rfb.addEventListener('connect',()=>{status.textContent='Connected';keys.hidden=false});rfb.addEventListener('disconnect',()=>disconnected('Connection closed'));keys.onclick=()=>rfb.sendCtrlAltDel();dispose=()=>rfb.disconnect()}
 if(serial){const term=new serial[0].Terminal({cursorBlink:true,scrollback:1000});const fit=new serial[1].FitAddon();term.loadAddon(fit);term.open(screen);fit.fit();
 const ws=new WebSocket(url,'binary');ws.binaryType='arraybuffer';ws.onopen=()=>{status.textContent='Connected';term.focus()};ws.onmessage=e=>term.write(new Uint8Array(e.data));ws.onclose=()=>disconnected('Connection closed');ws.onerror=()=>disconnected('Connection failed');
 const input=term.onData(data=>{if(ws.readyState===WebSocket.OPEN)ws.send(new TextEncoder().encode(data))});const observer=new ResizeObserver(()=>fit.fit());observer.observe(screen);dispose=()=>{observer.disconnect();input.dispose();ws.close();term.dispose()}}
}
window.addEventListener('pagehide',()=>dispose?.(),{once:true});connect().catch(err=>disconnected(err instanceof Error?err.message:'Console connection failed'));
