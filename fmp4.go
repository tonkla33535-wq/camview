package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// วิดีโอจาก go2rtc เป็น fragmented MP4: ftyp+moov แล้วตามด้วย moof+mdat ทีละภาพ
// ไฟล์นี้อ่านทีละภาพ (ไม่ถอดรหัสภาพ) ใช้แบ่งไฟล์บันทึก จับการเคลื่อนไหว และตัดคลิปเป็น MP4 ปกติ

var be = binary.BigEndian

type track struct {
	id, scale uint32
	video     bool
}

// frame คือหนึ่งภาพ (หรือเสียงหนึ่งช่วง): head = moof ทั้งก้อน, data = เนื้อภาพ
type frame struct {
	track  uint32
	key    bool
	dts    uint64
	dur    uint32
	size   int
	head   []byte
	data   []byte
	tfdt   int // ตำแหน่งค่าเวลาใน head
	tfdt64 bool
}

type mp4Reader struct {
	r      *bufio.Reader
	init   []byte
	tracks map[uint32]track
}

var errMP4 = fmt.Errorf("รูปแบบวิดีโอไม่ถูกต้อง")

// boxes วนกล่อง MP4 ใน b คืน false เมื่อข้อมูลเสีย
func boxes(b []byte, f func(typ string, off, end int)) bool {
	for o := 0; o < len(b); {
		if len(b)-o < 8 {
			return false
		}
		n := int(be.Uint32(b[o:]))
		if n < 8 || n > len(b)-o {
			return false
		}
		f(string(b[o+4:o+8]), o, o+n)
		o += n
	}
	return true
}

// find หากล่องตามเส้นทาง คืนเนื้อใน (ไม่รวมหัวกล่อง)
func find4(b []byte, path ...string) []byte {
	for _, p := range path {
		var got []byte
		boxes(b, func(t string, o, e int) {
			if t == p && got == nil {
				got = b[o+8 : e]
			}
		})
		if got == nil {
			return nil
		}
		b = got
	}
	return b
}

