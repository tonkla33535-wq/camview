const {chromium}=require('playwright');const fs=require('fs');const D=process.argv[2],sleep=ms=>new Promise(r=>setTimeout(r,ms));
let fails=0;const ok=(n,v,x='')=>{if(!v)fails++;console.log((v?'PASS ':'FAIL ')+n,v?'':x)};
(async()=>{const b=await chromium.launch(),cx=await b.newContext({viewport:{width:1280,height:800}}),p=await cx.newPage();p.setDefaultTimeout(9000);
const errs=[];p.on('pageerror',e=>errs.push(e.message));p.on('console',m=>m.type()=='error'&&!/fonts|ERR_|app\/detect/.test(m.text()+m.location().url)&&errs.push(m.text()));
const shot=n=>p.screenshot({path:n+'.png'}),url=h=>p.evaluate(h=>location.hash=h,h),txt=s=>p.textContent(s),btn=t=>p.getByRole('button',{name:t}),cam=()=>p.evaluate(()=>fetch('/app/state').then(r=>r.json()));
const fake=async()=>eval('['+(await (await fetch('http://10.9.9.2/x')).text()).slice(1,-1)+']');
await p.goto('http://localhost:8080');await p.fill('[name=n]','admin');await p.fill('[name=p]','SmokeTest12345');await p.fill('[name=p2]','x');await p.click('.key');ok('รหัสไม่ตรงแจ้ง',(await txt('#toast')).includes('ไม่ตรง'));
await p.fill('[name=p2]','SmokeTest12345');await p.click('.key');await p.waitForSelector('.steps');ok('ครั้งแรกพาไปเพิ่มกล้อง',p.url().endsWith('settings/add'));
// รหัสผิด
await p.fill('[name=ip]','10.9.9.2');await btn('ต่อไป').click();await p.fill('[name=p]','wrong');await btn('เชื่อมต่อ').click();await p.waitForSelector('#er:not([hidden])');ok('รหัสผิดบอกชัด',(await txt('#er')).includes('รหัสผ่าน'),await txt('#er'));ok('ลองรหัสผิดไม่เกิน 2 ครั้ง',(await fake())[0]<=2,(await fake())[0]);await shot('add-wrong');
await p.fill('[name=p]','Safe1234');await btn('เชื่อมต่อ').click();await p.waitForSelector('[name=n]');await shot('add-name');ok('ตรวจเจอรุ่นและหมุนได้',/Imou A22.*หมุนได้/.test(await txt('.note')),await txt('.note'));
await p.fill('[name=n]','ประตูหน้า');await p.fill('[name=g]','ชั้น 1');await p.check('[name=r]');await btn('เพิ่มกล้อง').click();await p.waitForSelector('#mo');
await p.waitForFunction(()=>document.querySelector('.frame video')?.currentTime>0,null,{timeout:15000});ok('ภาพขึ้นหลังเพิ่ม',1);await shot('add-done');
await p.click('#mo');await p.fill('[name=ip]','10.9.9.3');await btn('ต่อไป').click();await p.fill('[name=p]','Safe1234');await btn('เชื่อมต่อ').click();await p.waitForSelector('[name=n]',{timeout:15000});await p.fill('[name=n]','ลานจอดรถ');await btn('เพิ่มกล้อง').click();await p.waitForSelector('#mo');
let s=await cam();ok('กล้องไม่มี ONVIF เพิ่มได้และไม่มีปุ่มหมุน',s.cameras.length==2&&s.cameras[0].ptz&&s.cameras[0].hd&&!s.cameras[1].ptz&&s.cameras[1].hd,JSON.stringify(s.cameras));
const A=s.cameras[0].id;
await url('/live');await p.waitForFunction(()=>[...document.querySelectorAll('.tile video')].filter(v=>v.currentTime>0).length==2,null,{timeout:15000});ok('ดูสดสองตัว',1);await shot('live');
await p.locator('.tile').first().click();await p.waitForSelector('.pad');ok('หน้ากล้อง',p.url().includes('/cam/'+A));await p.waitForFunction(()=>document.querySelector('.frame video')?.currentTime>0,null,{timeout:15000});
await p.hover('[data-d=left]');await p.mouse.down();await sleep(700);await p.mouse.up();await sleep(700);let c=(await fake())[1];ok('หมุนแล้วหยุด',c.includes('ContinuousMove')&&c.at(-1)=='Stop',c.join());
await p.mouse.move(5,5);await p.keyboard.down('ArrowRight');await sleep(500);await p.keyboard.up('ArrowRight');await sleep(600);c=(await fake())[1];ok('ลูกศรคีย์บอร์ด',c.filter(x=>x=='ContinuousMove').length==2&&c.at(-1)=='Stop',c.join());
await p.click('#pa');await p.fill('dialog [name=n]','ประตู');await btn('บันทึก').last().click();await p.waitForSelector('[data-p]');await p.click('[data-p]');await sleep(400);ok('มุมที่จำไว้',(await fake())[1].includes('GotoPreset'));
await btn('ถ่ายภาพ').click();await sleep(800);ok('ถ่ายภาพ',fs.existsSync(D+'/snapshots'));
await p.click('#hd');await p.waitForFunction(()=>document.querySelector('.frame video')?.currentTime>0,null,{timeout:15000});ok('ภาพ HD',1);await shot('cam');
await p.goBack();await p.waitForSelector('.grid');ok('ปุ่มย้อนกลับของเบราว์เซอร์',1);
// ย้อนหลัง: ทำไฟล์หลายช่วง
const R=`${D}/rec/${A}/`,src=D+'/../cam.mp4',Y=new Date(Date.now()-864e5),f=(d,h,m)=>R+d.getFullYear()+String(d.getMonth()+1).padStart(2,'0')+String(d.getDate()).padStart(2,'0')+`-${h}${m}00.mp4`;fs.mkdirSync(R,{recursive:true});for(const x of[['08','00'],['08','05'],['14','30']])fs.copyFileSync(src,f(Y,...x));
await url('/play/'+A);await p.waitForSelector('.hours');await p.locator('.chips button').nth(1).click();await p.waitForSelector('[data-h="08"]:not([disabled])');await p.click('[data-h="08"]');ok('คลิปตามชั่วโมง',await p.locator('.clips button').count()==2);await p.locator('.clips button').first().click();await p.waitForFunction(()=>document.querySelector('#v').currentTime>.5);await shot('play');
await p.evaluate(()=>{const v=document.querySelector('#v');v.currentTime=v.duration-.4});await p.waitForFunction(()=>document.querySelector('#v').src.includes('-0805'),null,{timeout:8000});ok('เล่นคลิปถัดไปเอง',1);
// ผู้ใช้ + มือถือ
await url('/settings/users');await p.fill('[name=n]','nurse');await p.fill('[name=p]','viewer1234');await btn('เพิ่ม').click();await p.waitForSelector('[data-a]');await p.click('[data-a]');await p.check('[value=some]');await p.check('dialog [name=g]');await btn('บันทึก').click();await sleep(700);s=await cam();ok('กำหนดกล้องที่เห็น',s.users[1].groups[0]=='ชั้น 1');
await url('/settings');await sleep(300);await shot('settings');
// แก้ไขกล้องแล้วค่าอื่นไม่หาย
await url('/settings/camera/'+A);await p.fill('[name=n]','ประตูหน้าใหม่');await btn('บันทึก').click();await sleep(800);s=await cam();ok('แก้ชื่อกล้อง',s.cameras[0].name=='ประตูหน้าใหม่'&&s.cameras[0].ptz&&s.cameras[0].host=='10.9.9.2'&&s.cameras[0].rec);
await p.click('#in');await p.waitForSelector('.kv',{timeout:20000});ok('ตรวจกล้อง',(await txt('.kv')).includes('Imou'));
await url('/settings/recorder');await p.fill('[name=n]','ตึก B');await p.fill('[name=ip]','10.9.9.9');await p.fill('[name=p]','x');await p.fill('[name=c]','3');await btn('เพิ่มเครื่องบันทึก').click();await sleep(800);ok('เครื่องบันทึก',(await cam()).cameras.length==5);
await p.click('[data-x]');await p.click('dialog [data-y]');await sleep(800);ok('ลบเครื่องบันทึก',(await cam()).cameras.length==2);
await url('/settings/record');await p.waitForSelector('[name=d]');await p.fill('[name=d]','14');await btn('บันทึก').last().click();await sleep(700);ok('ตั้งวันเก็บ',(await p.evaluate(()=>fetch('/app/settings').then(r=>r.json()))).KeepDays==14);await shot('record');
await url('/settings/health');await p.waitForSelector('[data-g]',{timeout:25000});await shot('health');
await p.click('details summary');await p.click('#bl');await p.waitForFunction(()=>document.querySelector('#b')?.textContent.includes('เหมือนเดิม'),null,{timeout:25000});ok('เทียบสถานะ',1);
await url('/settings/backup');await btn('สำรองตอนนี้').click();await p.waitForSelector('[data-n]');ok('สำรอง',1);
await url('/plan');await btn('เพิ่มแผนผัง').click();await p.fill('dialog [name=n]','ชั้น 1');await p.setInputFiles('dialog [name=p]','live.png');await btn('เพิ่ม').last().click();await p.waitForSelector('#pc');await p.locator('.plan img').click({position:{x:300,y:200}});await p.click('#ps');await sleep(900);ok('แผนผัง',(await cam()).plans[0].pins.length==1);await p.locator('.pin').click();ok('กดหมุดไปกล้อง',p.url().includes('/cam/'));
await url('/help');await p.fill('textarea','ทดสอบ');await btn('ส่งถึงผู้ดูแล').click();await sleep(600);ok('ส่งข้อความ',(await cam()).feedback.length==1);
// ภาษาอังกฤษทุกหน้า
await p.evaluate(()=>localStorage.lang='en');await p.reload();await p.waitForSelector('nav a');const names=/ประตู|ลานจอด|ชั้น 1|ทดสอบ|ภาษาไทย|ตึก B/;
for(const h of['live','cam/'+A,'play/'+A,'plan','help','settings','settings/add','settings/cameras','settings/camera/'+A,'settings/recorder','settings/users','settings/phone','settings/record','settings/notify','settings/update','settings/backup','settings/health','settings/history','settings/history/audit','settings/feedback']){await url('/'+h);await sleep(h.includes('health')?2500:500);const th=await p.evaluate(()=>{const o=[],w=document.createTreeWalker(document.body,4);for(let n;n=w.nextNode();)if(/[ก-๙]/.test(n.data))o.push(n.data.trim());document.querySelectorAll('[placeholder],[aria-label]').forEach(e=>{const t=(e.placeholder||'')+(e.getAttribute('aria-label')||'');if(/[ก-๙]/.test(t))o.push(t)});return o});const l=th.filter(x=>!names.test(x));if(l.length)ok('EN '+h,0,JSON.stringify(l))}
await p.evaluate(()=>localStorage.lang='th');await p.reload();await p.waitForSelector('nav a');
// มือถือ: ไม่ล้นจอ
await p.setViewportSize({width:390,height:780});for(const h of['live','cam/'+A,'play/'+A,'settings','settings/add','settings/users','settings/history/audit','help','settings/health']){await url('/'+h);await sleep(h=='live'||h[0]=='c'?2500:700);const w=await p.evaluate(()=>document.documentElement.scrollWidth);ok('มือถือไม่ล้น '+h,w<=390,w);if(['live','cam/'+A,'play/'+A,'settings'].includes(h))await shot('m-'+h.split('/')[0])}
// ผู้ชม (จำลองผ่านบัญชี)
const v=await(await b.newContext({viewport:{width:390,height:780}})).newPage();await v.goto('http://localhost:8080');await v.evaluate(()=>fetch('/app/login',{method:'POST',headers:{'Content-Type':'application/json'},body:'{"name":"nurse","password":"viewer1234"}'}));await v.reload();await v.waitForSelector('.tile');ok('ผู้ชมเห็นเฉพาะกลุ่ม',await v.locator('.tile').count()==1&&await v.locator('nav a').filter({hasText:'ย้อนหลัง'}).count()==0);
await v.locator('.tile').click();await v.waitForSelector('.frame');ok('ผู้ชมไม่มีปุ่มควบคุม',await v.locator('.pad,#snap,#rec').count()==0);
await p.setViewportSize({width:1280,height:800});await url('/settings/users');await p.waitForSelector('[data-a]');await p.evaluate(()=>fetch('/app/logout',{method:'POST',headers:{'Content-Type':'application/json'},body:'{}'}));await p.reload();await url('/live');await p.waitForSelector('.tile');ok('เครื่องหลักดูได้โดยไม่ล็อกอิน',await p.locator('#out').count()==0);
await url('/settings/record');await p.fill('[name=n]','admin');await p.fill('[name=p]','SmokeTest12345');await btn('เข้าสู่ระบบ').click();await p.waitForSelector('[name=d]');ok('ล็อกอินแล้วกลับไปหน้าที่ต้องการ',1);await url('/settings');await btn('ใช้พื้นหลังสว่าง').click();await sleep(300);await shot('light');
ok('ไม่มี error ในหน้าเว็บ',!errs.length,errs.join(' | '));ok('มีคลิปบันทึกจริง',(await p.evaluate(A=>fetch('/app/records?detail=1&id='+A).then(r=>r.json()),A)).some(x=>!/-08|-1430/.test(x.n)&&x.s>1000));
await url('/settings/camera/'+s.cameras[1].id);await p.click('#de');await p.click('dialog [data-y]');await sleep(900);ok('ลบกล้อง',(await cam()).cameras.length==1);
ok('go2rtc ไม่ถูกเปิดใหม่',!fs.readFileSync(D+'/camview.log','utf8').includes('เปิดใหม่'));console.log(fails?`ล้มเหลว ${fails}`:'ผ่านทั้งหมด');await b.close();process.exit(fails?1:0)})().catch(e=>{console.log('FAIL',e.message);process.exit(1)})
