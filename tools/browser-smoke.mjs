// Optional real-browser smoke test. Node 20+; run against the local preview only.
import { spawn } from 'node:child_process';
import { mkdtemp, rm, mkdir, writeFile, access } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { once } from 'node:events';
import { strict as assert } from 'node:assert';

const url = new URL(process.env.PREVIEW_URL || 'http://127.0.0.1:4173/preview/');
assert(['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname), '仅接受本地测试服务');
const candidates = [process.env.CHROME_PATH, '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  '/usr/bin/google-chrome', '/usr/bin/chromium', '/usr/bin/chromium-browser'].filter(Boolean);
let exe;
for (const c of candidates) { try { await access(c); exe = c; break; } catch {} }
assert(exe, '找不到 Chrome/Chromium；可用 CHROME_PATH 指定浏览器可执行文件');
const profile = await mkdtemp(join(tmpdir(), 'magichub-chrome-'));
const child = spawn(exe, ['--headless', '--disable-gpu', '--disable-background-networking',
  '--no-first-run', '--no-default-browser-check', '--remote-debugging-pipe', '--user-data-dir='+profile],
  { stdio: ['ignore','ignore','ignore','pipe','pipe'] });
const exited = once(child,'exit');
const pending = new Map(), issues = [];
let id = 0, rest = '', attached = '';
child.stdio[4].setEncoding('utf8');
child.stdio[4].on('data', chunk => {
  rest += chunk; let cut;
  while ((cut = rest.indexOf('\0')) >= 0) {
    const message = JSON.parse(rest.slice(0,cut)); rest = rest.slice(cut+1);
    const cb = pending.get(message.id);
    if (cb) { pending.delete(message.id); cb(message); }
    else if (message.method === 'Runtime.exceptionThrown') issues.push(message.params.exceptionDetails.text);
    else if (message.method === 'Network.requestWillBeSent' && /^https?:/.test(message.params.request.url)
          && new URL(message.params.request.url).origin !== url.origin) issues.push('unexpected external resource');
  }
});
function cdp(method, params = {}, sessionId = attached) {
  return new Promise((res,rej) => {
    const key = ++id;
    const timeout=setTimeout(()=>{ pending.delete(key); rej(new Error('CDP timeout: '+method)); },8000);
    pending.set(key, msg=>{ clearTimeout(timeout); msg.error?rej(Error(msg.error.message)):res(msg.result); });
    child.stdio[3].write(JSON.stringify({id:key,method,params,...(sessionId?{sessionId}:{})})+'\0');
  });
}
async function js(expression) {
  const r=await cdp('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true});
  if(r.exceptionDetails) throw Error(r.exceptionDetails.exception?.description || r.exceptionDetails.text);
  return r.result.value;
}
async function until(expression) {
  for(let i=0;i<60;i++){if(await js(expression))return;await new Promise(r=>setTimeout(r,50));}
  throw Error('UI 未就绪：'+expression);
}
const click = sel => js('document.querySelector('+JSON.stringify(sel)+').click()');
const select = (sel,v) => js('(()=>{let e=document.querySelector('+JSON.stringify(sel)+');e.value='+JSON.stringify(v)+';e.dispatchEvent(new Event("change",{bubbles:true}));})()');
const win = (width,height) => cdp('Emulation.setDeviceMetricsOverride',{width,height,deviceScaleFactor:1,mobile:false});
async function capture(name) {
  if(!process.env.CAPTURE_DIR)return;
  await js('document.activeElement?.blur()');
  await js('document.fonts.ready.then(()=>new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r))))');
  const {data}=await cdp('Page.captureScreenshot',{format:'png'});
  const dir=resolve(process.env.CAPTURE_DIR);await mkdir(dir,{recursive:true});await writeFile(join(dir,name+'.png'),Buffer.from(data,'base64'));
}
try {
  const {targetId}=await cdp('Target.createTarget',{url:'about:blank'});
  attached=(await cdp('Target.attachToTarget',{targetId,flatten:true})).sessionId;
  await cdp('Page.enable');await cdp('Runtime.enable');await cdp('Network.enable');
  await win(1360,880);await cdp('Page.navigate',{url:url.href});await until('document.querySelectorAll("[data-copy]").length === 5');
  await select('#theme','light');await capture('desktop-light');
  await click('[data-config-filter="路由器"]');assert.equal(await js('document.querySelectorAll("[data-copy]").length'),1);
  // Deliberately deny clipboard. Real clients may not grant automatic copy.
  await cdp('Browser.setPermission',{permission:{name:'clipboard-write'},setting:'denied',origin:url.origin},'');
  await click('[data-copy]');await until('document.querySelector("dialog").open');
  assert.match(await js('document.querySelector("dialog input").value'),/^https:\/\/example\.invalid\//);
  await cdp('Input.dispatchKeyEvent',{type:'keyDown',key:'Escape',code:'Escape',windowsVirtualKeyCode:27});
  await cdp('Input.dispatchKeyEvent',{type:'keyUp',key:'Escape',code:'Escape',windowsVirtualKeyCode:27});
  await until('!document.querySelector("dialog").open');
  await click('nav [data-view="nodes"]');await until('!!document.querySelector("#node-search")');
  await js('(()=>{let e=document.querySelector("#node-search");e.focus();e.value="东京";e.dispatchEvent(new Event("input",{bubbles:true}))})()');
  assert.equal(await js('document.querySelectorAll("[data-evidence]").length'),1);
  await click('[data-evidence]');await until('document.querySelector("dialog").open');
  assert.match(await js('document.querySelector("dialog").innerText'),/复用/);
  await click('dialog form button');
  await select('#protocol-filter','Trojan');assert.equal(await js('document.querySelectorAll("[data-evidence]").length'),0);
  await click('nav [data-view="policies"]');await until('!!document.querySelector("[data-group-tab]")');
  await click('[data-group-tab="节点分组"]');assert.match(await js('document.querySelector("#view").innerText'),/严格组/);
  await click('[data-group-tab="分流规则"]');
  await click('[data-rule]');assert.match(await js('document.querySelector("dialog").innerText'),/192\.168\.50/);
  await click('dialog form button');await click('nav [data-view="configs"]');
  await until('!!document.querySelector("[data-config-filter]")');await click('[data-config-filter="全部"]');
  await select('#theme','dark');assert.equal(await js('document.documentElement.dataset.theme'),'dark');await capture('desktop-dark');
  for(const width of [320,390,768,1024]){
    await win(width,844);
    for(const v of ['configs','nodes','policies']){
      await click('nav [data-view="'+v+'"]');await until('document.querySelector("nav [aria-current]").dataset.view === '+JSON.stringify(v));
      assert(await js('document.documentElement.scrollWidth <= innerWidth'), '页面溢出 '+width+' / '+v);
    }
  }
  await win(390,844);await click('nav [data-view="configs"]');await until('!!document.querySelector("[data-copy]")');await capture('mobile-dark');
  await cdp('Page.reload');await until('document.querySelectorAll("[data-copy]").length === 5');
  assert.equal(await js('document.documentElement.dataset.theme'),'dark');
  assert.deepEqual(issues,[]);console.log('OK · 五个预设、筛选、复制回退、证据、规则、Esc、主题持久化、四档宽度三页面、无外部请求');
} finally {
  child.kill('SIGTERM');await exited.catch(()=>{});await rm(profile,{recursive:true,force:true,maxRetries:3});
}
