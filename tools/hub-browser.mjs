// Interactive smoke against the isolated fixture run by hub-acceptance.py.
import { spawn } from 'node:child_process';
import { mkdtemp, rm, mkdir, writeFile, access } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { once } from 'node:events';
import { strict as assert } from 'node:assert';

const url = new URL(process.env.HUB_UI_ORIGIN);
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
async function click(sel) {
  const [x,y]=await js(`(()=>{const el=document.querySelector(${JSON.stringify(sel)});el.scrollIntoView({block:'center'});const r=el.getBoundingClientRect();return [r.x+r.width/2,r.y+r.height/2]})()`);
  await cdp('Input.dispatchMouseEvent',{type:'mousePressed',x,y,button:'left',clickCount:1});
  await cdp('Input.dispatchMouseEvent',{type:'mouseReleased',x,y,button:'left',clickCount:1});
}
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
  assert(process.env.HUB_UI_PASSWORD, 'HUB_UI_PASSWORD is required for this isolated fixture');
  const {targetId}=await cdp('Target.createTarget',{url:'about:blank'});
  attached=(await cdp('Target.attachToTarget',{targetId,flatten:true})).sessionId;
  await cdp('Page.enable');await cdp('Runtime.enable');await cdp('Network.enable');
  await win(1360,880);await cdp('Page.navigate',{url:url.href});
  await until('!!document.querySelector("input[type=password]")');
  await js(`(()=>{const el=document.querySelector('input[type=password]');el.value=${JSON.stringify(process.env.HUB_UI_PASSWORD)};el.dispatchEvent(new Event('input',{bubbles:true}));el.form.requestSubmit()})()`);
  await until('document.querySelectorAll(".preset").length===5');
  await select('.top-actions select','dark');
  assert.equal(await js('document.documentElement.dataset.theme'),'dark');
  await cdp('Browser.setPermission',{permission:{name:'clipboard-write'},setting:'denied',origin:url.origin},'');
  await click('.preset:first-child button');
  await until('!!document.querySelector("[role=dialog] input")');
  assert.match(await js('document.querySelector("[role=dialog] input").value'),/\/d\/.+\/config\.yaml$/);
  assert.match(await js('document.querySelector("[role=dialog]").textContent'),/手动复制地址/);
  await cdp('Input.dispatchKeyEvent',{type:'keyDown',key:'Escape',code:'Escape',windowsVirtualKeyCode:27});
  await cdp('Input.dispatchKeyEvent',{type:'keyUp',key:'Escape',code:'Escape',windowsVirtualKeyCode:27});
  await until('!document.querySelector("[role=dialog]")');
  for (const width of [320,390,768,1024]) {
    await win(width,844);
    for (const tab of [0,1,2,3]) {
      await click(`.nav [role=tab]:nth-child(${tab+1})`);
      await until(`document.querySelector('.nav [role=tab]:nth-child(${tab+1})')?.getAttribute('aria-selected') === 'true'`);
      assert(await js('document.documentElement.scrollWidth <= window.innerWidth+1'), `overflow ${width} tab ${tab}`);
    }
  }
  await click('.nav [role=tab]:nth-child(3)');
  const lookup = 'form:has(input[placeholder="example.com"])';
  await until(`document.querySelector('${lookup} button')?.disabled === false`);
  await js(`(()=>{const e=document.querySelector('${lookup} input');e.value='example.net';e.dispatchEvent(new Event('input',{bubbles:true}));e.form.requestSubmit()})()`);
  await until(`document.querySelector('${lookup} [role=status]')?.textContent.includes('连接结果：通过代理')`);
  await click('.nav [role=tab]:nth-child(2)');
  await until('document.querySelectorAll("details.asset").length===2');
  await js(`[...document.querySelectorAll('button')].find(e=>e.textContent==='更换订阅地址').click()`);
  await until('document.activeElement.matches(".edit-source input[type=password]")');
  await cdp('Page.reload');
  await until('document.querySelectorAll(".preset").length===5');
  assert.equal(await js('document.documentElement.dataset.theme'),'dark');
  assert.deepEqual(issues,[]);
  console.log('PASS: Chrome login, config copy fallback, rule lookup, source editing, theme and four responsive widths');
} finally {
  await cdp('Browser.close',{},'').catch(()=>child.kill());
  await exited;
  await rm(profile,{recursive:true,force:true});
}
