@echo off
for %%p in (camview.exe go2rtc.exe) do netsh advfirewall firewall delete rule name=all program="%~dp0%%p" >nul
netsh advfirewall firewall add rule name="camview web" dir=in action=allow program="%~dp0camview.exe" protocol=TCP localport=8080 profile=any remoteip=localsubnet,100.64.0.0/10
netsh advfirewall firewall add rule name="camview video" dir=in action=allow program="%~dp0go2rtc.exe" profile=any remoteip=localsubnet,100.64.0.0/10
pause
