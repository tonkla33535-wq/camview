import {T,E,$,$$,app,icon,go,store,isAdmin,canControl,api,admin,toast,ask,busy,head,show,groups,dialog,field,submit,saveAs,loc,redraw,camLink} from '/core.js';
import {nvrPlay} from '/nvr.js';
import {clipBox} from '/clip.js';
let group='',from='nvr';
const capHTML=c=>`<div class="cap"><span>${E(c.name)}</span>${c.rec?`<span class="rec">${T('กำลังบันทึก','Recording')}</span>`:''}</div>`;
function tile(c){const b=document.createElement('button');b.className='tile';b.dataset.cam=c.id;b.setAttribute('aria-label',c.name);b.innerHTML=capHTML(c);show(b,c);b.onclick=()=>go('cam/'+c.id);return b}
const key=c=>[c.id,c.online,c.name,c.group,c.rec,c.hd,c.ptz].join('|');
const cols=n=>{const v=store.get('cols','auto');return v!='auto'&&+v?+v:innerWidth<=760?1:n<2?1:n<5?2:n<10?3:4};

// ดูสด
export function live(m){
 const all=app.S.cameras;
 if(!all.length){m.innerHTML=`<div class="empty">${icon('cam')}<h1>${T('ยังไม่มีกล้อง','No cameras yet')}</h1><p>${isAdmin()||app.S.local?T('เพิ่มกล้องตัวแรกได้เลย โปรแกรมจะช่วยค้นหาในเครือข่ายให้','Add your first camera. The program can search the network for you.'):T('ให้ผู้ดูแลเพิ่มกล้องที่คอมเครื่องหลัก','Ask the administrator to add cameras on the main computer.')}</p>${isAdmin()||app.S.local?`<a class="btn key" href="#/settings/add">${icon('plus')}${T('เพิ่มกล้อง','Add camera')}</a>`:''}</div>`;return{refresh:n=>n.cameras.length>0}}
 const gs=groups();if(!gs.includes(group))group='';
 const list=all.filter(c=>!group||c.group==group);
 const opt=store.get('cols','auto');
 m.innerHTML=head(T('ดูสด','Live'),'',`<span class="st" id="sum"></span><select id="cols" style="width:auto" aria-label="${T('ขนาดภาพ','Picture size')}">${[['auto',T('ขนาดอัตโนมัติ','Auto size')],[1,T('ใหญ่มาก (1 ช่อง)','Largest (1 column)')],[2,T('ใหญ่ (2 ช่อง)','Large (2 columns)')],[3,T('กลาง (3 ช่อง)','Medium (3 columns)')],[4,T('เล็ก (4 ช่อง)','Small (4 columns)')]].map(([v,l])=>`<option value="${v}" ${v==opt?'selected':''}>${l}</option>`).join('')}</select>`)
 +(gs.length?`<div class="chips"><button data-g="" class="${group?'':'on'}">${T('ทั้งหมด','All')}</button>${gs.map(g=>`<button data-g="${E(g)}" class="${g==group?'on':''}">${E(g)}</button>`).join('')}</div>`:'')+'<div class="grid"></div>';$('h1',m).classList.add('wide');
 const grid=$('.grid',m),fit=()=>grid.style.setProperty('--cols',cols(list.length));fit();
 const sum=()=>{const l=app.S.cameras,k=l.filter(c=>c.online).length,s=$('#sum',m);s.className='st'+(k<l.length?' no':'');s.textContent=T(`ใช้งานได้ ${k} จาก ${l.length} ตัว`,`${k} of ${l.length} working`)};sum();
 $('#cols',m).onchange=e=>{store.set('cols',e.target.value);fit()};
 $$('[data-g]',m).forEach(b=>b.onclick=()=>{group=b.dataset.g;redraw()});
 list.forEach(c=>grid.append(tile(c)));
 addEventListener('resize',fit);
 const ids=x=>x.map(c=>c.id+c.group).join();
 return{leave:()=>removeEventListener('resize',fit),
  // เปลี่ยนเฉพาะช่องที่ต่างไป ภาพกล้องอื่นไม่สะดุด
  refresh(n,o){if(ids(n.cameras)!=ids(o.cameras))return true;sum();for(const c of n.cameras){const p=o.cameras.find(x=>x.id==c.id);if(key(p)!=key(c))$(`[data-cam="${c.id}"]`,m)?.replaceWith(tile(c))}}}}

