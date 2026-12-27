import fcntl,socket,struct
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM)
fcntl.ioctl(s,0x8914,struct.pack('16sH14s',b'lo',0x1|0x40,b''))
ip=lambda a:struct.pack('16sHH4s8s',b'lo:1',2,0,socket.inet_aton(a),b'')
fcntl.ioctl(s,0x8916,ip('10.9.9.1'));fcntl.ioctl(s,0x891c,ip('255.255.255.0'))
