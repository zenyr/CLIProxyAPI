const {chromium}=require(process.env.PLAYWRIGHT_MODULE || 'playwright');
(async()=>{
 const browser=await chromium.launch({headless:true,executablePath:process.env.CHROME_EXECUTABLE});
 const page=await browser.newPage();
 await page.addInitScript(()=>{
  if(top!==window)return;
  window.__heldReady=null;
  window.addEventListener('message',event=>{if(event.data?.type==='cpa:telemetry:ready'&&!window.__released){event.stopImmediatePropagation();window.__heldReady=event;}},true);
 });
 try{
  await page.goto('http://127.0.0.1:28317/management.html');await page.locator('input[name="cpa-management-key"]').fill('synthetic-auth-canary');await page.getByRole('button',{name:'Login',exact:true}).click();
  await page.locator('a[href="#/plugin-pages/telemetry/0"]').click();await page.waitForFunction(()=>!!window.__heldReady);
  const element=page.locator('iframe'),old=await(await element.elementHandle()).contentFrame();
  await old.evaluate(()=>location.replace('about:blank'));
  await page.waitForFunction(()=>document.querySelector('iframe')?.dataset.loaded==='true');
  const replacement=await(await element.elementHandle()).contentFrame();
  await replacement.evaluate(()=>{window.__receivedPorts=0;window.addEventListener('message',e=>{window.__receivedPorts+=e.ports.length})});
  await page.evaluate(()=>{window.__released=true;window.dispatchEvent(window.__heldReady)});
  await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve))));
  const received=await replacement.evaluate(()=>window.__receivedPorts);
  if(received!==0)throw Error('replacement document received query port');
  console.log(JSON.stringify({queuedReadyBeforeNavigation:true,replacementReceivedPorts:received,passed:true}));
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
