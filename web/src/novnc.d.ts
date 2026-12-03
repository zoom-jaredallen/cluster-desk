declare module "@novnc/novnc" {
  export default class RFB extends EventTarget {
    constructor(
      el: HTMLElement,
      url: string,
      options?: { wsProtocols?: string[] },
    );
    qualityLevel: number;
    compressionLevel: number;
    sendKey(keysym: number, code: string, down?: boolean): void;
    scaleViewport: boolean;
    resizeSession: boolean;
    sendCtrlAltDel(): void;
    disconnect(): void;
  }
}
