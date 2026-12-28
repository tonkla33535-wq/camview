// แผนพื้นที่: แต่ละกล้องใช้วันละเท่าไหร่ เก็บ N วันต้องมีเท่าไหร่ พอไหม และเพิ่มพื้นที่ด้วยอะไร
import {T,E,$,$$,app,api,admin,ask,busy,head,store,toast,redraw,camLink} from '/core.js';
const DAY=.0108;                    // kbps → GB ต่อวัน (86400 วินาที ÷ 8 ÷ 1,000,000)
const CARDS=[32,64,128,256,512,1024],DISKS=[500,1000,2000,4000,6000,8000,12000,16000,20000];
const gb=n=>n>=1000?+(n/1000).toFixed(1)+' TB':(n<10?n.toFixed(1):Math.ceil(n))+' GB';
const pick=(l,n)=>l.find(x=>x*.93>=n);  // ความจุจริงน้อยกว่าที่เขียนบนกล่องประมาณ 7%

export async function space(m){
 m.innerHTML=head(T('แผนพื้นที่เก็บวิดีโอ','Storage planner'),'settings')+`<div id="b"><p class="spin">${T('กำลังคำนวณ…','Calculating…')}</p></div>`;
 const o=$('#b',m),[fl,st,s]=await Promise.all([api('fleet'),api('storage'),api('settings')]);if(!o.isConnected)return;
 const cams=app.S.cameras,F=Object.fromEntries(fl.cams.map(c=>[c.ID,c])),B=Object.fromEntries((fl.baseline||[]).map(c=>[c.ID,c])),U=Object.fromEntries(st.cams.map(c=>[c.id,c]));
 // ค่าต่อวันของแต่ละกล้อง: วัดจากไฟล์จริง > ค่าที่ตั้งในกล้อง > ค่าเฉลี่ยของกล้องตัวอื่น
 const est=(list,get,dflt)=>{const l=list.map(c=>({c,...get(c)})),known=l.filter(x=>x.d>0),avg=known.length?known.reduce((a,x)=>a+x.d,0)/known.length:dflt*DAY;return l.map(x=>x.d>0?x:{...x,d:avg,how:'guess'})};
 const kb=(c,k)=>F[c.id]?.[k]||B[c.id]?.[k]||0;
 const pc=est(cams.filter(c=>c.rec||!c.nvr),c=>U[c.id]?.perDay?{d:U[c.id].perDay/1e9,how:'real'}:{d:kb(c,'SubKbps')*DAY,how:'set'},512);
 const card=est(cams.filter(c=>!c.nvr),c=>({d:kb(c,'MainKbps')*DAY,how:'set'}),2048);
 const HOW={real:T('วัดจากวิดีโอจริง','measured'),set:T('จากค่าที่ตั้งในกล้อง','from camera settings'),guess:T('ประมาณ (ยังอ่านค่าจากกล้องไม่ได้)','estimate (camera not readable yet)')};
 if(!pc.length){o.innerHTML=`<p class="dim">${cams.length?T('กล้องทุกตัวมาจากเครื่องบันทึก วิดีโอเก็บในเครื่องบันทึก ไม่ใช้พื้นที่คอม','All cameras belong to a recorder. Video is kept there and uses no space on this computer.'):T('ยังไม่มีกล้อง','No cameras yet')}</p>`;return}
 const paint=()=>{
  const N=Math.min(365,Math.max(1,+store.get('planDays',30)||30)),rec=pc.filter(x=>x.c.rec),use=rec.length?rec:pc,day=use.reduce((a,x)=>a+x.d,0),need=day*N;
  const capGB=s.CapGB*1.073741824,have=(s.Free+s.Used)/1e9,room=Math.max(0,have-Math.max(10,s.Total/1e9*.05)),known=s.Total>0,enough=room>=need*1.1;
  const nowDays=Math.min(s.KeepDays,Math.floor(Math.min(capGB,known?room:capGB)/day)),disk=pick(DISKS,need*1.2),set=Math.ceil(need*1.1/1.073741824);
  const done=s.KeepDays>=N&&s.CapGB>=set;
  o.innerHTML=`<div class="chips">${[7,15,30,60,90].map(n=>`<button data-n="${n}" class="${n==N?'on':''}">${n} ${T('วัน','days')}</button>`).join('')}</div>
  <div class="box"><h2>${T('บันทึกลงคอมเครื่องนี้','Recording on this computer')}</h2>
   <div class="figs"><div><small>${T('ใช้ต่อวัน','Per day')}</small><b>${gb(day)}</b></div><div><small>${T(`เก็บ ${N} วันต้องมี`,`${N} days needs`)}</small><b>${gb(need)}</b></div>${known?`<div><small>${T('ไดรฟ์นี้ใช้ได้','Usable on this drive')}</small><b class="${enough?'ok':'no'}">${gb(room)}</b></div>`:''}</div>
   <p class="dim">${rec.length?T(`คิดจากกล้องที่เปิดบันทึก ${rec.length} ตัว`,`Based on ${rec.length} cameras with recording on`):T(`ยังไม่ได้เปิดบันทึก คิดเผื่อครบทุกกล้อง ${pc.length} ตัว${pc.length<cams.length?' (ไม่รวมกล้องของเครื่องบันทึก)':''}`,`Recording is off. Assumes all ${pc.length} cameras${pc.length<cams.length?' (recorder cameras not included)':''}.`)}</p>
   ${known?`<p class="note"><b class="${enough?'ok':'no'}">${enough?T(`พื้นที่พอสำหรับ ${N} วัน`,`Enough space for ${N} days`):T(`พื้นที่ไม่พอ ขาดอีกประมาณ ${gb(need*1.1-room)}`,`Not enough space, about ${gb(need*1.1-room)} short`)}</b><br>${rec.length?T(`ตอนนี้ตั้งไว้ ${s.KeepDays} วัน ไม่เกิน ${s.CapGB} GB จึงเก็บได้จริงประมาณ ${nowDays} วัน`,`Now set to ${s.KeepDays} days and at most ${s.CapGB} GB, which keeps about ${nowDays} days`):T('เปิดบันทึกได้ที่หน้า การบันทึกวิดีโอ','Turn recording on from the Recording page')}</p>`:''}
   <div class="acts">${known&&enough&&!done?`<button id="set" class="key">${T(`ตั้งให้เก็บ ${N} วัน`,`Keep ${N} days`)}</button>`:''}<a class="btn" href="#/settings/record">${T('ไปหน้าการบันทึกวิดีโอ','Open recording page')}</a></div>
   <details ${known&&!enough?'open':''}><summary>${T('วิธีเพิ่มพื้นที่ในคอม','How to add space on the computer')}</summary><ol>
    <li>${disk?T(`ใช้ฮาร์ดดิสก์ขนาด <b>${gb(disk)}</b> ขึ้นไป แบบ USB ต่อภายนอกติดตั้งง่ายที่สุด ถ้าใส่ในเครื่อง เลือกรุ่นสำหรับกล้องวงจรปิด (เช่น WD Purple หรือ Seagate SkyHawk) เพราะทนการบันทึกตลอดเวลา`,`Use a <b>${gb(disk)}</b> or larger hard disk. An external USB drive is easiest. For an internal one choose a surveillance model (such as WD Purple or Seagate SkyHawk), made for constant recording.`):T('ต้องใช้ฮาร์ดดิสก์หลายลูก หรือลดจำนวนวัน','You need several hard disks, or fewer days.')}</li>
    <li>${T('ต่อกับคอมเครื่องนี้ แล้วดูว่าขึ้นเป็นไดรฟ์อะไร เช่น D:','Connect it to this computer and note its drive letter, e.g. D:')}</li>
    <li>${T('เปิดหน้า การบันทึกวิดีโอ → เปลี่ยนที่เก็บ ใส่ เช่น','Open Recording → Change location and enter, e.g.')} <b>D:\\CameraRec</b></li>
    <li>${T('กลับมาหน้านี้ แล้วกดปุ่มตั้งให้เก็บตามจำนวนวัน','Come back to this page and press the button to keep that many days')}</li></ol></details></div>
  ${card.length?`<div class="box"><h2>${T('การ์ดในกล้อง','Memory cards in cameras')}</h2><p class="dim">${T('การ์ดเก็บภาพละเอียด จึงใช้พื้นที่มากกว่าในคอม','Cards keep the sharp picture, so they need more space than the computer.')}</p>
   <div class="list">${card.map(({c,d,how})=>{const n=d*N,sz=F[c.id]?.CardGB||0,dd=sz?Math.floor(sz*.93/d):0,best=pick(CARDS,n);return`<div><span class="t"><b>${camLink(c.id,c.name)}</b><small>${T('วันละ','Per day')} ${gb(d)} · ${N} ${T('วัน','days')} <b>${gb(n)}</b> · ${HOW[how]}</small><small>${best&&best<=256?T(`แนะนำการ์ด ${best} GB`,`Suggested card: ${best} GB`):T(`การ์ด 256 GB เก็บได้ ~${Math.floor(256*.93/d)} วัน${best?` ถ้าจะให้ครบต้องใช้ ${best>1000?'1 TB':best+' GB'}`:''} แต่กล้องหลายรุ่นรับได้ไม่เกิน 256 GB ดูทางเลือกด้านล่าง`,`A 256 GB card keeps about ${Math.floor(256*.93/d)} days.${best?` All ${N} days needs ${best>1000?'1 TB':best+' GB'}.`:''} Many cameras accept 256 GB at most. See the options below.`)}</small>${dd?`<small class="${dd>=N?'ok':'no'}">${T(`การ์ดที่ใส่อยู่เก็บได้ ~${dd} วัน`,`The current card holds about ${dd} days`)}</small>`:''}</span><label class="cs"><small>${T('การ์ดที่ใส่อยู่ (GB)','Card fitted (GB)')}</small><input type="number" min="0" data-g="${c.id}" value="${sz||''}"></label></div>`}).join('')}</div>
   <details><summary>${T('ถ้าการ์ดไม่พอทำอย่างไร','If a card is too small')}</summary><ol>
    <li>${T('เปลี่ยนเป็นการ์ด microSD ที่ใหญ่ขึ้น เลือกรุ่นทนทาน (High Endurance) และดูสเปกกล้องก่อนว่ารับได้สูงสุดกี่ GB','Fit a larger microSD card. Choose a High Endurance model and check the largest size your camera accepts.')}</li>
    <li>${T('ใส่การ์ดแล้วฟอร์แมตในแอปของกล้อง (วิดีโอเดิมในการ์ดจะถูกลบ)','Format it in the camera app after fitting it. This erases anything on the card.')}</li>
    <li>${T('ตั้งให้กล้องบันทึกเฉพาะตอนมีการเคลื่อนไหว จะเก็บได้นานขึ้นมาก','Set the camera to record only on motion. It then keeps much more.')}</li>
    <li>${T('หรือลดอัตราบิต (bitrate) ของภาพละเอียดในแอปกล้อง ลดครึ่งหนึ่ง เก็บได้นานขึ้นเท่าตัว แต่ภาพคมชัดน้อยลง','Or lower the bitrate of the main video in the camera app. Half the bitrate keeps twice as long, with a softer picture.')}</li>
    <li>${T('หรือบันทึกลงคอมด้วยโปรแกรมนี้ ซึ่งเพิ่มพื้นที่ง่ายกว่า','Or record on the computer with this program, where space is easier to add.')}</li></ol></details></div>`:''}
  <div class="box"><h2>${T('รายละเอียดที่บันทึกลงคอม','Details for this computer')}</h2><div class="scroll"><table><tr><th>${T('กล้อง','Camera')}</th><th>${T('ใช้ต่อวัน','Per day')}</th><th>${N} ${T('วัน','days')}</th><th>${T('ใช้อยู่ตอนนี้','Used now')}</th><th>${T('ที่มาของตัวเลข','Source')}</th></tr>${pc.map(({c,d,how})=>`<tr><td>${camLink(c.id,c.name)}${c.rec?'':` <small class="dim">${T('(ไม่ได้บันทึก)','(not recording)')}</small>`}</td><td>${gb(d)}</td><td>${gb(d*N)}</td><td>${U[c.id]?gb(U[c.id].bytes/1e9):'-'}</td><td class="dim">${HOW[how]}</td></tr>`).join('')}</table></div>
  <p class="dim" style="margin-top:12px">${T('ตัวเลขที่มาจากค่าที่ตั้งในกล้องคิดจากอัตราบิตสูงสุดและบันทึกตลอด 24 ชั่วโมง การใช้จริงมักน้อยกว่านี้ เมื่อเปิดบันทึกไว้สักพัก โปรแกรมจะเปลี่ยนไปใช้ค่าที่วัดจริง','Figures from camera settings assume the maximum bitrate and 24-hour recording, so real use is usually lower. After recording for a while the program uses measured values.')}</p></div>`;
  $$('[data-n]',o).forEach(b=>b.onclick=()=>{store.set('planDays',b.dataset.n);paint()});
  $$('[data-g]',o).forEach(i=>i.onchange=async()=>{const v=Math.max(0,+i.value||0);await admin({action:'setCard',id:i.dataset.g,num:v},T('บันทึกแล้ว','Saved'));if(F[i.dataset.g])F[i.dataset.g].CardGB=v;paint()});
  if($('#set',o))$('#set',o).onclick=async e=>{const b=e.currentTarget,cap=Math.max(set,s.CapGB);if(await ask(T(`เก็บวิดีโอ ${N} วัน?`,`Keep video for ${N} days?`),T(`ตั้งเก็บ ${N} วัน และใช้พื้นที่ไม่เกิน ${cap} GB เมื่อเกิน วิดีโอเก่าที่สุดจะถูกลบก่อน`,`Keeps ${N} days and uses at most ${cap} GB. The oldest video is deleted first.`),T('ตั้งค่า','Apply')))busy(b,async()=>{await api('settings',{action:'saveRec',keepDays:N,capGB:cap,recDir:s.RecDir});toast(T('บันทึกแล้ว','Saved'));redraw()})}};
 paint()}
