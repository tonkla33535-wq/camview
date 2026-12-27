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
      elif op=='GetCapabilities': r='<Media><XAddr>http://9.9.9.9/onvif/media</XAddr></Media><PTZ><XAddr>http://9.9.9.9/onvif/ptz</XAddr></PTZ>'
      elif op=='GetProfiles': r=''.join(f'<Profiles token="{t}"><Name>{t}</Name><VideoEncoderConfiguration><Encoding>H264</Encoding><Resolution><Width>{w}</Width><Height>{h}</Height></Resolution><BitrateLimit>{k}</BitrateLimit></VideoEncoderConfiguration></Profiles>' for t,w,h,k in[('main',1280,720,2048),('sub',640,360,512)])
      elif op=='GetStreamUri': r='<Uri>rtsp://9.9.9.9:554/'+g('<ProfileToken')+'</Uri>'
      elif op=='GetDeviceInformation': r='<Manufacturer>Imou</Manufacturer><Model>A22</Model><FirmwareVersion>2.8</FirmwareVersion><SerialNumber>S1</SerialNumber>'
      elif op=='GetPresets': r=''.join(f'<Preset token="{i+1}"><Name>{n}</Name></Preset>' for i,n in enumerate(pre))
      elif op=='SetPreset': pre.append(g('<PresetName'));r=''
      else: r='ContinuousZoomVelocitySpace' if op=='GetNodes' else ''
      if op in('ContinuousMove','Stop','GotoPreset','SetPreset','RemovePreset','SystemReboot'):cmds.append(op)
    b=('<E>'+r+'</E>').encode();s.send_response(c);s.send_header('Content-Length',str(len(b)));s.end_headers();s.wfile.write(b)
http.server.ThreadingHTTPServer(('10.9.9.2',80),H).serve_forever()
