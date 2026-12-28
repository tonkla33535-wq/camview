package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// HTTPS บนพอร์ตเดิม (8080): ดูไบต์แรกว่าเป็น TLS หรือไม่ จึงไม่ต้องเปิดไฟร์วอลล์เพิ่ม
// ใบรับรองออกเองในเครื่องนี้ ใช้ได้เฉพาะ IP ภายใน (จำกัดไว้ในใบหลัก กันคนเอากุญแจไปปลอมเว็บอื่น)

var (
	tlsMu   sync.Mutex
	caMu    sync.Mutex
	tlsLeaf *tls.Certificate
	tlsIPs  string
	tlsAt   time.Time
)

func cidr(s string) *net.IPNet { _, n, _ := net.ParseCIDR(s); return n }

func newSerial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	return n
}

// rootCA อ่านหรือสร้างใบรับรองหลัก (ca.pem มีกุญแจลับ ห้ามส่งออก)
func rootCA() (*x509.Certificate, *ecdsa.PrivateKey, error) {
	caMu.Lock() // เรียกพร้อมกันครั้งแรกต้องไม่ได้ใบคนละใบ
	defer caMu.Unlock()
	p := filepath.Join(dir, "ca.pem")
	if b, err := os.ReadFile(p); err == nil {
		c, rest := pem.Decode(b)
		k, _ := pem.Decode(rest)
		if c != nil && k != nil {
			cert, e1 := x509.ParseCertificate(c.Bytes)
			key, e2 := x509.ParseECPrivateKey(k.Bytes)
			if e1 == nil && e2 == nil && time.Until(cert.NotAfter) > 400*24*time.Hour {
				return cert, key, nil
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	host, _ := os.Hostname()
	t := &x509.Certificate{SerialNumber: newSerial(), Subject: pkix.Name{CommonName: "camview " + host}, NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(10, 0, 0),
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		PermittedDNSDomainsCritical: true, PermittedDNSDomains: []string{"localhost"},
		PermittedIPRanges: []*net.IPNet{cidr("10.0.0.0/8"), cidr("172.16.0.0/12"), cidr("192.168.0.0/16"), cidr("100.64.0.0/10"), cidr("127.0.0.0/8")}}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	if err := writeFile(p, append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb})...)); err != nil {
		return nil, nil, err
	}
	c, err := x509.ParseCertificate(der)
	return c, key, err
}

func lanIPs() (out []string) {
	as, _ := net.InterfaceAddrs()
	for _, a := range as {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && (n.IP.IsPrivate() || cidr("100.64.0.0/10").Contains(n.IP)) {
			out = append(out, n.IP.String())
		}
	}
	slices.Sort(out)
	return
}

// leaf ออกใบสำหรับ IP ปัจจุบัน ออกใหม่เองเมื่อ IP เปลี่ยนหรือใกล้หมดอายุ
func leaf(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	tlsMu.Lock()
	defer tlsMu.Unlock()
	if tlsLeaf != nil && time.Since(tlsAt) < time.Minute {
		return tlsLeaf, nil
	}
	ips := lanIPs()
	if s := strings.Join(ips, ","); tlsLeaf != nil && s == tlsIPs && time.Until(tlsLeaf.Leaf.NotAfter) > 30*24*time.Hour {
		tlsAt = time.Now()
		return tlsLeaf, nil
	}
	ca, ck, err := rootCA()
	if err != nil {
		log.Println("สร้างใบรับรองไม่ได้:", err)
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	t := &x509.Certificate{SerialNumber: newSerial(), Subject: pkix.Name{CommonName: "camview"}, NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(1, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1).To4()}}
	for _, s := range ips {
		t.IPAddresses = append(t.IPAddresses, net.ParseIP(s).To4())
	}
	der, err := x509.CreateCertificate(rand.Reader, t, ca, &key.PublicKey, ck)
	if err != nil {
		return nil, err
	}
	l, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	tlsLeaf, tlsIPs, tlsAt = &tls.Certificate{Certificate: [][]byte{der, ca.Raw}, PrivateKey: key, Leaf: l}, strings.Join(ips, ","), time.Now()
	return tlsLeaf, nil
}

