const {chromium}=require(process.env.PLAYWRIGHT_MODULE || 'playwright');
(async()=>{
 const browser=await chromium.launch({headless:true,executablePath:process.env.CHROME_EXECUTABLE});
 const page=await browser.newPage();let apiCalls=0;
 page.on('request',r=>{if(r.url().includes('/v8/management/telemetry/'))apiCalls++});
 await page.addInitScript(()=>{
  if(top!==window)return;
  const property=Object.getOwnPropertyDescriptor(MessagePort.prototype,'onmessage');
  Object.defineProperty(MessagePort.prototype,'onmessage',{...property,set(handler){
   property.set.call(this,handler?function(event){
    if(window.__holdQueries&&event.data?.type==='cpa:telemetry:request'){
     window.__heldQuery={port:this,handler,event};return;
    }
    return handler.call(this,event);
   }:null);
  }});
  // Hold the parent's load revocation to test the earlier navigation interval.
  window.addEventListener('load',e=>{if(window.__holdFrameLoad&&e.target instanceof HTMLIFrameElement)e.stopImmediatePropagation()},true);
 });
 try{
  await page.goto('http://127.0.0.1:28317/management.html');
  await page.locator('input[name="cpa-management-key"]').fill('synthetic-auth-canary');await page.getByRole('button',{name:'Login',exact:true}).click();
  await page.locator('a[href="#/plugin-pages/telemetry/0"]').click();const element=page.locator('iframe');await element.waitFor();
  const frame=await(await element.elementHandle()).contentFrame();await frame.waitForFunction(()=>typeof bridgePort!=='undefined'&&!!bridgePort);
  await page.evaluate(()=>{window.__holdQueries=true;window.__holdFrameLoad=true});
  await frame.evaluate(()=>{document.getElementById('load').onclick()});
  await page.waitForFunction(()=>!!window.__heldQuery);
  const before=apiCalls;
  await frame.evaluate(()=>{location.replace('about:blank')});
  await frame.waitForURL('about:blank');
  await page.evaluate(()=>{window.__holdQueries=false;const h=window.__heldQuery;h.handler.call(h.port,h.event)});
  // A dead endpoint must exhaust the three-second liveness gate without GET.
  await new Promise(resolve=>setTimeout(resolve,3200));
  if(apiCalls!==before)throw Error('queued old-document query started GET');
  console.log(JSON.stringify({queuedBeforeNavigation:true,parentLoadRevocationHeld:true,oldQueuedQueryAdditionalGETs:apiCalls-before,passed:true}));
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
