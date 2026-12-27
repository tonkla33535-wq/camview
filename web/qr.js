// สร้าง QR code แบบเล็ก (byte mode, ระดับ L, เวอร์ชัน 2–3 = ข้อความไม่เกิน 53 ไบต์) สำหรับที่อยู่เปิดบนมือถือ
export function qr(text){
 const data=new TextEncoder().encode(text),ver=data.length<=32?2:3,[total,ec]=ver==2?[34,10]:[55,15],N=17+4*ver;
 if(data.length>53)return'';
 const bits=[],put=(v,n)=>{for(let i=n-1;i>=0;i--)bits.push(v>>i&1)};put(4,4);put(data.length,8);data.forEach(b=>put(b,8));put(0,Math.min(4,total*8-bits.length));while(bits.length%8)bits.push(0);
 const cw=[];for(let i=0;i<bits.length;i+=8)cw.push(parseInt(bits.slice(i,i+8).join(''),2));for(let p=236;cw.length<total;p^=236^17)cw.push(p);
 const mul=(a,b)=>{let r=0;for(;b;b>>=1){if(b&1)r^=a;a=a<<1^(a&128?285:0)}return r};
 let g=[1];for(let i=0,x=1;i<ec;i++,x=mul(x,2)){const n=[...g,0];g.forEach((c,j)=>n[j+1]^=mul(c,x));g=n}
 const rem=[...cw,...Array(ec).fill(0)];for(let i=0;i<total;i++){const f=rem[i];if(f)g.forEach((c,j)=>rem[i+j]^=mul(c,f))}cw.push(...rem.slice(total));
 const M=[...Array(N)].map(()=>Array(N).fill(null)),fix=(r,c,v)=>{if(r>=0&&c>=0&&r<N&&c<N)M[r][c]={v:v?1:0,f:1}};
 for(const[r,c]of[[0,0],[0,N-7],[N-7,0]])for(let i=-1;i<8;i++)for(let j=-1;j<8;j++)fix(r+i,c+j,i>=0&&j>=0&&i<7&&j<7&&(i%6==0||j%6==0||(i>1&&i<5&&j>1&&j<5)));
 for(let i=-2;i<3;i++)for(let j=-2;j<3;j++)fix(N-7+i,N-7+j,Math.max(Math.abs(i),Math.abs(j))!=1);
 for(let i=8;i<N-8;i++){fix(6,i,i%2==0);fix(i,6,i%2==0)}
 let F=1<<10|0,d=(1<<3)<<10;for(let i=14;i>9;i--)if(d>>i&1)d^=0x537<<(i-10);F=((1<<3)<<10|d)^0x5412; // ระดับ L, mask 0
 const fb=i=>F>>i&1;for(let i=0;i<6;i++)fix(i,8,fb(i));fix(7,8,fb(6));fix(8,8,fb(7));fix(8,7,fb(8));for(let i=9;i<15;i++)fix(8,14-i,fb(i));
 for(let i=0;i<8;i++)fix(8,N-1-i,fb(i));for(let i=8;i<15;i++)fix(N-15+i,8,fb(i));fix(N-8,8,1);
 const all=cw.flatMap(b=>[7,6,5,4,3,2,1,0].map(i=>b>>i&1));let k=0,up=1;
 for(let c=N-1;c>0;c-=2){if(c==6)c--;for(let i=0;i<N;i++){const r=up?N-1-i:i;for(const x of[c,c-1])if(!M[r][x])M[r][x]={v:(all[k++]||0)^((r+x)%2==0?1:0)}}up^=1}
 let p='';M.forEach((r,y)=>r.forEach((q,x)=>{if(q.v)p+=`M${x} ${y}h1v1h-1z`}));
 return`<svg viewBox="-2 -2 ${N+4} ${N+4}" shape-rendering="crispEdges" role="img" aria-label="QR"><path d="${p}" fill="#000"/></svg>`}
