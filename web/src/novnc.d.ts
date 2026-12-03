declare module '@novnc/novnc' {
 export default class RFB extends EventTarget {
  constructor(el:HTMLElement,url:string,options?:{wsProtocols?:string[]})
  scaleViewport:boolean; resizeSession:boolean; sendCtrlAltDel():void; disconnect():void
 }
}