type peeked struct {
	net.Conn
	r *bufio.Reader
}

func (p *peeked) Read(b []byte) (int, error) { return p.r.Read(b) }

// CloseWrite ให้ net/http ปิดสายอย่างสุภาพ (ไม่งั้นข้อความผิดพลาดอาจไม่ถึงเบราว์เซอร์)
func (p *peeked) CloseWrite() error {
	if t, ok := p.Conn.(*net.TCPConn); ok {
		return t.CloseWrite()
	}
	return nil
}

// bothListener รับทั้ง HTTP และ HTTPS ในพอร์ตเดียว
type bothListener struct {
	net.Listener
	out  chan net.Conn
	done chan struct{}
	err  error
}

func bothOn(ln net.Listener) *bothListener {
	b := &bothListener{Listener: ln, out: make(chan net.Conn), done: make(chan struct{})}
	conf := &tls.Config{GetCertificate: leaf, MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}}
	go func() {
		defer close(b.done)
		for {
			c, err := ln.Accept()
			if err != nil {
				if ne, ok := err.(net.Error); ok && (ne.Timeout() || ne.Temporary()) { // เช่น เปิดสายพร้อมกันมากเกินไปชั่วครู่: ห้ามปิดทั้งโปรแกรม
					time.Sleep(50 * time.Millisecond)
					continue
				}
				b.err = err
				return
			}
			go func() { // แยกงาน: คนที่ต่อแล้วไม่ส่งอะไรต้องไม่ทำให้คนอื่นรอ
				p := &peeked{c, bufio.NewReaderSize(c, 4096)}
				c.SetReadDeadline(time.Now().Add(15 * time.Second))
				h, err := p.r.Peek(1)
				c.SetReadDeadline(time.Time{})
				if err != nil {
					c.Close()
					return
				}
				var x net.Conn = p
				if h[0] == 0x16 {
					x = tls.Server(p, conf)
				}
				select {
				case b.out <- x:
				case <-b.done:
					c.Close()
				}
			}()
		}
	}()
	return b
}

func (b *bothListener) Accept() (net.Conn, error) {
	select {
	case c := <-b.out:
		return c, nil
	case <-b.done:
		return nil, b.err
	}
}

// secureOnly ส่งเครื่องอื่นที่เข้าแบบ http ไปหน้า https (เปิดในหน้าตั้งค่า) เครื่องนี้เองใช้ http ได้ตามเดิม
func secureOnly(w http.ResponseWriter, r *http.Request) bool {
	if r.TLS != nil || isLocal(r) || !httpsOnly.Load() || r.URL.Path == "/app/ca.crt" {
		return false
	}
	h := r.Host
	if !regexpHost(h) || r.Method != "GET" || strings.HasPrefix(r.URL.Path, "/app/") || strings.HasPrefix(r.URL.Path, "/api/") {
		http.Error(w, "ต้องเปิดด้วย https://", 403)
		return true
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "https://"+h+r.URL.RequestURI(), http.StatusTemporaryRedirect)
	return true
}

func regexpHost(h string) bool {
	a, p, err := net.SplitHostPort(h)
	return err == nil && p == "8080" && hostRx.MatchString(a)
}

func caFile(w http.ResponseWriter, r *http.Request) {
	c, _, err := rootCA()
	if err != nil {
		http.Error(w, "สร้างใบรับรองไม่ได้", 500)
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="camview-ca.crt"`)
	w.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}))
}

func caPrint() string {
	c, _, err := rootCA()
	if err != nil {
		return ""
	}
	s := []string{}
	for _, b := range sha256.Sum256(c.Raw) {
		s = append(s, fmt.Sprintf("%02X", b))
	}
	return strings.Join(s[:8], ":")
}
