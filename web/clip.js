// ตัดช่วงเวลาเป็นไฟล์เดียว ใช้ได้ทั้งวิดีโอในคอมและจากเครื่องบันทึก
import {T,E,$,api,msg,size,submit,busy,icon} from '/core.js';
const p2=n=>String(n).padStart(2,'0'),hms=s=>[s/3600,s/60%60,s%60].map(x=>p2(Math.floor(x))).join(':');
const sec=v=>{const[a,b,s=0]=v.split(':').map(Number);return a*3600+b*60+s};
const jobs={}; // งานล่าสุดของแต่ละกล้อง เปิดหน้าอื่นแล้วกลับมาต้องยังเห็นไฟล์
// clipBox: at() คืนวินาทีของวันที่กำลังดูอยู่ (ใช้กับปุ่ม "ใช้เวลาที่ดูอยู่")
export function clipBox(o,{id,day,src,at}){
 const n=Math.min(86339,Math.max(0,Math.floor(at())));const key=src+id;let job=jobs[key]||null,timer;
 o.innerHTML=`<details class="box cut"><summary>${T('ตัดคลิปเก็บเป็นไฟล์','Save part of the video as a file')}</summary><form style="max-width:none"><div class="tools mid">
 ${[['a',T('เริ่ม','Start'),n],['b',T('จบ','End'),n+60]].map(([k,l,v])=>`<label>${l}&nbsp; <input name="${k}" type="time" step="1" required value="${hms(v)}"></label><button type="button" data-now="${k}">${T('ใช้เวลาที่ดูอยู่','Use current time')}</button>`).join('')}<button class="key">${T('ตัดคลิป','Save clip')}</button></div></form>
 <p class="dim" style="margin:10px 0 0">${src=='nvr'?T('ใช้เวลาเท่าความยาวของคลิป ครั้งละไม่เกิน 30 นาที','Takes as long as the clip itself. 30 minutes at most.'):T('ได้ไฟล์เดียวครั้งละไม่เกิน 2 ชั่วโมง คุณภาพเท่าต้นฉบับ','One file, 2 hours at most, in the original quality.')}</p><div class="res" aria-live="polite"></div></details>`;
 const r=$('.res',o),f=$('form',o);
 o.querySelectorAll('[data-now]').forEach(b=>b.onclick=()=>{f[b.dataset.now].value=hms(Math.max(0,Math.floor(at())))});
 const poll=async()=>{if(!o.isConnected||!job)return;let d;try{d=await api('clip?job='+job,undefined,{quiet:1})}catch(e){r.innerHTML=`<p class="no">${E(msg(e.message))}</p>`;job=null;delete jobs[key];return}
  if(!o.isConnected)return;
  if(d.state=='work'){if(!$('.meter',r)){r.innerHTML=`<div class="meter" style="margin-top:14px"><i></i></div><p class="tools mid"><span class="spin"></span><button type="button">${T('ยกเลิก','Cancel')}</button></p>`;$('button',r).onclick=e=>busy(e.currentTarget,()=>api('clip',{cancel:job}))}$('.meter i',r).style.width=d.pct+'%';$('.spin',r).textContent=T(`กำลังตัด ${d.pct}%`,`Saving ${d.pct}%`);timer=setTimeout(poll,700);return}
  if(d.state=='error'){r.innerHTML=`<p class="no" style="margin-top:12px">${E(msg(d.err))}</p>`;job=null;delete jobs[key];return}
  r.innerHTML=`<p class="tools mid" style="margin:14px 0 6px"><a class="btn key" href="/app/clip?job=${job}&get=1" download="${E(d.name)}">${icon('save')}${T('ดาวน์โหลด','Download')} (${E(size(Math.max(d.size,1e6)))})</a><span>${E(d.name)}</span></p>${d.note?`<p class="no">${E(msg(d.note))}</p>`:''}<p class="dim" style="max-width:none;overflow-wrap:anywhere">${T('ดาวน์โหลดได้ภายใน 1 ชั่วโมง รหัสตรวจไฟล์ (SHA-256) ถูกจดไว้ในประวัติ ใช้ยืนยันว่าไฟล์ไม่ถูกแก้','Available for 1 hour. The file fingerprint (SHA-256) is kept in History and proves the file was not changed.')}<br><small>${E(d.sha)}</small></p>`};
 submit(f,async()=>{clearTimeout(timer);job=null;delete jobs[key];r.innerHTML='';const x=await api('clip',{id,day,src,from:sec(f.a.value),to:sec(f.b.value)});job=jobs[key]=x.job;poll()});
 if(job){$('details',o).open=true;poll()}
}
