import {T,E,$,$$,app,icon,go,store,isAdmin,canControl,api,admin,toast,submit,field,head,lang,reload,setState,msg,camLink} from '/core.js';
import {live,cam,play,plan} from '/live.js';
import {settings} from '/settings.js';
import {help} from '/help.js';

let hooks=null,polling=false,offline=false;
const root=$('#app');document.documentElement.lang=lang;
document.body.classList.toggle('light',store.get('theme')=='light');
const pages={live,cam,play,plan,settings,help};

function nav(){
 const S=app.S,cur=location.hash.split('/')[1]||'live',on=k=>k==cur||(k=='live'&&cur=='cam');
 const items=[['live',T('ดูสด','Live'),'cam'],...(canControl()?[['play',T('ย้อนหลัง','Recordings'),'play']]:[]),...(isAdmin()||S.plans?.length?[['plan',T('แผนผัง','Plan'),'map']]:[]),['settings',T('ตั้งค่า','Settings'),'gear'],['help',T('ช่วยเหลือ','Help'),'help']];
 $('nav').innerHTML=`<b class="logo">camview</b>${items.map(([k,l,i])=>`<a href="#/${k}" class="${on(k)?'on':''}" ${on(k)?'aria-current="page"':''}>${icon(i)}<span>${l}</span>${k=='settings'&&(S.update||S.feedback?.some(f=>!f.done))?'<i class="dot"></i>':''}</a>`).join('')}<div class="who">${S.anon?T('คอมเครื่องหลัก','Main computer'):E(S.me)}${S.anon?'':`<button id="out">${T('ออกจากระบบ','Log out')}</button>`}</div>`;
 if($('#out'))$('#out').onclick=logout}
export async function logout(){await api('logout',{});go('live');location.reload()}
function draw(){
 if(hooks?.leave)hooks.leave();hooks=null;$$('dialog').forEach(d=>d.close());
 const S=app.S;if(!S.me){root.innerHTML='<main class="auth"></main>';login($('main'));return}
 if(!$('nav'))root.innerHTML='<nav></nav><main></main>';
 nav();const [,k='live',...a]=location.hash.split('/').map(x=>{try{return decodeURIComponent(x)}catch{return x}}),m=$('main');
 m.innerHTML='<div id="alert" role="alert"></div><div id="page"></div>';alerts();
 if(k=='settings'&&!isAdmin())return needAdmin($('#page'));
 hooks=(pages[k]||live)($('#page'),a)||null}
function needAdmin(m){
 m.innerHTML=head(T('ตั้งค่า','Settings'));const d=document.createElement('div');d.className='box';d.style.maxWidth='460px';m.append(d);
 if(app.S.local){d.innerHTML=`<p>${T('ใส่ชื่อและรหัสผู้ดูแลเพื่อเปลี่ยนการตั้งค่า','Enter the administrator name and password to change settings.')}</p><div></div>`;login(d.lastElementChild,1)}
 else d.innerHTML=`<p>${T('เพื่อความปลอดภัย การตั้งค่าทำได้เฉพาะที่คอมเครื่องหลักเท่านั้น','For safety, settings can only be changed on the main computer.')}</p><div class="acts"><button id="o2">${T('ออกจากระบบ','Log out')}</button></div>`;
 if($('#o2'))$('#o2').onclick=logout;
 const l=document.createElement('div');l.className='tools';l.innerHTML=look();m.append(l);wireLook(l)}
export const look=()=>`<button data-theme>${document.body.classList.contains('light')?T('ใช้พื้นหลังมืด','Use dark background'):T('ใช้พื้นหลังสว่าง','Use light background')}</button><button data-lang>${lang=='en'?'ภาษาไทย':'English'}</button>`;
export function wireLook(o){$('[data-theme]',o).onclick=()=>{store.set('theme',document.body.classList.toggle('light')?'light':'dark');draw()};$('[data-lang]',o).onclick=()=>{store.set('lang',lang=='en'?'th':'en');location.reload()}}

