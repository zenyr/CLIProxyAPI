import { describe, expect, test } from 'bun:test';
import { createTelemetryBridge, createTelemetryReadyReceiver } from './telemetryBridge';

describe('telemetry document channel', () => {
  function fixture(get?: () => Promise<unknown>, autoAlive = true) {
    const replies: unknown[] = [], calls: string[] = [];
    let closed = false, revision = 1;
    const port = { postMessage: (data: unknown) => {
      const m = data as {type:string;id:string};
      if(m.type==='cpa:telemetry:probe') { if(autoAlive) void bridge.handle({data:{type:'cpa:telemetry:alive',id:m.id}} as MessageEvent); }
      else replies.push(data);
    }, close: () => { closed = true; },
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
    const work=f.bridge.handle(f.event()); await Promise.resolve(); f.bump(); resolve({old:'secret'}); await work;
    expect(f.replies).toEqual([{type:'cpa:telemetry:response',id:'one',ok:false,error:'connection_changed'}]);
  });
  test('reload closes the previous channel and drops its pending response even if IDs repeat', async () => {
    let resolve!: (value: unknown) => void;
    const old = fixture(() => new Promise(r => { resolve = r; }));
    const work = old.bridge.handle(old.event()); await Promise.resolve(); old.bridge.dispose();
    const fresh = fixture(); await fresh.bridge.handle(fresh.event());
    resolve({old:'secret'}); await work;
    expect(old.closed()).toBe(true); expect(old.replies).toEqual([]); expect(fresh.replies).toHaveLength(1);
  });
  test('a queued old-document request cannot start GET without a live endpoint', async () => {
    const f=fixture(undefined,false);
    const work=f.bridge.handle(f.event());
    expect(f.calls).toEqual([]);
    f.bridge.dispose();await work;
    expect(f.calls).toEqual([]);
  });
  test('queries work without secure-context randomUUID', async () => {
    const descriptor=Object.getOwnPropertyDescriptor(crypto,'randomUUID');
    Object.defineProperty(crypto,'randomUUID',{value:undefined,configurable:true});
    try { const f=fixture();await f.bridge.handle(f.event());expect(f.calls).toHaveLength(1); }
    finally { if(descriptor)Object.defineProperty(crypto,'randomUUID',descriptor);else delete (crypto as unknown as Record<string, unknown>).randomUUID; }
  });
  test('old port cannot start a request using replacement credentials', async () => {
    const f = fixture(); f.bump(); await f.bridge.handle(f.event());
    expect(f.calls).toEqual([]);
    expect(f.replies).toEqual([{type:'cpa:telemetry:response',id:'one',ok:false,error:'connection_changed'}]);
  });
});

test('ready receiver accepts only the creating document port and never sends one to WindowProxy', async () => {
  const replies: unknown[] = [];
  let closed = false;
  const port = {postMessage:(x:unknown)=>replies.push(x),close:()=>{closed=true;},start:()=>{},onmessage:null as ((e:MessageEvent)=>void)|null};
  const source = {postMessage:()=>{throw Error('must never deliver a port to the current document');}} as unknown as Window;
  const receiver=createTelemetryReadyReceiver({nonce:'nonce',frame:()=>source,connected:()=>true,revision:()=>1,client:()=>({get:async()=>({ok:true})})});
  const event={source,origin:'null',data:{type:'cpa:telemetry:ready',nonce:'nonce'},ports:[port]} as unknown as MessageEvent;
  receiver.handle({...event,ports:[]} as MessageEvent);
  expect(port.onmessage).toBeNull();
  receiver.handle(event);
  expect(port.onmessage).not.toBeNull();
  port.onmessage!({data:{type:'cpa:telemetry:request',id:'one',path:'status',params:{}}} as MessageEvent);
  receiver.revoke();
  expect(closed).toBe(true);
  receiver.handle(event);
  expect(port.onmessage).toBeNull();
});

test('a queued alive acknowledgment cannot deliver results to a replacement endpoint', async () => {
  let onmessage: ((event:MessageEvent)=>void)|null=null;
  let probe='',childClosed=false,calls=0;
  const delivered:unknown[]=[];
  const port={postMessage:(x:unknown)=>{const m=x as {type:string;id:string};if(m.type==='cpa:telemetry:probe')probe=m.id;else if(!childClosed)delivered.push(x);},start:()=>{},close:()=>{},get onmessage(){return onmessage},set onmessage(h:((event:MessageEvent)=>void)|null){onmessage=h}};
  const bridge=createTelemetryBridge({port,connected:()=>true,revision:()=>1,client:()=>({get:async()=>{calls++;return {synthetic:true}}})});
  const work=bridge.handle({data:{type:'cpa:telemetry:request',id:'q',path:'status',params:{}}} as MessageEvent);
  childClosed=true;
  await bridge.handle({data:{type:'cpa:telemetry:alive',id:probe}} as MessageEvent);await work;
  expect(calls).toBe(1);expect(delivered).toEqual([]);
  bridge.dispose();
});
