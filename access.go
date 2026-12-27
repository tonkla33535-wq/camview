package main

import "slices"

// canSee: ผู้ใช้ที่ไม่ได้จำกัดสิทธิ์ (Groups/Cams ว่าง) เห็นทุกกล้อง ส่วนที่จำกัดเห็นเฉพาะหมวดหรือกล้องที่ระบุ
func canSee(u *User, c Camera) bool {
	if u == nil || c.ID == "" { return false }
	if u.Role == "admin" || (len(u.Groups) == 0 && len(u.Cams) == 0) { return true }
	return slices.Contains(u.Cams, c.ID) || (c.Group != "" && slices.Contains(u.Groups, c.Group))
}