// หน้ากล้องเดี่ยว
export function cam(m,[id]){
 const all=app.S.cameras,i=all.findIndex(c=>c.id==id),c=all[i];if(!c){go('live');return}
 const ctl=canControl(),adm=isAdmin(),nb=d=>all[(i+d+all.length)%all.length].id;let hd=false;
 m.innerHTML=head(c.name,E(app.from||'live'),`${c.group?`<span class="dim wide">${E(c.group)}</span>`:''}${all.length>1?`<a class="btn" href="#/cam/${nb(-1)}" aria-label="${T('กล้องก่อนหน้า','Previous camera')}">${icon('left')}</a><a class="btn" href="#/cam/${nb(1)}" aria-label="${T('กล้องถัดไป','Next camera')}">${icon('right')}</a>`:''}`)
 +`<div class="stage${ctl&&c.ptz?' side':''}"><div class="frame">${c.rec?capHTML({name:'',rec:1}):''}</div>
 <div class="tools">${ctl?`<button id="snap">${icon('photo')}${T('ถ่ายภาพ','Take photo')}</button>`:''}${adm&&!c.online?`<a class="btn key" href="#/settings/health">${icon('heart')}${T('ดูสาเหตุที่ติดต่อไม่ได้','See why it is not reachable')}</a>`:''}<button id="full">${icon('full')}${T('เต็มจอ','Full screen')}</button>${c.hd?`<button id="hd" aria-pressed="false">${T('ภาพคมชัด (HD)','Sharp picture (HD)')}</button>`:''}${ctl?`<a class="btn" href="#/play/${c.id}">${icon('play')}${T('ดูย้อนหลัง','Recordings')}</a>`:''}${adm?`<button id="rec" class="${c.rec?'on':''}">${c.rec?T('หยุดบันทึก','Stop recording'):T('เริ่มบันทึก','Start recording')}</button><a class="btn" href="#/settings/camera/${c.id}">${icon('gear')}${T('ตั้งค่ากล้อง','Camera settings')}</a>`:''}</div>
 ${ctl&&c.ptz?`<div class="ctl"><div class="pad">${[['up',T('ขึ้น','Up')],['left',T('ซ้าย','Left')],['right',T('ขวา','Right')],['down',T('ลง','Down')]].map(([d,l])=>`<button data-d="${d}" aria-label="${l}">${icon(d)}</button>`).join('')}</div><div class="zoom"><button data-d="in" aria-label="${T('ซูมเข้า','Zoom in')}">${icon('plus')}</button><small>${T('ซูม','Zoom')}</small><button data-d="out" aria-label="${T('ซูมออก','Zoom out')}">${icon('minus')}</button></div><div class="pre"><small class="dim">${T('กดปุ่มค้างไว้เพื่อหมุน ปล่อยเพื่อหยุด','Hold a button to move, release to stop')}</small><div id="pre"></div></div></div>`:''}</div>`;
 const frame=$('.frame',m);show(frame,c,{sound:true});
 $('#full',m).onclick=()=>{const v=$('video',frame);if(document.fullscreenElement)document.exitFullscreen();else if(frame.requestFullscreen)frame.requestFullscreen();else v?.webkitEnterFullscreen?.()};
 if($('#hd',m))$('#hd',m).onclick=e=>{hd=!hd;e.currentTarget.classList.toggle('on',hd);e.currentTarget.setAttribute('aria-pressed',hd);show(frame,c,{hd,sound:true})};
 if($('#rec',m))$('#rec',m).onclick=e=>busy(e.currentTarget,()=>admin({action:'setRec',id,dir:c.rec?'off':'on'},c.rec?T('หยุดบันทึกแล้ว','Recording stopped'):T('เริ่มบันทึกแล้ว','Recording started')));
 if($('#snap',m))$('#snap',m).onclick=e=>busy(e.currentTarget,async()=>{const v=$('video-stream video',frame);if(!v?.videoWidth)return toast(T('รอให้ภาพขึ้นก่อนแล้วค่อยถ่าย','Wait for the picture to appear first'),1);
  const k=document.createElement('canvas');k.width=v.videoWidth;k.height=v.videoHeight;k.getContext('2d').drawImage(v,0,0);const b=await new Promise(r=>k.toBlob(r,'image/jpeg',.92));
  const path=await api('snap?id='+id,b,{type:'image/jpeg',raw:1});
  if(app.S.local)toast(T('เก็บภาพไว้ที่ ','Photo saved at ')+path);else{saveAs(b,path.split(/[\\/]/).pop());toast(T('บันทึกภาพลงเครื่องนี้แล้ว','Photo saved to this device'))}});
 const keys={ArrowUp:'up',ArrowDown:'down',ArrowLeft:'left',ArrowRight:'right','+':'in','=':'in','-':'out'};let job=null,timer,held;
 const send=d=>api('ptz',{id,dir:d});
 const stop=()=>{if(!job)return;clearTimeout(timer);const j=job;job=null;held=null;j.then(()=>send('stop'),()=>{}).catch(()=>{})};
 const start=d=>{stop();job=send(d);job.catch(()=>{});timer=setTimeout(stop,5000)};
 $$('[data-d]',m).forEach(b=>{b.onpointerdown=e=>{try{b.setPointerCapture(e.pointerId)}catch{}start(b.dataset.d)};b.onpointerup=b.onpointercancel=b.onlostpointercapture=stop;b.oncontextmenu=e=>e.preventDefault();
  b.onkeydown=e=>{if((e.key==' '||e.key=='Enter')&&!e.repeat){e.preventDefault();start(b.dataset.d)}};b.onkeyup=e=>{if(e.key==' '||e.key=='Enter')stop()}});
 const kd=e=>{const d=keys[e.key];if(!d||!c.ptz||!ctl||e.ctrlKey||e.metaKey||/INPUT|SELECT|TEXTAREA/.test(e.target.tagName))return;e.preventDefault();if(held!=d){start(d);held=d}},ku=e=>{if(keys[e.key]&&held==keys[e.key])stop()};
 addEventListener('keydown',kd);addEventListener('keyup',ku);addEventListener('blur',stop);
 if($('#pre',m))presets(id,$('#pre',m));
 return{leave(){stop();removeEventListener('keydown',kd);removeEventListener('keyup',ku);removeEventListener('blur',stop)},
  refresh:n=>{const x=n.cameras.find(c=>c.id==id);return !x||key(x)!=key(c)}}}

