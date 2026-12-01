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
  assert.equal(await js('document.documentElement.dataset.theme'),'dark');
  await click('#theme-toggle');await cdp('Page.reload');await until("!!document.querySelector('input[type=password]')");
  assert.equal(await js('document.querySelector("#theme-toggle").ariaLabel'),'切换到深色模式');
  await js("localStorage.setItem('mh-theme','system')");await cdp('Emulation.setEmulatedMedia',{features:[{name:'prefers-color-scheme',value:'light'}]});
  await cdp('Page.reload');await until("!!document.querySelector('input[type=password]')");
  assert.equal(await js('document.documentElement.dataset.theme'),'dark');
  await js(`(()=>{const el=document.querySelector('input[type=password]');el.value=${JSON.stringify(process.env.HUB_UI_PASSWORD)};el.dispatchEvent(new Event('input',{bubbles:true}));el.form.requestSubmit()})()`);
  await until('document.querySelectorAll(".device-option").length===5');
  assert.equal(await js('document.documentElement.dataset.theme'),'dark');
  await cdp('Browser.setPermission',{permission:{name:'clipboard-write'},setting:'denied',origin:url.origin},'');
  const sheet='[role=dialog][data-state=open]';
  const key=async(name,number)=>{for(const type of ['keyDown','keyUp'])await cdp('Input.dispatchKeyEvent',{type,key:name,code:name,windowsVirtualKeyCode:number})};
  const input=(q,v)=>js('(()=>{const e=document.querySelector('+JSON.stringify(q)+');e.value='+JSON.stringify(v)+';e.dispatchEvent(new Event("input",{bubbles:true}))})()');
  const button=(label,scope='body')=>js('(()=>{const e=[...document.querySelector('+JSON.stringify(scope)+').querySelectorAll("button")].find(e=>e.textContent.trim()==='+JSON.stringify(label)+');if(!e||e.disabled)throw Error("missing enabled action");e.click()})()');
  const tab=async(n)=>{await click('.nav [role=tab]:nth-child('+n+')');await until("document.querySelector('.nav [role=tab]:nth-child("+n+")').getAttribute('aria-selected')==='true'")};
  const closed=()=>until('!document.querySelector("[role=dialog]")');
  const submit=()=>click(sheet+' .primary');
  const idle=()=>until('!document.querySelector(".top-actions .plain")?.disabled');
  const expectCopy=async(nodes=false)=>{
    await until('!!document.querySelector("[role=dialog] input[readonly]")');
    const downloaded=await js("(async()=>{const r=await fetch(document.querySelector('[role=dialog] input').value);const t=await r.text();return [r.status,t.startsWith('proxies:'),t.includes('proxy-groups:'),t.includes('rules:')]})()");
    assert.equal(downloaded[0],200);if(nodes)assert.deepEqual(downloaded.slice(1),[true,false,false]);else assert.deepEqual(downloaded.slice(2),[true,true]);
    await key('Escape',27);await closed();
  };
  const choose=async id=>{await click('.device-option:has(input[value="'+id+'"])');await until("document.querySelector('.device-option input:checked').value==="+JSON.stringify(id))};
  const issued=()=>js("fetch('/api/dashboard').then(r=>r.json()).then(s=>(s.Channels||[]).length)");
  const before=await issued();await choose('stash');await choose('linux');assert.equal(await issued(),before,'viewing a device must not issue an address');
  for(const id of ['openclash','stash','windows','android','linux']){
    await choose(id);await click('.config-row .copy-config');await expectCopy(id==='openclash');await idle();
  }
  await choose('android');await click('.config-tools summary');
  assert.equal(await js("document.querySelector('.copy-config').textContent.trim()"),'复制地址');
  await button('使用记录','.config-tools');await until("document.querySelector('.usage-steps')?.textContent.includes('已下载')");
  assert.equal(await js("[...document.querySelectorAll('.usage-steps dd')].map(e=>e.textContent).join('|')"),'已下载|未标记|未标记');
  await button('标记已导入',sheet);await until("document.querySelector('.usage-dialog')?.textContent.includes('标记可用')");
  await button('标记可用',sheet);await until("document.querySelectorAll('.usage-steps dd')[2]?.textContent==='你已确认'");
  await key('Escape',27);await closed();await until("document.activeElement.textContent==='使用记录'");
  await button('使用记录','.config-tools');await until("document.querySelectorAll('.usage-steps dd')[2]?.textContent==='你已确认'");
  await win(320,600);assert(await js("document.querySelector('.usage-dialog').getBoundingClientRect().right<=innerWidth+1"));
  await button('清除标记',sheet);await until("document.querySelectorAll('.usage-steps dd')[2]?.textContent==='未标记'");
  await key('Escape',27);await closed();await win(1360,880);
  await click('#new-address');await until("!!document.querySelector('.editor .advanced')");await click('.editor .advanced summary');
  await until("document.querySelectorAll('.editor .advanced select').length===2");
  const hops=await js("[...document.querySelector('.editor .advanced select').options].map(o=>o.value).slice(1)");
  await select('.editor .advanced select',hops[0]);assert(await js("document.querySelector('.editor button.primary').disabled"));
  assert(await js("document.querySelectorAll('.editor .advanced select')[1].options[1].disabled"));
  await select('.editor .advanced label:nth-child(2) select',hops[1]);assert(!await js("document.querySelector('.editor button.primary').disabled"));
  await key('Escape',27);await closed();
  await choose('stash');
  await click('#new-address');await until('document.activeElement.matches(".editor input")');
  assert.equal(await js("document.querySelector('.editor select').value"),'stash');
  await input('.editor input','测试平板');await submit();await expectCopy(false);
  await until("document.activeElement.id==='new-address'");
  assert.equal(await js("document.querySelectorAll('.config-row').length"),2);await choose('openclash');
  assert.equal(await js("document.querySelector('#config-heading').textContent"),'OpenClash 配置');
  assert.equal(await js("document.querySelectorAll('.config-row').length"),1);assert(!await js("document.querySelector('#device-configs').textContent.includes('测试平板')"));
  await choose('stash');await click('.config-row:nth-child(2) .config-tools summary');await button('撤销地址','.config-row:nth-child(2)');
  await button('撤销地址',sheet);await closed();await idle();await until("document.querySelectorAll('.config-row').length===1");
  await click('.revoked-configs summary');assert(await js("document.querySelector('.revoked-configs').textContent.includes('测试平板')"));
  await choose('openclash');assert(!await js("!!document.querySelector('.revoked-configs')"));
  await click('.config-tools summary');await button('版本记录','.config-row');await until("document.querySelector('[role=dialog]')?.textContent.includes('版本记录')");
  await button('撤销版本',sheet);await until("document.querySelectorAll('[role=dialog]').length===2");
  await key('Escape',27);await until("document.querySelectorAll('[role=dialog]').length===1");await key('Escape',27);await closed();
  await tab(2);
  await click('.source-count');await until('document.querySelectorAll("details.asset").length===1');
  await click('[data-task=list]');
  const reasonButton=(match)=>js("[...document.querySelectorAll('.issue-link')].find(e=>e.textContent.includes("+JSON.stringify(match)+")).click()");
  await reasonButton('重复');await until("document.querySelector('.issue-entries')?.textContent.includes('与第 1 项重复')");
  await key('Escape',27);await closed();await until("document.activeElement.matches('.issue-link')");
  await win(320,600);await reasonButton('TLS');await until("document.querySelectorAll('.issue-entries li').length===9");
  await input('.issue-dialog input','Test-9');await until("document.querySelectorAll('.issue-entries li').length===1");
  assert(await js("document.querySelector('.issue-entries').textContent.includes('第 11 项')"));
  await input('.issue-dialog input','not-found');await button('清除搜索',sheet);
  assert(await js("document.querySelector('.issue-dialog').getBoundingClientRect().right<=innerWidth+1"));
  await key('Escape',27);await closed();await win(1360,880);
  await reasonButton('502');await until("document.querySelector('.issue-dialog')?.textContent.includes('保留上次导入的 1 个节点')");
  await key('Escape',27);await closed();
  await click('#new-source');await until('document.activeElement.matches(".editor input")');
  await input('.editor input','仅用于验收');await input('.editor input[type=password]','invalid');await submit();
  await until('!!document.querySelector(".editor [role=alert]")');
  assert.equal(await js("document.querySelector('.editor input').value"),'仅用于验收');
  await key('Escape',27);await closed();await until("document.activeElement.id==='new-source'");
  await click('#new-source');await input('.editor input','临时故障源');await select('.editor select','subscription');
  await input('.editor input[type=password]',process.env.HUB_UI_FAILED_SOURCE);await submit();
  await closed();await until("document.querySelector('.feedback.error')?.textContent.includes('同步失败')");
  const tempRow=()=>js("[...document.querySelectorAll('.row')].filter(e=>e.textContent.includes('临时故障源')).length");
  assert.equal(await tempRow(),1);
  await js("[...document.querySelectorAll('.row')].find(e=>e.textContent.includes('临时故障源')).querySelector('button.danger').click()");
  await button('移除来源',sheet);await closed();await until("!document.querySelector('.section .row')?.parentElement.textContent.includes('临时故障源')");
  await click('#new-source');await input('.editor input','临时推送源');await select('.editor select','vps');await submit();await closed();
  await until("!!document.querySelector('aside input[readonly]')");await button('收起密钥','aside');
  await js("[...document.querySelectorAll('.row')].find(e=>e.textContent.includes('临时推送源')).querySelector('button.danger').click()");
  await button('移除来源',sheet);await closed();await idle();
  await js("[...document.querySelectorAll('.row')].find(e=>e.querySelector('strong')?.textContent==='来源 a').querySelector('.actions button:nth-child(2)').click()");
  await input('.editor input[type=password]',new URL('/a',process.env.HUB_UI_FAILED_SOURCE).href);
  await submit();await closed();await until("document.querySelector('.feedback')?.textContent.includes('已同步')");
  await button('更换地址');await until('document.activeElement.matches(".edit-source input[type=password]")');
  await key('Escape',27);await closed();
  await click('[data-task=nodes]');await select('.section select','');await until('document.querySelectorAll("details.asset").length===2');
  await input('input[type=search]','不存在此名');await until('document.querySelectorAll("details.asset").length===0');
  await button('清除筛选');await until('document.querySelectorAll("details.asset").length===2');
  await click('.section .checkbox input');await until('document.querySelectorAll("details.asset").length===0');await click('.section .checkbox input');
  await js("const sel=document.querySelector('.section select');sel.value=sel.options[1].value;sel.dispatchEvent(new Event('change',{bubbles:true}))");
  await until('document.querySelectorAll("details.asset").length===1');
  await tab(3);await button('添加规则');await until("document.querySelector('.section small')?.textContent==='未保存'");
  await click('[data-task=lookup]');
  const lookup = 'form:has(input[placeholder="example.com"])';
  await input(lookup+' input','api.openai.com');await button('查询',lookup);
  await until("document.querySelector('form [role=status]')?.textContent.includes('连接结果：通过代理')");
  await input(lookup+' input','example.org');await until("!document.querySelector('form [role=status]')");
  await click('[data-task=edit]');await button('撤回更改');await until("!document.querySelector('.section .rule')");
  await click('[data-task=group]');await input('.section input[type=number]','61');await button('保存设置');await idle();await until("document.querySelector('.section button.primary').disabled");
  await click('[data-task=templates]');await until("!!document.querySelector('.template-text')");
  await button('填入示例');await button('预览');await until("document.querySelector('[aria-label=设备模板] [role=status]')?.textContent.includes('兼容')");
  await button('发布模板');await until("document.querySelector('[aria-label=设备模板] [role=status]')?.textContent.includes('模板已')");
  await button('使用内置模板');await button('预览');await until("document.querySelector('[aria-label=设备模板] [role=status]')?.textContent.includes('兼容')");await button('发布模板');await idle();
  await click('[data-task=external]');assert(await js("!!document.querySelector('input[type=url]')"));
  await tab(4);await until("!!document.querySelector('.section time')");await button('清空记录');await button('取消',sheet);await closed();
  await click('[data-task=tools]');assert.equal(await js("document.querySelectorAll('.section details').length"),2);
  await js('history.back()');await until("location.hash==='#rules' && document.querySelector('.section h1')?.textContent==='模板与规则'");
  await js('history.forward()');await until("location.hash==='#ops' && document.querySelector('.section h1')?.textContent==='运行记录'");
  await cdp('Page.reload');await until("location.hash==='#ops' && !!document.querySelector('.section time')");
  assert.equal(await js('document.documentElement.dataset.theme'),'dark');
  for (const width of [320,390,768,1280]) {
    await win(width,850);
    if(await js('document.documentElement.dataset.theme')!==(width<768?'dark':'light'))await click('#theme-toggle');
    for (const [i,name] of ['config','sources','rules','ops'].entries()) {
      await tab(i+1);await idle();
      assert(await js('document.documentElement.scrollWidth <= window.innerWidth+1'), 'overflow '+width+' '+name);
      if([390,1280].includes(width))await capture(name+'-'+width);
    }
    await tab(2);await click('#new-source');await until("!!document.querySelector('.editor input')");
    assert(await js("(()=>{const r=document.querySelector('.editor').getBoundingClientRect();return r.x>=-1&&r.right<=innerWidth+1&&r.bottom<=innerHeight+1})()"));
    if([390,1280].includes(width))await capture('add-'+width);
    await key('Escape',27);await closed();
  }
  await cdp('Emulation.setEmulatedMedia',{features:[{name:'prefers-reduced-transparency',value:'reduce'}]});
  assert.equal(await js("getComputedStyle(document.querySelector('.nav')).backdropFilter"),'none');
  await cdp('Emulation.setEmulatedMedia',{features:[{name:'forced-colors',value:'active'}]});
  await tab(2);await click('#new-source');
  assert.equal(await js("getComputedStyle(document.querySelector('.editor select')).appearance"),'auto');await key('Escape',27);await closed();
  assert.deepEqual(issues,[]);
  console.log('PASS: Chrome navigation, downloads for five devices, create, edit, failed sync, focus, rule drafts and query, tools, four widths and reduced glass effects');
} finally {
  await cdp('Browser.close',{},'').catch(()=>child.kill());
  await exited;
  await rm(profile,{recursive:true,force:true});
}