func (m *mp4Reader) box() (string, []byte, int, error) {
	h, err := m.r.Peek(8)
	if err != nil {
		if len(h) == 0 && err == io.EOF {
			return "", nil, 0, io.EOF
		}
		return "", nil, 0, io.ErrUnexpectedEOF
	}
	n, t := int(be.Uint32(h)), string(h[4:8])
	if n < 8 || n > 64<<20 {
		return "", nil, 0, errMP4
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(m.r, b); err != nil {
		return "", nil, 0, io.ErrUnexpectedEOF
	}
	return t, b, n, nil
}

func newMP4(r io.Reader) (*mp4Reader, error) {
	m := &mp4Reader{r: bufio.NewReaderSize(r, 1<<16), tracks: map[uint32]track{}}
	for {
		t, b, _, err := m.box()
		if err != nil {
			return nil, err
		}
		if t == "mdat" || t == "moof" {
			return nil, errMP4
		}
		m.init = append(m.init, b...)
		if t != "moov" {
			continue
		}
		boxes(b[8:], func(t string, o, e int) {
			if t != "trak" {
				return
			}
			tr := b[8+o+8 : 8+e]
			tk, md, h := find4(tr, "tkhd"), find4(tr, "mdia", "mdhd"), find4(tr, "mdia", "hdlr")
			if len(tk) < 24 || len(md) < 24 || len(h) < 12 {
				return
			}
			x := track{id: be.Uint32(tk[12:]), scale: be.Uint32(md[12:]), video: string(h[8:12]) == "vide"}
			if tk[0] == 1 {
				x.id = be.Uint32(tk[20:])
			}
			if md[0] == 1 {
				x.scale = be.Uint32(md[20:])
			}
			if x.scale > 0 {
				m.tracks[x.id] = x
			}
		})
		if len(m.tracks) == 0 {
			return nil, errMP4
		}
		return m, nil
	}
}

// next อ่านภาพถัดไป รองรับเฉพาะแบบที่ go2rtc สร้าง (หนึ่งภาพต่อหนึ่ง moof)
func (m *mp4Reader) next() (*frame, error) {
	for {
		t, b, _, err := m.box()
		if err != nil {
			return nil, err
		}
		if t != "moof" {
			continue
		}
		f := &frame{head: b}
		traf := find4(b[8:], "traf")
		hd, td, run := find4(traf, "tfhd"), find4(traf, "tfdt"), find4(traf, "trun")
		if len(hd) < 8 || len(td) < 8 || len(run) < 8 || be.Uint32(run[4:]) != 1 {
			return nil, errMP4
		}
		fl, p := be.Uint32(hd)&0xffffff, 8
		f.track = be.Uint32(hd[4:])
		var flags uint32
		get := func(b []byte, bit, fl uint32, p *int) (v uint32) {
			if fl&bit != 0 && *p+4 <= len(b) {
				v = be.Uint32(b[*p:])
				*p += 4
			}
			return
		}
		if fl&1 != 0 {
			p += 8
		}
		get(hd, 2, fl, &p)
		f.dur = get(hd, 8, fl, &p)
		size := get(hd, 0x10, fl, &p)
		flags = get(hd, 0x20, fl, &p)
		rf, q := be.Uint32(run)&0xffffff, 8
		get(run, 1, rf, &q)
		if rf&4 != 0 {
			flags = get(run, 4, rf, &q)
		}
		if rf&0x100 != 0 {
			f.dur = get(run, 0x100, rf, &q)
		}
		if rf&0x200 != 0 {
			size = get(run, 0x200, rf, &q)
		}
		if rf&0x400 != 0 {
			flags = get(run, 0x400, rf, &q)
		}
		f.key = flags&0x10000 == 0 // ไม่ใช่ "non-sync sample"
		f.tfdt = bytes.Index(b, []byte("tfdt")) + 8
		if f.tfdt64 = td[0] == 1; f.tfdt64 {
			if len(td) < 12 {
				return nil, errMP4
			}
			f.dts = be.Uint64(td[4:])
		} else {
			f.dts = uint64(be.Uint32(td[4:]))
		}
		t, d, n, err := m.box()
		if err != nil {
			return nil, err
		}
		if f.size = int(size); t != "mdat" || (size != 0 && f.size != n-8) {
			return nil, errMP4
		}
		f.size = n - 8
		if d != nil {
			f.data = d[8:]
		}
		return f, nil
	}
}

// shift เลื่อนเวลาของภาพ (ให้ไฟล์ใหม่เริ่มที่ 0)
func (f *frame) shift(by uint64) {
	f.dts -= min(by, f.dts)
	if f.tfdt64 {
		be.PutUint64(f.head[f.tfdt:], f.dts)
	} else {
		be.PutUint32(f.head[f.tfdt:], uint32(f.dts))
	}
}

func (f *frame) bytes() []byte {
	h := make([]byte, 8, 8+len(f.data))
	be.PutUint32(h, uint32(8+len(f.data)))
	copy(h[4:], "mdat")
	return append(append(append(make([]byte, 0, len(f.head)+8+len(f.data)), f.head...), h...), f.data...)
}

// ---------- รวมเป็น MP4 ปกติ (เล่นและเลื่อนได้ทุกโปรแกรม) ----------

type sample struct {
	off  int64
	size uint32
	dts  uint64
	key  bool
}

type mp4Writer struct {
	f       *os.File
	init    []byte
	pos     int64
	tracks  map[uint32]track
	samples map[uint32][]sample
	last    map[uint32]uint32 // ความยาวภาพสุดท้าย
	base    float64           // วินาทีที่ชิ้นปัจจุบันเริ่มในไฟล์ใหม่
	from    float64           // วินาทีแรกของชิ้นปัจจุบันในไฟล์ต้นทาง
	started bool
	checked int64 // ตรวจพื้นที่ดิสก์ถึงไบต์นี้แล้ว
}

var errDisk = fmt.Errorf("พื้นที่ดิสก์เหลือน้อยเกินไป")

func newMP4Writer(f *os.File) *mp4Writer {
	return &mp4Writer{f: f, samples: map[uint32][]sample{}, last: map[uint32]uint32{}}
}

func sec(m map[uint32]track, f *frame) float64 { return float64(f.dts) / float64(m[f.track].scale) }

// part เริ่มชิ้นใหม่จากไฟล์ต้นทาง r คืน false ถ้าความละเอียดหรือชนิดภาพไม่เหมือนชิ้นแรก (ต่อเป็นไฟล์เดียวไม่ได้)
func (w *mp4Writer) part(r *mp4Reader) (bool, error) {
	if w.init == nil {
		w.init, w.tracks = r.init, r.tracks
		ft := []byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isomavc1") // แล้วตามด้วย mdat แบบ 64 บิต ใส่ขนาดทีหลัง
		b := append(ft, 0, 0, 0, 1, 'm', 'd', 'a', 't', 0, 0, 0, 0, 0, 0, 0, 0)
		w.pos = int64(len(b))
		_, err := w.f.Write(b)
		return true, err
	}
	w.base, w.started = w.seconds(), false
	return bytes.Equal(w.init, r.init), nil
}

func (w *mp4Writer) seconds() (s float64) {
	for id, l := range w.samples {
		if n := len(l); n > 0 && w.tracks[id].video {
			s = max(s, float64(l[n-1].dts+uint64(w.last[id]))/float64(w.tracks[id].scale))
		}
	}
	return
}

// add เขียนหนึ่งภาพ ชิ้นใหม่ต้องเริ่มที่ภาพเต็ม (keyframe)
func (w *mp4Writer) add(f *frame) error {
	t, ok := w.tracks[f.track]
	if !ok {
		return nil
	}
	if !w.started {
		if !t.video || !f.key {
			return nil
		}
		w.started, w.from = true, sec(w.tracks, f)
	}
	at := sec(w.tracks, f) - w.from + w.base
	dts := uint64(max(at, 0)*float64(t.scale) + .5)
	l := w.samples[f.track]
	if n := len(l); at < 0 || (n > 0 && dts <= l[n-1].dts) {
		return nil
	}
	if w.pos >= w.checked {
		if free, _ := diskFree(filepath.Dir(w.f.Name())); free > 0 && free < 1<<30 {
			return errDisk
		}
		w.checked = w.pos + 64<<20
	}
	if _, err := w.f.Write(f.data); err != nil {
		return errDisk
	}
	w.samples[f.track] = append(l, sample{w.pos, uint32(len(f.data)), dts, f.key})
	w.pos += int64(len(f.data))
	if f.dur > 0 && f.dur < t.scale*2 {
		w.last[f.track] = f.dur
	}
	return nil
}

func box4(t string, parts ...[]byte) []byte {
	b := append(make([]byte, 4), t...)
	for _, p := range parts {
		b = append(b, p...)
	}
	be.PutUint32(b, uint32(len(b)))
	return b
}

func words(v ...uint32) []byte {
	b := make([]byte, 0, len(v)*4)
	for _, x := range v {
		b = be.AppendUint32(b, x)
	}
	return b
}

// rebuild คัดลอกกล่องใน b โดยให้ f เปลี่ยนบางกล่องได้ (คืน nil = ตัดทิ้ง)
func rebuild(b []byte, f func(t string, body []byte) ([]byte, bool)) (out []byte) {
	boxes(b, func(t string, o, e int) {
		if n, changed := f(t, b[o+8:e]); !changed {
			out = append(out, b[o:e]...)
		} else if n != nil {
			out = append(out, n...)
		}
	})
	return
}

// setDur ใส่ความยาวใน mvhd/mdhd (at = ตำแหน่งในรุ่น 0) และ tkhd
func setDur(b []byte, at int, d uint64) []byte {
	b = bytes.Clone(b)
	if b[0] == 1 {
		be.PutUint64(b[at+8:], d) // เวลา 64 บิตสองช่องก่อนหน้า
	} else {
		be.PutUint32(b[at:], uint32(min(d, 1<<32-1)))
	}
	return b
}

func (w *mp4Writer) stbl(id uint32) []byte {
	l := w.samples[id]
	stts, stss, stsz, co := []uint32{}, []uint32{}, []uint32{}, []byte{}
	for i, s := range l {
		d := max(w.last[id], 1)
		if i+1 < len(l) {
			d = uint32(l[i+1].dts - s.dts)
		}
		if n := len(stts); n > 0 && stts[n-1] == d {
			stts[n-2]++
		} else {
			stts = append(stts, 1, d)
		}
		if s.key {
			stss = append(stss, uint32(i+1))
		}
		stsz = append(stsz, s.size)
		co = be.AppendUint64(co, uint64(s.off))
	}
	n := uint32(len(l))
	out := box4("stts", words(0, uint32(len(stts)/2)), words(stts...))
	if w.tracks[id].video {
		out = append(out, box4("stss", words(0, uint32(len(stss))), words(stss...))...)
	}
	out = append(out, box4("stsc", words(0, 1, 1, 1, 1))...)
	out = append(out, box4("stsz", words(0, 0, n), words(stsz...))...)
	return append(out, box4("co64", words(0, n), co)...)
}

// close เขียนสารบัญท้ายไฟล์ at คือเวลาจริงของภาพแรก (ฝังในไฟล์)
func (w *mp4Writer) close(at time.Time) error {
	if w.seconds() == 0 {
		return fmt.Errorf("ไม่มีวิดีโอในช่วงที่เลือก")
	}
	moov := find4(w.init, "moov")
	mv := find4(moov, "mvhd")
	if len(mv) < 32 {
		return errMP4
	}
	scale := uint64(be.Uint32(mv[12:]))
	if mv[0] == 1 {
		scale = uint64(be.Uint32(mv[20:]))
	}
	total := w.seconds()
	made := uint32(at.Unix() + 2082844800) // นับจากปี 1904
	out := rebuild(moov, func(t string, b []byte) ([]byte, bool) {
		switch t {
		case "mvex":
			return nil, true
		case "mvhd":
			b = setDur(b, 16, uint64(total*float64(scale)))
			if b[0] == 0 {
				be.PutUint32(b[4:], made)
				be.PutUint32(b[8:], made)
			}
			return box4(t, b), true
		case "trak":
			tk := find4(b, "tkhd")
			id := be.Uint32(tk[12:])
			if tk[0] == 1 {
				id = be.Uint32(tk[20:])
			}
			if len(w.samples[id]) == 0 {
				return nil, true
			}
			return box4(t, rebuild(b, func(t string, b []byte) ([]byte, bool) {
				if t == "tkhd" {
					return box4(t, setDur(b, 20, uint64(total*float64(scale)))), true
				}
				if t != "mdia" {
					return nil, false
				}
				return box4(t, rebuild(b, func(t string, b []byte) ([]byte, bool) {
					if t == "mdhd" {
						l := w.samples[id]
						return box4(t, setDur(b, 16, l[len(l)-1].dts+uint64(w.last[id]))), true
					}
					if t != "minf" {
						return nil, false
					}
					return box4(t, rebuild(b, func(t string, b []byte) ([]byte, bool) {
						if t != "stbl" {
							return nil, false
						}
						return box4(t, box4("stsd", find4(b, "stsd")), w.stbl(id)), true
					})), true
				})), true
			})), true
		}
		return nil, false
	})
	if _, err := w.f.Write(box4("moov", out)); err != nil {
		return errDisk
	}
	if _, err := w.f.WriteAt(be.AppendUint64(nil, uint64(w.pos-24)), 32); err != nil {
		return errDisk
	}
	return nil
}