async function presets(id,o){
 let l;try{l=await api('presets?id='+id,undefined,{quiet:1})}catch{return}
 if(!o.isConnected)return;const adm=isAdmin();
 o.innerHTML=l.length||adm?`<div class="acts" style="margin:8px 0 0">${l.map((p,i)=>`<button data-p="${i}">${E(p.Name||p.Token)}</button>`).join('')}${adm?`<button id="pa" class="ghost">${icon('plus')}${T('จำมุมนี้','Save this view')}</button>${l.length?`<button id="pr" class="ghost">${T('ลบมุม','Remove a view')}</button>`:''}`:''}</div>`:'';
 const post=b=>api('presets',{id,...b});
 $$('[data-p]',o).forEach(b=>b.onclick=()=>busy(b,()=>post({action:'goto',token:l[b.dataset.p].Token})));
 if(!adm)return;
 $('#pa',o).onclick=()=>{const d=dialog(`<h1>${T('จำมุมกล้องนี้','Save this view')}</h1><form style="margin-top:14px">${field('n',T('ชื่อมุม','Name'),{ph:T('เช่น ประตูหน้า','e.g. Front door'),more:'required maxlength="30"'})}<div class="acts"><button class="key">${T('บันทึก','Save')}</button></div></form>`);submit($('form',d),async f=>{await post({action:'set',name:f.n.value.trim()});d.close();presets(id,o)})};
 if($('#pr',o))$('#pr',o).onclick=()=>{const d=dialog(`<h1>${T('ลบมุมไหน','Which view to remove?')}</h1><div class="acts" style="justify-content:flex-start">${l.map((p,i)=>`<button data-x="${i}" class="danger">${E(p.Name||p.Token)}</button>`).join('')}</div>`);$$('[data-x]',d).forEach(b=>b.onclick=()=>busy(b,async()=>{await post({action:'remove',token:l[b.dataset.x].Token});d.close();presets(id,o)}))}}

