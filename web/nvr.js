// ดูย้อนหลังจากเครื่องบันทึก (DVR/NVR): แถบเวลา 24 ชั่วโมง กดตรงไหนเล่นตรงนั้น
// เวลาทั้งหมดเป็นวินาทีของวันตามนาฬิกาเครื่องบันทึก
import {T,E,$,$$,icon,go,api,player,msg} from '/core.js';
import {clipBox} from '/clip.js';
const p2=n=>String(n).padStart(2,'0'),hms=s=>[s/3600,s/60%60,s%60].map(x=>p2(Math.floor(x))).join(':');
const ymd=d=>d.getFullYear()+p2(d.getMonth()+1)+p2(d.getDate()),iso=s=>`${s.slice(0,4)}-${s.slice(4,6)}-${s.slice(6)}`;

export function nvrPlay(o,c,day){
 const today=ymd(new Date());if(!/^\d{8}$/.test(day||'')||day>today)day=today;
 const shift=n=>{const d=new Date(iso(day)+'T12:00');d.setDate(d.getDate()+n);return ymd(d)};
 let segs=[],guess=false,pos=0,end=0,el=null,base=null,seen=0,stall=0,tries=0,job=0,h265=false;
 o.innerHTML=`<div class="tools day" style="margin-bottom:14px"><button id="dp" aria-label="${T('วันก่อนหน้า','Previous day')}">${icon('left')}</button><input id="dd" type="date" max="${iso(today)}" value="${iso(day)}" aria-label="${T('วันที่','Date')}"><button id="dn" aria-label="${T('วันถัดไป','Next day')}" ${day>=today?'disabled':''}>${icon('right')}</button></div>
 <div class="stage"><div class="frame" id="f"><div class="wait">${T('กำลังถามเครื่องบันทึก…','Asking the recorder…')}</div></div><div id="c2" class="stage"></div></div>`;
 const f=$('#f',o),wait=(t,spin)=>{$$('.wait',f).forEach(x=>x.remove());if(t)f.insertAdjacentHTML('afterbegin',`<div class="wait"><span class="${spin?'spin':''}">${E(t)}</span></div>`)};
 $('#dp',o).onclick=()=>go(`play/${c.id}/${shift(-1)}`);$('#dn',o).onclick=()=>go(`play/${c.id}/${shift(1)}`);
 $('#dd',o).onchange=e=>e.target.value&&go(`play/${c.id}/${e.target.value.replace(/-/g,'')}`);
 const paint=()=>{const t=$('#t',o);if(!t)return;t.textContent=hms(pos);$('.tl u',o).style.left=pos/864+'%';const r=$('.tl input',o);if(document.activeElement!=r||el)r.value=pos;$('#pp',o).innerHTML=el||job?T('หยุด','Stop'):icon('play')+T('เล่น','Play');$$('[data-h]',o).forEach(b=>b.classList.toggle('on',+b.dataset.h==Math.floor(pos/3600)))};
 const stop=()=>{job=0;base=null;if(el){try{el.ondisconnect?.()}catch{}el.remove();el=null}};
 // next หาจุดที่มีวิดีโอตั้งแต่เวลา s เป็นต้นไป
 const next=s=>{const g=segs.find(g=>g[1]>s+1);return g&&[Math.max(s,g[0]),g[1]]};
 const open=async s=>{stop();const g=next(Math.max(0,Math.floor(s)));
  if(!g){wait(T('ไม่มีวิดีโอหลังเวลานี้แล้ว','No more video after this time'));paint();return}
  [pos,end]=g;const my=job=Math.random();seen=0;stall=0;wait(T('กำลังเปิดวิดีโอ…','Opening video…'),1);paint();
  let r;try{r=await api('nvrplay',{id:c.id,day,from:pos,to:end},{quiet:1})}catch(e){if(my!=job)return;job=0;wait(msg(e.message));paint();return}
  h265=h265||r.h265;await player;if(my!=job||!o.isConnected)return;
  const v=document.createElement('video-stream');v.mode='MediaSource'in window||'ManagedMediaSource'in window?'mse':'webrtc';v.media='video,audio';v.background=true;
  v.src=new URL('/api/ws?src='+r.src,location.href);f.prepend(v);el=v;const x=$('video',v);x.controls=false;x.muted=!$('#so',o).checked;paint()};
 const timer=setInterval(()=>{ // เดินเวลาตามภาพที่เล่นจริง
  if(!o.isConnected){stop();clearInterval(timer);return}if(!el)return;
  const x=$('video',el),t=x?.currentTime||0;
  if(t>0&&t!=seen){if(base==null){base=t-pos;wait()}else if(t-seen>0)tries=0;seen=t;stall=0;pos=Math.min(86399,t-base);paint();if(pos>=end-.5)open(end+1);return}
  if(++stall<(base==null?30:16))return; // 15 วินาทียังไม่ขึ้น หรือ 8 วินาทีไม่มีภาพใหม่
  if(end-pos<20&&base!=null){open(end+1);return} // ไฟล์จริงสั้นกว่าที่เครื่องบันทึกบอกเล็กน้อย
  if(++tries<3){open(pos);return}
  tries=0;stop();wait(h265?T('วิดีโอเป็นแบบ H.265 ซึ่งเบราว์เซอร์นี้เล่นไม่ได้ ให้เปลี่ยนเครื่องบันทึกเป็น H.264','This video is H.265, which this browser cannot play. Set the recorder to H.264.'):T('เครื่องบันทึกไม่ส่งภาพช่วงนี้ ลองเลือกเวลาอื่น','The recorder sent no picture for this part. Try another time.'));paint()},500);
 api(`nvr?id=${c.id}&day=${day}`).then(r=>{
  if(!o.isConnected)return;segs=r.segs||[];const n=new Date(),nowS=n.getHours()*3600+n.getMinutes()*60+n.getSeconds();
  if(r.err){guess=true;segs=[[0,day==today?Math.max(60,nowS-60):86399]]}
  if(!segs.length){wait(T('เครื่องบันทึกไม่มีวิดีโอของกล้องนี้ในวันที่เลือก ลองเลือกวันอื่น','The recorder has no video from this camera on this day. Try another day.'));return}
  pos=guess?Math.max(0,segs[0][1]-600):Math.max(segs.at(-1)[0],segs.at(-1)[1]-600);wait(T('เลือกเวลาด้านล่างเพื่อเล่น','Pick a time below to play'));
  const has=h=>segs.some(g=>g[0]<(h+1)*3600&&g[1]>h*3600);
  $('#c2',o).innerHTML=`${guess?`<p class="note" style="margin:0"><b>${E(msg(r.err))}</b><br>${T('ยังเลือกเวลาเล่นเองได้ แต่จะไม่รู้ว่าช่วงไหนมีวิดีโอ และเวลาที่แสดงอาจคลาดเคลื่อน','You can still pick a time, but the program cannot show which parts have video, and the clock may be off.')}</p>`:''}
  <div class="tools mid"><span class="now" id="t"></span><button id="pp" class="key" style="min-width:104px"></button>${[[-60,T('ถอย 1 นาที','Back 1 min')],[-10,T('ถอย 10 วิ','Back 10 s')],[10,T('ไป 10 วิ','Forward 10 s')],[60,T('ไป 1 นาที','Forward 1 min')]].map(([n,l])=>`<button data-j="${n}">${l}</button>`).join('')}<label class="c" style="padding:0"><input type="checkbox" id="so">${T('เสียง','Sound')}</label></div>
  <div><div class="tl">${segs.map(g=>`<i style="left:${g[0]/864}%;width:${(g[1]-g[0])/864}%"></i>`).join('')}<u></u><input type="range" min="0" max="86399" step="1" aria-label="${T('เวลาของวัน','Time of day')}"></div><div class="tlh">${[0,6,12,18,24].map(h=>`<span>${p2(h)}:00</span>`).join('')}</div></div>
  <div><b>${T('ชั่วโมง','Hour')}</b><div class="hours" style="margin-bottom:0">${[...Array(24)].map((_,h)=>`<button data-h="${h}" ${has(h)?'':'disabled'}>${p2(h)}</button>`).join('')}</div></div>
  <form class="tools mid" id="jf" style="max-width:none"><label>${T('ไปที่เวลา','Go to time')} <input name="t" type="time" step="1" required></label><button>${T('เล่นจากเวลานี้','Play from here')}</button></form><div id="cut"></div>`;
  clipBox($('#cut',o),{id:c.id,day,src:'nvr',at:()=>pos});
  const seek=s=>{tries=0;open(s)};
  $('#pp',o).onclick=()=>{if(el||job){stop();wait(T('หยุดอยู่ กดเล่นเพื่อดูต่อ','Stopped. Press Play to continue.'));paint()}else seek(pos)};
  $$('[data-j]',o).forEach(b=>b.onclick=()=>{const n=+b.dataset.j;let s=Math.max(0,pos+n);if(n<0&&!segs.some(g=>g[0]<=s&&g[1]>s)){const g=segs.filter(g=>g[1]<=s).at(-1);if(g)s=Math.max(g[0],g[1]+n)}seek(s)});
  $$('[data-h]',o).forEach(b=>b.onclick=()=>seek(b.dataset.h*3600));
  $('.tl input',o).onchange=e=>seek(+e.target.value);$('.tl input',o).oninput=e=>{$('#t',o).textContent=hms(+e.target.value)};
  $('#so',o).onchange=e=>{const x=el&&$('video',el);if(x)x.muted=!e.target.checked};
  $('#jf',o).onsubmit=e=>{e.preventDefault();const[a,b,s=0]=e.target.t.value.split(':').map(Number);seek(a*3600+b*60+s)};paint()}).catch(()=>wait(T('ถามเครื่องบันทึกไม่ได้','Could not ask the recorder')));
 return{leave(){clearInterval(timer);stop()}}}
