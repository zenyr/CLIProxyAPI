import { describe, expect, test } from 'bun:test';
import { connectTelemetryFrame, createTelemetryBridge } from './telemetryBridge';

describe('telemetry document channel', () => {
  function fixture(get?: () => Promise<unknown>) {
    const replies: unknown[] = [], calls: string[] = [];
    let closed = false, revision = 1;
    const port = { postMessage: (data: unknown) => replies.push(data), close: () => { closed = true; },
      start: () => {}, onmessage: null as ((event: MessageEvent) => void) | null };
    const bridge = createTelemetryBridge({ port, connected: () => true, revision: () => revision,
      client: () => ({ get: async (path) => { calls.push(path); return get ? get() : { value: 1 }; } }) });
    const event = (path = 'quotas', params = {}) => ({ data: {type:'cpa:telemetry:request',id:'one',path,params} }) as MessageEvent;
    return { bridge, event, replies, calls, bump: () => revision++, closed: () => closed };
  }
  test('uses existing client without handing credentials to the child', async () => {
    const f = fixture(); await f.bridge.handle(f.event());
    expect(f.calls).toEqual(['/telemetry/quotas']);
    expect(f.replies).toEqual([{ type:'cpa:telemetry:response',id:'one',ok:true,data:{value:1} }]);
  });
  test('rejects endpoint escape and credential query parameters', async () => {
    const f = fixture(); await f.bridge.handle(f.event('../config')); await f.bridge.handle(f.event('status',{token:'secret'}));
    expect(f.calls).toEqual([]); expect(f.replies).toHaveLength(2);
  });
  test('drops successful data after a connection revision change', async () => {
    let resolve!: (value: unknown) => void;
    const f = fixture(() => new Promise(r => { resolve = r; }));
    const work=f.bridge.handle(f.event()); f.bump(); resolve({old:'secret'}); await work;
    expect(f.replies).toEqual([{type:'cpa:telemetry:response',id:'one',ok:false,error:'connection_changed'}]);
  });
  test('reload closes the previous channel and drops its pending response even if IDs repeat', async () => {
    let resolve!: (value: unknown) => void;
    const old = fixture(() => new Promise(r => { resolve = r; }));
    const work = old.bridge.handle(old.event()); old.bridge.dispose();
    const fresh = fixture(); await fresh.bridge.handle(fresh.event());
    resolve({old:'secret'}); await work;
    expect(old.closed()).toBe(true); expect(old.replies).toEqual([]); expect(fresh.replies).toHaveLength(1);
  });
  test('refuses an unsandboxed or external frame before handing out a port', () => {
    const options = {connected:()=>true,revision:()=>1,client:()=>({get:async()=>({})})};
    for(const [src,sandbox]of [['https://evil.example/index.html','allow-scripts'],['https://cpa.example/v0/resource/plugins/telemetry/index.html','allow-scripts allow-same-origin']]){
      const frame={src,getAttribute:()=>sandbox,contentWindow:{postMessage:()=>{throw Error('must not send')}}} as unknown as HTMLIFrameElement;
      expect(connectTelemetryFrame(frame,'https://cpa.example',options)).toBeUndefined();
    }
  });
});
