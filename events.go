package main

import (
	"context"
	"html"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// รับสัญญาณ "มีการเคลื่อนไหว" ที่กล้องจับได้เอง ผ่าน ONVIF (PullPoint) แม่นกว่าการดูขนาดภาพ
// กล้องที่ไม่มีหรือไม่เปิดคำสั่งนี้ยังใช้วิธีดูขนาดภาพใน motion.go

type span struct{ from, to time.Time } // to ว่าง = ยังเคลื่อนไหวอยู่

type eventCam struct {
	key    string
	cancel context.CancelFunc
	on     bool // กล้องตอบคำสั่งนี้
	spans  []span
}

var (
	eventMu   sync.Mutex
	eventCams = map[string]*eventCam{}
	evItem    = regexp.MustCompile(`(?s)<(?:\w+:)?NotificationMessage\b.*?</(?:\w+:)?NotificationMessage>`)
	evTopic   = regexp.MustCompile(`(?s)Topic[^>]*>([^<]*)<`)
	evValue   = regexp.MustCompile(`Name="(?:IsMotion|State|Motion|IsPeople|IsInside)"\s+Value="(\w+)"|Value="(\w+)"\s+Name="(?:IsMotion|State|Motion|IsPeople|IsInside)"`)
	evAddr    = regexp.MustCompile(`(?s)SubscriptionReference.*?Address[^>]*>([^<]+)<`)
	evRef     = regexp.MustCompile(`(?s)<(?:\w+:)?ReferenceParameters[^>]*>(.*?)</(?:\w+:)?ReferenceParameters>`)
	evXAddr   = regexp.MustCompile(`(?s)Events>.*?XAddr>([^<]+)<`)
)

// parseEvents คืนสถานะการเคลื่อนไหวตามลำดับที่กล้องส่งมา
func parseEvents(s string) (out []bool) {
	for _, m := range evItem.FindAllString(s, -1) {
		t := evTopic.FindStringSubmatch(m)
		if t == nil || !(strings.Contains(t[1], "Motion") || strings.Contains(t[1], "PeopleDetect")) {
			continue
		}
		if v := evValue.FindStringSubmatch(m); v != nil {
			x := strings.ToLower(v[1] + v[2])
			out = append(out, x == "true" || x == "1")
		}
	}
	return
}

func (e *eventCam) note(on bool, now time.Time) { // ผู้เรียกถือ eventMu
	n := len(e.spans)
	open := n > 0 && e.spans[n-1].to.IsZero()
	if on && !open {
		e.spans = append(e.spans, span{from: now})
	} else if !on && open {
		e.spans[n-1].to = now
	}
	for len(e.spans) > 0 && !e.spans[0].to.IsZero() && now.Sub(e.spans[0].to) > 30*time.Minute {
		e.spans = e.spans[1:]
	}
}

// eventMotion คืนวินาทีแรกและจำนวนวินาทีที่กล้องแจ้งว่าเคลื่อนไหวในช่วง from–to
func eventMotion(id string, from, to time.Time) (first, n int) {
	eventMu.Lock()
	defer eventMu.Unlock()
	e := eventCams[id]
	if e == nil {
		return
	}
	for _, s := range e.spans {
		end := s.to
		if end.IsZero() {
			end = to
		}
		if s.from.After(to) || end.Before(from) {
			continue
		}
		a, b := s.from, end
		if a.Before(from) {
			a = from
		}
		if b.After(to) {
			b = to
		}
		if n == 0 {
			first = int(a.Sub(from).Seconds())
		}
		n += int(b.Sub(a).Seconds()) + 1
	}
	return
}

// sleepCtx คืน false เมื่อถูกยกเลิก
func sleepCtx(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// listen ฟังสัญญาณจากกล้องหนึ่งตัวจนถูกยกเลิก ผิดพลาดแล้วเว้นนานขึ้นเรื่อยๆ (รหัสผิดเว้น 1 ชั่วโมง กล้องบางรุ่นล็อก)
func listen(ctx context.Context, c Camera, e *eventCam) {
	wait := time.Minute
	for ctx.Err() == nil {
		began := time.Now()
		err := pull(ctx, c, e)
		eventMu.Lock()
		e.on = false
		e.note(false, time.Now())
		eventMu.Unlock()
		if err == nil {
			wait = time.Minute
			continue
		}
		if time.Since(began) > 2*time.Minute {
			wait = 5 * time.Second
		}
		if s := strings.ToLower(err.Error()); strings.Contains(s, "authorized") || strings.Contains(s, "ตอบ 401") || strings.Contains(s, "locked") {
			wait = time.Hour
		}
		if !sleepCtx(ctx, wait) {
			return
		}
		wait = min(max(wait, 30*time.Second)*2, time.Hour)
	}
}

func pull(ctx context.Context, c Camera, e *eventCam) error {
	base := "http://" + c.Onvif
	local := func(raw string) string { // กล้องบางรุ่นบอก IP ผิด ใช้ IP ที่ต่ออยู่จริง
		x, err := url.Parse(html.UnescapeString(strings.TrimSpace(raw)))
		if err != nil {
			return base + "/onvif/event_service"
		}
		return base + x.RequestURI()
	}
	caps, err := soap(c, base+"/onvif/device_service", `<GetCapabilities xmlns="http://www.onvif.org/ver10/device/wsdl"><Category>Events</Category></GetCapabilities>`)
	if err != nil {
		return err
	}
	at := base + "/onvif/event_service"
	if m := evXAddr.FindStringSubmatch(caps); m != nil {
		at = local(m[1])
	}
	sub, err := soapWith(c, at, `<CreatePullPointSubscription xmlns="http://www.onvif.org/ver10/events/wsdl"><InitialTerminationTime>PT10M</InitialTerminationTime></CreatePullPointSubscription>`,
		wsa(at, "http://www.onvif.org/ver10/events/wsdl/EventPortType/CreatePullPointSubscriptionRequest"), 8*time.Second)
	if err != nil {
		return err
	}
	m := evAddr.FindStringSubmatch(sub)
	if m == nil {
		return errMP4
	}
	to, ref := local(m[1]), ""
	if x := evRef.FindStringSubmatch(sub); x != nil {
		ref = x[1]
	}
	defer soapWith(c, to, `<Unsubscribe xmlns="http://docs.oasis-open.org/wsn/b-2"/>`, wsa(to, "http://docs.oasis-open.org/wsn/bw-2/SubscriptionManager/UnsubscribeRequest")+ref, 3*time.Second)
	for end := time.Now().Add(8 * time.Minute); time.Now().Before(end) && ctx.Err() == nil; { // แล้วสมัครใหม่ก่อนหมดอายุ
		began := time.Now()
		s, err := soapWith(c, to, `<PullMessages xmlns="http://www.onvif.org/ver10/events/wsdl"><Timeout>PT5S</Timeout><MessageLimit>30</MessageLimit></PullMessages>`,
			wsa(to, "http://www.onvif.org/ver10/events/wsdl/PullPointSubscription/PullMessagesRequest")+ref, 15*time.Second)
		if err != nil {
			return err
		}
		eventMu.Lock()
		e.on = true
		for _, on := range parseEvents(s) {
			e.note(on, time.Now())
		}
		eventMu.Unlock()
		if time.Since(began) < time.Second && !sleepCtx(ctx, time.Second) { // บางรุ่นตอบทันทีไม่รอ
			break
		}
	}
	return nil
}

func wsa(to, action string) string {
	return `<Action xmlns="http://www.w3.org/2005/08/addressing">` + action + `</Action><To xmlns="http://www.w3.org/2005/08/addressing">` + html.EscapeString(to) + `</To>`
}

// watchEvents เริ่มและหยุดฟังตามกล้องที่เปิดบันทึกอยู่
func watchEvents() {
	want := map[string]Camera{}
	mu.Lock()
	for _, c := range db.Cameras {
		if c.Rec && c.Onvif != "" && !down[c.ID] {
			want[c.ID] = c
		}
	}
	mu.Unlock()
	eventMu.Lock()
	defer eventMu.Unlock()
	for id, e := range eventCams {
		c, ok := want[id]
		if !ok || e.key != ptzKey(c) {
			e.cancel()
			delete(eventCams, id)
		}
	}
	for id, c := range want {
		if eventCams[id] == nil {
			ctx, cancel := context.WithCancel(context.Background())
			e := &eventCam{key: ptzKey(c), cancel: cancel}
			eventCams[id] = e
			go guard("events", func() { listen(ctx, c, e) })
		}
	}
}
