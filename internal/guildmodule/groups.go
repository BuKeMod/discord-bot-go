// Package guildmodule describes the feature groups that guild administrators can toggle.
package guildmodule

type Group struct {
	Key, Name, Description, Emoji, HelpHeading string
	DefaultEnabled                             bool
}

// Keys are stored in SQLite and must stay stable across releases.
var groups = []Group{
	{"moderation", "Moderation", "ระบบจัดการสมาชิก /ban, /kick, /timeout, /warn, /purge", "🛡️", "🛡️ จัดการเซิร์ฟเวอร์ (Moderation)", true},
	{"party", "Party (LFG)", "การ์ดนัดเล่นเกมแบบ Interactive พร้อมปุ่มกด", "🎮", "🎮 นัดเล่นเกม (Party/LFG)", true},
	{"tickets", "Tickets", "ระบบตั๋วช่วยเหลือ Support และ Transcript", "🎫", "🎫 ระบบตั๋วช่วยเหลือ (Ticket)", true},
	{"logs", "Logs", "ระบบบันทึกข้อความ, ย้ายห้องเสียง, เข้า/ออกเซิร์ฟเวอร์", "📋", "📋 การตั้งค่าล็อก (Logs Config)", true},
	{"voice", "Voice Activity", "การจับเวลาในห้องเสียง และจัดอันดับ /voicetop", "🎙️", "🎙️ กิจกรรมห้องเสียง (Voice)", true},
	{"welcome", "Welcome", "ข้อความต้อนรับสมาชิกใหม่เมื่อเข้าเซิร์ฟเวอร์", "🎭", "🎭 บทบาท & ระบบต้อนรับ", true},
	{"roles", "Roles", "ระบบเลือกรับยศด้วยตนเอง /role", "🏷️", "🎭 บทบาท & ระบบต้อนรับ", false},
	{"utility", "Utility", "เครื่องมือทั่วไป /avatar, /poll, /remind ฯลฯ", "⚙️", "⚙️ ข้อมูล & ยูทิลิตี้ (Utility)", true},
	{"fun", "Fun", "คำสั่งบันเทิง /roll, /coinflip, /choose", "🎲", "🎲 บันเทิง & มินิเกม (Fun)", true},
}

func Groups() []Group {
	return append([]Group(nil), groups...)
}

func Lookup(key string) (Group, bool) {
	for _, group := range groups {
		if group.Key == key {
			return group, true
		}
	}
	return Group{}, false
}