function login(m,inside){
 const S=app.S,first=S.setup;
 if(first&&!S.local){m.innerHTML=`<h1>${T('ยังไม่ได้ตั้งค่าโปรแกรม','Not set up yet')}</h1><p>${T('เปิดโปรแกรมที่คอมเครื่องหลักเพื่อตั้งค่าครั้งแรกก่อน','Open the program on the main computer to finish the first setup.')}</p>`;return}
 m.innerHTML=`${inside?'':`<h1>${first?T('ยินดีต้อนรับสู่ camview','Welcome to camview'):T('เข้าสู่ระบบ','Log in')}</h1><p class="dim" style="margin:6px 0 20px">${first?T('ตั้งชื่อและรหัสผู้ดูแลก่อน จากนั้นจะพาไปเพิ่มกล้อง','Create the administrator account. Next we will add a camera.'):T('ใช้ชื่อและรหัสที่ผู้ดูแลให้ไว้','Use the name and password from your administrator.')}</p>`}
 <form>${field('n',T('ชื่อผู้ใช้','Username'),{more:'required autofocus autocapitalize="none"'})}${field('p',T('รหัสผ่าน','Password'),{t:'password',more:'required',hint:first?T('12 ตัวขึ้นไป มีทั้งตัวอักษรและตัวเลข จดเก็บไว้ในที่ปลอดภัย','12 or more characters with letters and numbers. Keep it somewhere safe.'):''})}${first?field('p2',T('พิมพ์รหัสอีกครั้ง','Type the password again'),{t:'password',more:'required'}):''}
 <div class="acts"><button class="key">${first?T('สร้างบัญชีและไปต่อ','Create account'):T('เข้าสู่ระบบ','Log in')}</button>${inside?'':`<button type="button" data-lang class="ghost">${lang=='en'?'ภาษาไทย':'English'}</button>`}</div>${inside?`<small class="dim">${T('ลืมรหัส: เปิดไฟล์ reset-admin.bat ในโฟลเดอร์โปรแกรม','Forgot it? Run reset-admin.bat in the program folder.')}</small>`:''}</form>`;
 if($('[data-lang]',m))$('[data-lang]',m).onclick=()=>{store.set('lang',lang=='en'?'th':'en');location.reload()};
 submit($('form',m),async f=>{if(first&&f.p.value!=f.p2.value)return toast(T('รหัสสองช่องไม่ตรงกัน','The two passwords do not match'),1);
  await api('login',{name:f.n.value.trim(),password:f.p.value});app.S=await api('state');if(first)go('settings/add');draw()})}

// แถบแจ้งเตือนด้านบน: บอกเฉพาะเรื่องที่ต้องทำอะไรสักอย่าง
function alerts(){const a=$('#alert');if(!a)return;const S=app.S,bad=S.cameras?.filter(c=>!c.online).map(c=>camLink(c.id,c.name))||[],l=[];
 if(offline)l.push(T('ติดต่อโปรแกรมไม่ได้ กำลังลองใหม่','Cannot reach the program. Retrying.'));
 else{if(bad.length)l.push(T('ติดต่อกล้องไม่ได้: ','Cameras not reachable: ')+(bad.length>4?bad.slice(0,4).join(', ')+T(` และอีก ${bad.length-4} ตัว`,` and ${bad.length-4} more`):bad.join(', '))+(isAdmin()?` · <a class="cl" href="#/settings/health">${T('ดูสาเหตุ','See why')}</a>`:''));
  if(S.diskLow)l.push(T('ที่เก็บวิดีโอใกล้เต็ม','Video storage is almost full'));if(S.saveErr)l.push(T('บันทึกการตั้งค่าลงดิสก์ไม่ได้','Cannot save settings to disk'))}
 const t=l.join(' · ');if(a.dataset.t!=t){a.dataset.t=t;a.innerHTML=t}}
addEventListener('state',e=>{const o=e.detail,n=app.S;
 if(!o||!n.me||o.me!=n.me||o.role!=n.role){if(o?.role=='admin'&&n.role!='admin')toast(T('ออกจากโหมดผู้ดูแลแล้ว เพราะไม่ได้ใช้งาน 30 นาที','Left administrator mode after 30 minutes without activity.'));return draw()}
 nav();alerts();if(hooks?.refresh?.(n,o))draw()});
addEventListener('redraw',draw);addEventListener('hashchange',e=>{const o=new URL(e.oldURL).hash.slice(2);if(!o.startsWith('cam/'))app.from=o; // ปุ่มกลับของหน้ากล้องพาไปหน้าที่กดมา
 scrollTo(0,0);if(app.S)draw()});
// closed: ปิดโปรแกรมแล้ว รอเผื่อเปิดใหม่ แล้วโหลดหน้าให้เอง
export function closed(){hooks?.leave?.();hooks=null;app.S=null;root.innerHTML=`<main class="auth"><h1>${T('ปิดโปรแกรมแล้ว','camview is closed')}</h1><p style="margin-top:10px">${T('ปิดหน้าต่างนี้ได้เลย เมื่อต้องการใช้อีก ให้เปิดไอคอน camview ที่คอมเครื่องหลัก','You can close this window. To use it again, open camview on the main computer.')}</p></main>`;
 setTimeout(()=>setInterval(async()=>{if((await fetch('/app/state').catch(()=>0)).ok)location.reload()},3000),3000)}
async function poll(){const r=await fetch('/app/state').catch(()=>0);const was=offline;offline=!(r&&r.ok);
 if(r&&r.status==403&&location.protocol=='http:')return location.reload(); // ผู้ดูแลเพิ่งเปิดบังคับ HTTPS: โหลดใหม่เพื่อไปหน้าที่เข้ารหัส
 if(offline)return alerts();const n=await r.json();if(!app.S)return;if(n.version!=app.S.version)return location.reload();
 if(!app.S.me&&!n.me)return;if(was)alerts();setState(n)}
setInterval(async()=>{if(polling||!app.S)return;polling=true;try{await poll()}finally{polling=false}},10000);
(async()=>{for(;;){try{app.S=await api('state',undefined,{quiet:1});break}catch{root.innerHTML=`<main class="auth"><p class="spin">${T('กำลังเชื่อมต่อโปรแกรม…','Connecting to the program…')}</p></main>`;await new Promise(r=>setTimeout(r,2000))}}draw()})();
