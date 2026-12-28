// ส่วนกลางที่ทุกหน้าใช้ร่วมกัน: ภาษา เรียกเซิร์ฟเวอร์ ข้อความแจ้ง กล่องยืนยัน ไอคอน
import {tr,lang,loc} from '/i18n.js';
export {lang,loc};
export const T=(th,en)=>lang=='en'?en:th;          // ข้อความในหน้าเว็บ: เขียนสองภาษาคู่กัน
export const msg=s=>lang=='en'?tr(String(s).trim()):String(s).trim(); // ข้อความจากเซิร์ฟเวอร์ (ไทย)
export const E=s=>String(s??'').replace(/[&<>"']/g,c=>'&#'+c.charCodeAt(0)+';');
export const $=(s,r=document)=>r.querySelector(s), $$=(s,r=document)=>[...r.querySelectorAll(s)];
export const app={S:null};
export const isAdmin=()=>app.S?.role=='admin', canControl=()=>app.S&&app.S.role!='viewer';
export const go=h=>{location.hash='#/'+h};
export const store={get:(k,d)=>{try{return localStorage[k]??d}catch{return d}},set:(k,v)=>{try{localStorage[k]=v}catch{}}};

const P={chart:'M4 20h16M7 20v-6M12 20V5M17 20v-9',cctv:'M3 8l13-4 2 6-13 4zM18 10l3-1M8 13l1 4H4M4 14v6',nvr:'M3 6h18v12H3zM3 13h18M7 15.5h.01M11 15.5h6M7 9.5h10',cam:'M15 10l5-3v10l-5-3M3 6h12v12H3z',play:'M12 7v5l3 2M3 12a9 9 0 1 0 3-6.7M3 4v4h4',map:'M9 4 3 6v14l6-2 6 2 6-2V4l-6 2zM9 4v14M15 6v14',gear:'M4 7h9M17 7h3M4 17h3M11 17h9M15 4.5v5M9 14.5v5',help:'M9 9a3 3 0 1 1 4 2.8c-.7.3-1 .8-1 1.7M12 17v.01M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18z',
 left:'M15 5l-7 7 7 7',right:'M9 5l7 7-7 7',up:'M5 15l7-7 7 7',down:'M5 9l7 7 7-7',plus:'M12 5v14M5 12h14',minus:'M5 12h14',photo:'M4 8h3l2-3h6l2 3h3v11H4zM12 16.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7z',power:'M12 3v9M6.5 7a8 8 0 1 0 11 0',full:'M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5',
 user:'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21c0-4 4-6 8-6s8 2 8 6',disk:'M4 6c0-3 16-3 16 0v12c0 3-16 3-16 0zM4 6c0 3 16 3 16 0M4 12c0 3 16 3 16 0',bell:'M6 17V11a6 6 0 1 1 12 0v6l2 1H4zM10 21h4',sync:'M20 11a8 8 0 0 0-14-4L4 9M4 4v5h5M4 13a8 8 0 0 0 14 4l2-2M20 20v-5h-5',box:'M3 7h18v10H3zM7 12h.01M11 12h6',heart:'M3 12h4l3-7 4 14 3-7h4',list:'M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01',save:'M12 4v11M7 11l5 5 5-5M4 20h16',phone:'M7 3h10v18H7zM11 18h2',chat:'M4 5h16v11H9l-5 4z'};
export const icon=n=>`<svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="${P[n]}"/></svg>`;

export class Shown extends Error{} // แจ้งผู้ใช้ไปแล้ว ไม่ต้องแจ้งซ้ำ
addEventListener('unhandledrejection',e=>{if(e.reason instanceof Shown)e.preventDefault()});
export function toast(text,bad){const d=document.createElement('div');if(bad)d.className='no';d.textContent=text;$('#toast').replaceChildren(d);setTimeout(()=>d.remove(),bad?8000:4000)}
// api: ส่งคำขอ ถ้าผิดพลาดจะแจ้งบนจอ (quiet=โยนข้อความให้ผู้เรียกจัดการ)
export async function api(path,body,{quiet,type,raw}={}){
 let r;const fail=t=>{if(quiet)throw new Error(t);toast(t,1);throw new Shown(t)};
 try{r=await fetch('/app/'+path,body===undefined?undefined:{method:'POST',headers:{'Content-Type':type||'application/json'},body:raw?body:JSON.stringify(body)})}
 catch{return fail(T('ติดต่อโปรแกรมไม่ได้ ตรวจว่าคอมเครื่องหลักเปิดอยู่','Cannot reach the program. Check that the main computer is on.'))}
 if(!r.ok)return fail(msg(await r.text()));
 return r.json()}
export const redraw=()=>dispatchEvent(new Event('redraw'));
export async function reload(){setState(await api('state'))}
export function setState(n){const o=app.S;app.S=n;dispatchEvent(new CustomEvent('state',{detail:o}))}
export const admin=async(b,done)=>{const r=await api('admin',b);await reload();if(done)toast(done);return r};

export function dialog(html){const d=document.createElement('dialog');d.innerHTML=html;document.body.append(d);d.onclose=()=>d.remove();d.showModal();return d}
export const ask=(title,text,ok,danger)=>new Promise(done=>{let v=false;const d=dialog(`<h1>${E(title)}</h1><p style="margin-top:10px">${E(text)}</p><div class="acts"><button data-n>${T('ยกเลิก','Cancel')}</button><button data-y class="${danger?'danger':'key'}">${E(ok)}</button></div>`);
 $('[data-n]',d).onclick=()=>d.close();$('[data-y]',d).onclick=()=>{v=true;d.close()};d.addEventListener('close',()=>done(v))});

export const field=(n,l,{v='',t='text',hint='',ph='',more=''}={})=>`<label class="f"><span>${E(l)}</span><input name="${n}" type="${t}" value="${E(v)}" placeholder="${E(ph)}" autocomplete="${t=='password'?'new-password':'off'}" ${more}>${hint?`<small>${E(hint)}</small>`:''}</label>`;
export const check=(n,l,on)=>`<label class="c"><input type="checkbox" name="${n}" ${on?'checked':''}> <span>${E(l)}</span></label>`;
export const head=(t,back,extra='')=>`<div class="head">${back?`<a class="btn ghost" href="#/${back}" aria-label="${T('กลับ','Back')}">${icon('left')}</a>`:''}<h1>${E(t)}</h1><span class="sp"></span>${extra}</div>`;
// busy: กันกดซ้ำและบอกว่ากำลังทำงาน
export async function busy(b,f){if(b.disabled)return;b.disabled=true;b.classList.add('spin');try{return await f()}finally{b.disabled=false;b.classList.remove('spin')}}
export const submit=(f,fn)=>{f.onsubmit=e=>{e.preventDefault();busy(e.submitter||$('button',f),()=>fn(f))}};
export const size=b=>b>=1e9?(b/1e9).toFixed(1)+' GB':(b/1e6).toFixed(0)+' MB';
export const when=t=>new Date(t).toLocaleString(loc,{dateStyle:'medium',timeStyle:'short'});
export function saveAs(blob,name){const a=document.createElement('a');a.href=URL.createObjectURL(blob);a.download=name;a.click();setTimeout(()=>URL.revokeObjectURL(a.href),9000)}
// camLink ชื่อกล้องที่กดแล้วไปหน้ากล้อง (กล้องที่ถูกลบแล้วเหลือแค่ชื่อ)
export const camLink=(id,name)=>{const c=app.S.cameras?.find(c=>id?c.id==id:c.name==name);return c?`<a class="cl" href="#/cam/${c.id}">${E(name||c.name)}</a>`:E(name)};
export const groups=()=>[...new Set(app.S.cameras.map(c=>c.group).filter(Boolean))];

// ---- ภาพสด ----
export const player=(async()=>{for(let i=0;;i++){try{await import('/video-stream.js'+(i?'?r='+i:''));return}catch{await new Promise(r=>setTimeout(r,2000))}}})();
const lastSeen=c=>c.last?T('ภาพล่าสุด ','Last picture ')+when(c.last*1000):T('ยังไม่มีภาพ','No picture yet');
// show ใส่ภาพของกล้องลงในกรอบ (สด หรือภาพล่าสุดเมื่อกล้องหลุด)
export function show(box,c,{hd,sound}={}){
 $$('video-stream,video,.wait,.off',box).forEach(x=>{try{x.ondisconnect?.()}catch{}x.remove()});
 if(!c.online){box.insertAdjacentHTML('afterbegin',`${c.last?`<video muted playsinline preload="auto" src="/last/${c.id}#t=0.001"></video>`:''}<div class="off"><span>${T('ติดต่อกล้องไม่ได้','Camera not reachable')} · ${E(lastSeen(c))}</span></div>`);return}
 const w=document.createElement('div');w.className='wait';w.innerHTML=`<span class="spin">${T('กำลังเปิดภาพ…','Opening picture…')}</span>`;box.prepend(w);
 const slow=setTimeout(()=>{if(w.isConnected)w.textContent=T('ภาพยังไม่ขึ้น กำลังลองใหม่ให้อัตโนมัติ','No picture yet. Still trying.')},15000);
 player.then(()=>{if(!w.isConnected)return;const v=document.createElement('video-stream');v.mode='webrtc,mse,mjpeg';v.media=sound?'video,audio':'video';
  v.src=new URL('/api/ws?src='+c.id+(hd?'_hd':''),location.href);box.prepend(v);const el=$('video',v);if(el){el.controls=false;el.muted=true}
  for(const n of['playing','timeupdate'])v.addEventListener(n,()=>{clearTimeout(slow);w.remove()},{capture:true,once:true})})}