// ดูย้อนหลัง: เลือกกล้อง → วัน → ชั่วโมง แล้วเล่นต่อเนื่องเอง
export function play(m,[id,day]){
 const all=app.S.cameras;let c=all.find(c=>c.id==id);
 if(!all.length){m.innerHTML=head(T('ดูย้อนหลัง','Recordings'))+`<p class="dim">${T('ยังไม่มีกล้อง','No cameras yet')}</p>`;return}
 if(!c){c=all.find(x=>x.id==store.get('playCam'))||all.find(x=>x.rec)||all[0];id=c.id}store.set('playCam',id);
 m.innerHTML=head(T('ดูย้อนหลัง','Recordings'),'',`<a class="btn" href="#/cam/${id}">${icon('cam')}${T('ดูสด','Live')}</a><select id="c" style="width:auto;max-width:100%" aria-label="${T('กล้อง','Camera')}">${all.map(x=>`<option value="${x.id}" ${x.id==id?'selected':''}>${E(x.name)}</option>`).join('')}</select>`)+(c.nvr?`<div class="chips">${[['nvr',T('จากเครื่องบันทึก','From the recorder')],['pc',T('ที่บันทึกในคอม','Saved on this computer')]].map(([v,l])=>`<button data-f="${v}" class="${v==from?'on':''}">${l}</button>`).join('')}</div>`:'')+`<div id="b"><p class="spin">${T('กำลังโหลด…','Loading…')}</p></div>`;
 $$('[data-f]',m).forEach(b=>b.onclick=()=>{from=b.dataset.f;redraw()});
 $('#c',m).onchange=e=>go('play/'+e.target.value);
 if(c.nvr&&from=='nvr')return nvrPlay($('#b',m),c,day);
 const o=$('#b',m),D=s=>new Date(+s.slice(0,4),s.slice(4,6)-1,+s.slice(6,8));
 api('records?detail=1&id='+id).then(l=>{
  if(!o.isConnected)return;
  if(!l.length){o.innerHTML=`<div class="empty">${icon('play')}<h1>${T('ยังไม่มีวิดีโอของกล้องนี้','No recordings for this camera')}</h1><p>${c.rec?T('เปิดบันทึกแล้ว วิดีโอแรกจะขึ้นในไม่กี่นาที','Recording is on. The first clip appears in a few minutes.'):T('ผู้ดูแลเปิดการบันทึกได้ที่หน้ากล้อง','An administrator can turn on recording from the camera page.')}</p><a class="btn" href="#/cam/${id}">${T('ไปหน้ากล้อง','Open camera')}</a></div>`;return}
  const days=[...new Set(l.map(x=>x.n.slice(0,8)))].sort().reverse();if(!days.includes(day))day=days[0];
  const today=l.filter(x=>x.n.startsWith(day)).sort((a,b)=>a.n<b.n?-1:1);
  let hour=today.at(-1).n.slice(9,11),cur=-1;
  o.innerHTML=`<div class="chips">${days.map((d,i)=>`<button data-d="${d}" class="${d==day?'on':''}">${D(d).toLocaleDateString(loc,{weekday:'short',day:'numeric',month:'short'})}</button>`).join('')}</div>
  <div class="stage"><div class="frame"><video id="v" playsinline></video><div class="wait" id="w">${T('เลือกเวลาด้านล่างเพื่อเล่น','Pick a time below to play')}</div></div>
  <div class="tools"><button id="pv">${icon('left')}${T('คลิปก่อน','Previous')}</button><button id="nx">${T('คลิปถัดไป','Next')}${icon('right')}</button><select id="sp" style="width:auto" aria-label="${T('ความเร็ว','Speed')}">${[1,2,4,8].map(n=>`<option value="${n}">${T('เร็ว','Speed')} ${n}x</option>`).join('')}</select><a id="dl" class="btn" download hidden>${icon('save')}${T('ดาวน์โหลดคลิปนี้','Download this clip')}</a></div>
  <div><b>${T('ชั่วโมง','Hour')}</b><div class="hours">${[...Array(24)].map((_,h)=>{const s=String(h).padStart(2,'0');return`<button data-h="${s}" ${today.some(x=>x.n.slice(9,11)==s)?'':'disabled'}>${s}${today.some(x=>x.m&&x.n.slice(9,11)==s)?'<i class="mv"></i>':''}</button>`}).join('')}</div><b>${T('เวลาเริ่มคลิป','Clip start time')}</b><div class="clips" id="cl" style="margin-top:6px"></div>${today.some(x=>x.m)?`<p class="dim" style="margin:10px 0 0"><i class="mv"></i> ${T('มีการเคลื่อนไหว','Movement')} · <button id="ev" class="ghost">${T('ไปเหตุการณ์ถัดไป','Next movement')}${icon('right')}</button></p>`:''}</div><div id="cut"></div></div>`;
  const v=$('#v',o),paint=()=>{$$('[data-h]',o).forEach(b=>b.classList.toggle('on',b.dataset.h==hour));$('#cl',o).innerHTML=today.map((x,i)=>x.n.slice(9,11)==hour?`<button data-i="${i}" class="${i==cur?'on':''}">${x.n.slice(9,11)}:${x.n.slice(11,13)}${x.m?`<i class="mv" title="${T('มีการเคลื่อนไหว','Movement')}"></i>`:''}</button>`:'').join('');$$('[data-i]',o).forEach(b=>b.onclick=()=>open(+b.dataset.i));$('#pv',o).disabled=cur<1;$('#nx',o).disabled=cur>=today.length-1};
  const open=i=>{if(!today[i])return;cur=i;hour=today[i].n.slice(9,11);$('#w',o)?.remove();v.controls=true;v.src=`/rec/${id}/${today[i].n}`;v.playbackRate=v.defaultPlaybackRate=+$('#sp',o).value;v.play().catch(()=>{});const a=$('#dl',o);a.hidden=false;a.href=v.src;a.download=c.name.replace(/[\\/:*?"<>|]/g,'-')+'_'+today[i].n;paint()};
  v.onended=()=>open(cur+1);v.onerror=async()=>{const i=cur;if(!v.getAttribute('src'))return;const r=await fetch(v.src,{method:'HEAD'}).catch(()=>0);if(!o.isConnected||i!=cur)return;if(r.status==404&&today[i+1])return open(i+1); // คลิปนิ่งที่เพิ่งถูกทิ้ง: เล่นคลิปถัดไป
   toast(T('เปิดคลิปนี้ไม่ได้','Cannot play this clip'),1)};
  const st=x=>+x.n.slice(9,11)*3600+ +x.n.slice(11,13)*60+ +x.n.slice(13,15);clipBox($('#cut',o),{id,day,src:'pc',at:()=>st(today[Math.max(cur,0)])+(cur<0?0:v.currentTime)});
  if($('#ev',o))$('#ev',o).onclick=()=>{let i=today.findIndex((x,i)=>i>cur&&x.m);if(i<0)i=today.findIndex(x=>x.m);open(i)};
  $('#pv',o).onclick=()=>open(cur-1);$('#nx',o).onclick=()=>open(cur+1);$('#sp',o).onchange=e=>{v.playbackRate=v.defaultPlaybackRate=+e.target.value};
  $$('[data-h]',o).forEach(b=>b.onclick=()=>{hour=b.dataset.h;paint()});$$('[data-d]',o).forEach(b=>b.onclick=()=>go(`play/${id}/${b.dataset.d}`));paint()}).catch(()=>{});
 return{leave:()=>{const v=$('#v',m);if(v){v.pause();v.removeAttribute('src')}}}}

// แผนผังอาคาร
let planId='',edit=false;
// อุปกรณ์บนแผนผัง: กล้อง หรือเครื่องบันทึก (ออนไลน์เมื่อมีช่องที่ใช้งานได้)
const device=id=>{const S=app.S,c=S.cameras.find(c=>c.id==id);if(c)return{name:c.name,online:c.online,of:c.nvr};const r=S.nvrs?.find(r=>r.id==id);if(!r)return;const cams=S.cameras.filter(c=>c.nvr==id);return{name:r.name,nvr:true,cams,online:cams.some(c=>c.online)}};
const channels=o=>dialog(`<h1>${E(o.name)}</h1><p class="dim" style="margin-top:4px">${T('เครื่องบันทึก เลือกกล้องที่ต้องการดู','Recorder. Choose a camera to watch.')}</p><div class="list" style="max-height:55vh;overflow:auto">${o.cams.map(c=>`<div><span class="t">${camLink(c.id,c.name)}</span><span class="st ${c.online?'':'no'}">${c.online?T('ใช้งานได้','Working'):T('ติดต่อไม่ได้','Not reachable')}</span><a class="btn" href="#/cam/${c.id}">${T('ดู','Watch')}</a></div>`).join('')}</div><form method="dialog" class="acts"><button>${T('ปิด','Close')}</button></form>`);
export function plan(m){
 const S=app.S,adm=isAdmin(),P=S.plans||[],cur=P.find(p=>p.id==planId)||P[0];planId=cur?.id||'';if(!adm||!cur)edit=false;
 let pins=cur?structuredClone(cur.pins||[]):[];
 m.innerHTML=head(T('แผนผัง','Floor plan'),'',adm?`${cur?`<button id="pe" class="${edit?'on':''}">${edit?T('เลิกแก้ไข','Stop editing'):T('แก้ไขตำแหน่ง','Edit positions')}</button>`:''}<button id="pn">${icon('plus')}${T('เพิ่มแผนผัง','Add plan')}</button>`:'')
 +(P.length>1?`<div class="chips">${P.map(p=>`<button data-p="${p.id}" class="${p.id==planId?'on':''}">${E(p.name)}</button>`).join('')}</div>`:'')
 +(edit?`<div class="box"><label class="f"><span>${T('1. เลือกกล้องหรือเครื่องบันทึก','1. Choose a camera or recorder')}</span><select id="pc">${[[T('กล้อง','Cameras'),S.cameras],[T('เครื่องบันทึก DVR/NVR','DVR/NVR recorders'),S.nvrs||[]]].map(([l,a])=>a.length?`<optgroup label="${l}">${a.map(c=>`<option value="${c.id}">${E(c.name)}</option>`).join('')}</optgroup>`:'').join('')}</select></label><p>${T('2. แตะบนภาพตรงจุดที่อุปกรณ์อยู่ (แตะที่สัญลักษณ์เพื่อเอาออก)','2. Tap the plan where the device is. Tap a symbol to remove it.')}</p><div class="acts"><button id="ps" class="key">${T('บันทึกตำแหน่ง','Save positions')}</button><button id="pd" class="danger">${T('ลบแผนผังนี้','Delete this plan')}</button></div></div>`:'')
 +(cur?`<div class="plan${edit||store.get('planNames')=='1'?' names':''}${store.get('planWires')=='0'?' nowires':''}"><img src="/plan/${cur.id}" alt="${E(cur.name)}"></div><div class="legend"><span><i class="pin">${icon('cctv')}</i>${T('กล้อง','Camera')}</span><span><i class="pin nvr">${icon('nvr')}</i>${T('เครื่องบันทึก','Recorder')}</span><span><i class="pin no">${icon('cctv')}</i>${T('สีแดง = ติดต่อไม่ได้','Red = not reachable')}</span>${edit?'':`<label class="c"><input type="checkbox" id="pl" ${store.get('planNames')=='1'?'checked':''}> ${T('แสดงชื่อทั้งหมด','Show all names')}</label>`}${S.nvrs?.length?`<label class="c"><input type="checkbox" id="pw" ${store.get('planWires')=='0'?'':'checked'}> ${T('แสดงเส้นเชื่อมเครื่องบันทึก','Show recorder lines')}</label>`:''}</div>`:`<div class="empty">${icon('map')}<h1>${T('ยังไม่มีแผนผัง','No floor plan yet')}</h1><p>${T('ใส่ภาพแปลนอาคาร แล้ววางกล้องลงไป จะกดดูกล้องจากตำแหน่งจริงได้','Upload a picture of the building and place cameras on it, then open cameras by location.')}</p></div>`);
 const w=$('.plan',m),paint=()=>{if(!w)return;$$('.pin,.wires',w).forEach(x=>x.remove());
  // เส้นจากเครื่องบันทึกไปกล้องแต่ละช่องที่วางอยู่บนแผนผังเดียวกัน
  const at=Object.fromEntries(pins.map(p=>[p.Cam,p])),lines=pins.map(p=>[p,device(p.Cam)]).filter(([p,o])=>o?.of&&at[o.of]&&device(o.of)).map(([p,o])=>{const r=at[o.of],d=`x1="${r.X*100}" y1="${r.Y*100}" x2="${p.X*100}" y2="${p.Y*100}"`;return`<g data-a="${o.of}" data-b="${p.Cam}" class="${o.online?'':'no'}"><line class="edge" ${d}/><line ${d}/></g>`}).join('');
  if(lines)w.insertAdjacentHTML('beforeend',`<svg class="wires" viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">${lines}</svg>`);
  // ชี้ที่อุปกรณ์: เน้นเส้นและชื่อของเครือเดียวกัน
  const focus=id=>{const g=$$('.wires g',w),mine=g.filter(x=>x.dataset.a==id||x.dataset.b==id);g.forEach(x=>x.classList.toggle('dim',!!id&&mine.length>0&&!mine.includes(x)));const near=new Set(mine.flatMap(x=>[x.dataset.a,x.dataset.b]));$$('.pin',w).forEach(x=>x.classList.toggle('near',!!id&&near.has(x.dataset.id)))};
  pins.forEach((p,i)=>{const o=device(p.Cam);if(!o)return;const b=document.createElement('button');b.className='pin'+(o.nvr?' nvr':'')+(o.online?'':' no');b.style.left=p.X*100+'%';b.style.top=p.Y*100+'%';b.innerHTML=`${icon(o.nvr?'nvr':'cctv')}<span>${E(o.name)}</span>`;b.setAttribute('aria-label',(o.nvr?T('เครื่องบันทึก ','Recorder '):T('กล้อง ','Camera '))+o.name+(o.online?'':T(' ติดต่อไม่ได้',' not reachable')));b.dataset.id=p.Cam;b.onpointerenter=b.onfocus=()=>focus(p.Cam);b.onpointerleave=b.onblur=()=>focus('');b.onclick=e=>{e.stopPropagation();if(edit){pins.splice(i,1);paint()}else if(o.nvr)channels(o);else go('cam/'+p.Cam)};w.append(b)})};paint();
 $$('[data-p]',m).forEach(b=>b.onclick=()=>{planId=b.dataset.p;edit=false;redraw()});
 for(const[i,k,c,on]of[['#pl','planNames','names',true],['#pw','planWires','nowires',false]])if($(i,m))$(i,m).onchange=e=>{store.set(k,e.target.checked?'1':'0');w.classList.toggle(c,e.target.checked==on)};
 if($('#pe',m))$('#pe',m).onclick=()=>{edit=!edit;redraw()};
 if(edit){$('img',w).onclick=e=>{const r=e.target.getBoundingClientRect(),id=$('#pc',m).value;if(!id)return;pins=pins.filter(p=>p.Cam!=id);pins.push({Cam:id,X:+((e.clientX-r.left)/r.width).toFixed(4),Y:+((e.clientY-r.top)/r.height).toFixed(4)});paint();
  // เลือกตัวถัดไปที่ยังไม่ได้วางให้ วางหลายตัวต่อกันได้เลย
  const l=$('#pc',m),n=[...l.options].slice(l.selectedIndex+1).find(o=>!pins.some(p=>p.Cam==o.value));if(n)l.value=n.value};
  $('#ps',m).onclick=e=>busy(e.currentTarget,async()=>{edit=false;await admin({action:'setPins',id:planId,pins},T('บันทึกแล้ว','Saved'));redraw()});
  $('#pd',m).onclick=async()=>{if(await ask(T('ลบแผนผังนี้?','Delete this plan?'),T('ภาพและตำแหน่งกล้องบนแผนผังจะหายไป ตัวกล้องยังอยู่','The picture and camera positions are removed. The cameras stay.'),T('ลบ','Delete'),1)){edit=false;await admin({action:'delPlan',id:planId});redraw()}}}
 if($('#pn',m))$('#pn',m).onclick=()=>{const d=dialog(`<h1>${T('เพิ่มแผนผัง','Add plan')}</h1><form style="margin-top:14px">${field('n',T('ชื่อ','Name'),{ph:T('เช่น ตึก A ชั้น 1','e.g. Building A, floor 1'),more:'required maxlength="60"'})}${field('p',T('ภาพแปลน','Plan picture'),{t:'file',hint:T('ไฟล์ PNG หรือ JPG ไม่เกิน 6 MB','PNG or JPG, up to 6 MB'),more:'required accept="image/png,image/jpeg"'})}<div class="acts"><button class="key">${T('เพิ่ม','Add')}</button></div></form>`);
  submit($('form',d),async f=>{const x=f.p.files[0];planId=(await api('planupload?name='+encodeURIComponent(f.n.value.trim()),x,{type:x.type,raw:1})).id;d.close();app.S=await api('state');edit=true;redraw()})};
 return{refresh:(n,o)=>!edit&&n.cameras.map(key).join()!=o.cameras.map(key).join()}}
