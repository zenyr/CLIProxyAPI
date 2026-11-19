import { describe, expect, test } from 'bun:test';
import { createTelemetryBridge } from './telemetryBridge';

describe('telemetry owner bridge', () => {
  function fixture() {
    const replies: unknown[] = [], calls: string[] = [];
    const frame = { postMessage: (data: unknown) => replies.push(data) } as unknown as Window;
    let revision = 1;
    const bridge = createTelemetryBridge({ origin: 'https://cpa.example', frame: () => frame,
      connected: () => true, revision: () => revision,
      client: () => ({ get: async (path) => { calls.push(path); return { value: 1 }; } }) });
    const event = (data: unknown, source: unknown = frame, origin = 'https://cpa.example') =>
      ({ data, source, origin }) as MessageEvent;
    return { bridge, event, replies, calls, bump: () => revision++ };
  }
  test('uses allowlisted relative authenticated API path without transmitting secrets', async () => {
    const f = fixture(); await f.bridge.handle(f.event({ type: 'cpa:telemetry:request', id: 'one', path: 'quotas', params: { from: 10 } }));
    expect(f.calls).toEqual(['/telemetry/quotas']);
    expect(f.replies).toEqual([{ type: 'cpa:telemetry:response', id: 'one', ok: true, data: { value: 1 } }]);
  });
  test('rejects wrong frame, external origin and forbidden endpoint', async () => {
    const f = fixture(), request = { type: 'cpa:telemetry:request', id: 'one', path: 'status', params: {} };
    await f.bridge.handle(f.event(request, {})); await f.bridge.handle(f.event(request, undefined, 'https://evil.example'));
    await f.bridge.handle(f.event({ ...request, path: '../config' }));
    await f.bridge.handle(f.event({ ...request, params: { token: 'secret' } }));
    expect(f.calls).toEqual([]); expect(f.replies).toHaveLength(2);
  });
  test('drops data after connection changes or unmount', async () => {
    let revision = 1, resolve!: (value: unknown) => void;
    const replies: unknown[] = [], frame = { postMessage: (x: unknown) => replies.push(x) } as unknown as Window;
    const bridge = createTelemetryBridge({ origin:'https://cpa.example',frame:()=>frame,connected:()=>true,revision:()=>revision,
      client:()=>({get:()=>new Promise(r=>resolve=r)}) });
    const work=bridge.handle({source:frame,origin:'https://cpa.example',data:{type:'cpa:telemetry:request',id:'x',path:'status',params:{}}} as MessageEvent);
    revision++;resolve({secret:'stale data'});await work;
    expect(replies).toEqual([{type:'cpa:telemetry:response',id:'x',ok:false,error:'connection_changed'}]);
    bridge.dispose();
  });
});
