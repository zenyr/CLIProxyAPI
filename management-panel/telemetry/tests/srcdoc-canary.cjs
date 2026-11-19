const {chromium}=require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const fs=require('fs');
(async()=>{
 const browser=await chromium.launch({headless:true,executablePath:process.env.CHROME_EXECUTABLE});
 const page=await browser.newPage();
 try{
  await page.goto('http://127.0.0.1:28317/management.html');
  await page.locator('input[name="cpa-management-key"]').fill('synthetic-auth-canary');
  await page.getByRole('button',{name:'Login',exact:true}).click();
  await page.locator('a[href="#/plugin-pages/telemetry/0"]').click();
  const element=page.locator('iframe');await element.waitFor();
  const frame=await(await element.elementHandle()).contentFrame();
  await frame.waitForFunction(()=>typeof bridgePort!=='undefined'&&!!bridgePort);
  const isolation=await frame.evaluate(()=>{
   let parentBlocked=false,storageBlocked=false;
   try{void parent.document.body}catch(e){parentBlocked=e.name==='SecurityError'}
   try{void localStorage.length}catch(e){storageBlocked=e.name==='SecurityError'}
   return{parentBlocked,storageBlocked,url:location.href,nonce:documentNonce.length};
  });
  await frame.evaluate(()=>document.getElementById('load').onclick());
  const notice=await frame.locator('#notice').innerText();
  if(!notice.includes('저장'))throw Error('srcdoc query failed: '+notice);
  const nonce1=await frame.evaluate(()=>documentNonce);
  await page.locator('a[href="#/"]').click();await element.waitFor({state:'detached'});
  await page.locator('a[href="#/plugin-pages/telemetry/0"]').click();await element.waitFor();
  const remounted=await(await element.elementHandle()).contentFrame();await remounted.waitForFunction(()=>typeof bridgePort!=='undefined'&&!!bridgePort);
  const nonce2=await remounted.evaluate(()=>documentNonce);if(nonce1===nonce2)throw Error('nonce reused across documents');
  await remounted.evaluate(()=>document.getElementById('load').onclick());
  const remountNotice=await remounted.locator('#notice').innerText();
  await page.locator('a[href="#/"]').click();await element.waitFor({state:'detached'});
  await page.route('**/v0/resource/plugins/telemetry/index.html',route=>route.fulfill({status:302,headers:{location:'/redirected.html'}}));
  await page.locator('a[href="#/plugin-pages/telemetry/0"]').click();
  await page.getByRole('alert').filter({hasText:'Telemetry document unavailable.'}).waitFor();
  const redirectBlocked=await page.locator('iframe').count()===0;
  await page.locator('button[title="Logout"]').click();
  const report={isolation,notice,remountNotice,nonceChanged:nonce1!==nonce2,redirectBlocked,logoutFrameCount:await page.locator('iframe').count(),productionChanged:false};
  console.log(JSON.stringify(report,null,2));fs.writeFileSync('/tmp/telemetry-srcdoc-canary-result.json',JSON.stringify(report,null,2));
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)});
