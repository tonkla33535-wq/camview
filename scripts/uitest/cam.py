# กล้องจำลอง ONVIF ที่ 10.9.9.2:80 (admin/Safe1234) นับจำนวนครั้งที่รหัสผิด
import http.server,re,hashlib,base64
bad=0;cmds=[];pre=[]
class H(http.server.BaseHTTPRequestHandler):
  def log_message(s,*a):pass
  def do_GET(s):
    b=repr((bad,cmds)).encode();s.send_response(200 if s.path=='/x' else 404);s.send_header('Content-Length',str(len(b)));s.end_headers();s.wfile.write(b)
  def do_POST(s):
    global bad
    q=s.rfile.read(int(s.headers['Content-Length'])).decode();op=re.search(r'Body><(\w+)',q)[1];c=200
    g=lambda k:re.search(k+r'[^>]*>([^<]*)<',q)[1]
    if op=='GetSystemDateAndTime': r='<SystemDateAndTime></SystemDateAndTime>'
    else:
      d=base64.b64encode(hashlib.sha1(base64.b64decode(g('<Nonce'))+g('<Created').encode()+b'Safe1234').digest()).decode()
      if d!=g('<Password'): bad+=1;c=400;r='<Fault><Value>ter:NotAuthorized</Value></Fault>'
      elif op=='GetCapabilities': r='<Events><XAddr>http://9.9.9.9/onvif/ev</XAddr></Events><Media><XAddr>http://9.9.9.9/onvif/media</XAddr></Media><PTZ><XAddr>http://9.9.9.9/onvif/ptz</XAddr></PTZ>'
      elif op=='GetProfiles': r=''.join(f'<Profiles token="{t}"><Name>{t}</Name><VideoEncoderConfiguration><Encoding>H264</Encoding><Resolution><Width>{w}</Width><Height>{h}</Height></Resolution><BitrateLimit>{k}</BitrateLimit></VideoEncoderConfiguration></Profiles>' for t,w,h,k in[('main',1280,720,2048),('sub',640,360,512)])
      elif op=='GetStreamUri': r='<Uri>rtsp://9.9.9.9:554/'+g('<ProfileToken')+'</Uri>'
      elif op=='GetDeviceInformation': r='<Manufacturer>Imou</Manufacturer><Model>A22</Model><FirmwareVersion>2.8</FirmwareVersion><SerialNumber>S1</SerialNumber>'
      elif op=='GetPresets': r=''.join(f'<Preset token="{i+1}"><Name>{n}</Name></Preset>' for i,n in enumerate(pre))
      elif op=='CreatePullPointSubscription': r='<SubscriptionReference><Address>http://9.9.9.9/onvif/sub?id=7</Address></SubscriptionReference>'
      elif op=='PullMessages':
        import time;time.sleep(1);cmds.append('Pull') if 'Pull' not in cmds and s.path=='/onvif/sub?id=7' else 0
        r='<NotificationMessage><Topic>tns1:RuleEngine/CellMotionDetector/Motion</Topic><Message><Data><SimpleItem Name="IsMotion" Value="true"/></Data></Message></NotificationMessage>'
      elif op=='SetPreset': pre.append(g('<PresetName'));r=''
      else: r='ContinuousZoomVelocitySpace' if op=='GetNodes' else ''
      if op in('ContinuousMove','Stop','GotoPreset','SetPreset','RemovePreset','SystemReboot'):cmds.append(op)
    b=('<E>'+r+'</E>').encode();s.send_response(c);s.send_header('Content-Length',str(len(b)));s.end_headers();s.wfile.write(b)
# เครื่องบันทึกจำลองที่ 10.9.9.4 (Dahua) และ 10.9.9.5 (Hikvision): มีวิดีโอ 08:00:00-08:00:08 และ 08:30-10:00 ช่อง 1 ช่องอื่นไม่ตอบรายการ
class R(http.server.BaseHTTPRequestHandler):
  def log_message(s,*a):pass
  def do_POST(s):s.do_GET()
  def do_GET(s):
    md=lambda x:hashlib.md5(x.encode()).hexdigest();q=s.rfile.read(int(s.headers.get('Content-Length') or 0)).decode();h=s.headers.get('Authorization','');g=lambda k:(re.search(k+'="([^"]*)"',h) or [0,''])[1]
    c,b=200,'OK'
    if g('response')!=md(md('admin:R:Safe1234')+':N:00000001:'+g('cnonce')+':auth:'+md(s.command+':'+s.path)):c=401
    elif 'factory.create' in s.path:b='result=5'
    elif 'findFile' in s.path:
      s.server.day=re.search(r'StartTime=([\d-]+)',s.path)[1]
      if 'Channel=1&' not in s.path:c=501
    elif 'findNextFile' in s.path:b='found=2\n'+''.join(f'items[{i}].StartTime={s.server.day} {x}\nitems[{i}].EndTime={s.server.day} {y}\n' for i,(x,y) in enumerate(T))
    elif 'search' in s.path:d=re.search(r'startTime>([\d-]+)',q)[1];b='<CMSearchResult><responseStatusStrg>OK</responseStatusStrg>'+''.join(f'<timeSpan><startTime>{d}T{x}Z</startTime><endTime>{d}T{y}Z</endTime></timeSpan>' for x,y in T)+'</CMSearchResult>'
    b=b.encode();s.send_response(c)
    if c==401:s.send_header('WWW-Authenticate','Digest realm="R", nonce="N", qop="auth"')
    s.send_header('Content-Length',str(len(b)));s.end_headers();s.wfile.write(b)
T=[('08:00:00','08:00:08'),('08:30:00','10:00:00')]
import threading
for ip in('10.9.9.4','10.9.9.5'):threading.Thread(target=http.server.ThreadingHTTPServer((ip,80),R).serve_forever,daemon=True).start()
http.server.ThreadingHTTPServer(('10.9.9.2',80),H).serve_forever()
