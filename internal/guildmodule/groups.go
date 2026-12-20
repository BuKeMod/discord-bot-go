// Package guildmodule describes the feature groups that guild administrators can toggle.
package guildmodule

type Group struct {
	Key, Name, Description, Emoji, HelpHeading string
	DefaultEnabled                             bool
}

// Keys are stored in SQLite and must stay stable across releases.
var groups = []Group{
	{"moderation", "ดูแลสมาชิก", "ระบบจัดการสมาชิก /ban, /kick, /timeout, /warn, /purge", "🛡️", "🛡️ จัดการเซิร์ฟเวอร์", true},
	{"party", "นัดเล่นเกม", "สร้างนัดเล่นเกมพร้อมปุ่มเข้าร่วม", "🎮", "🎮 นัดเล่นเกม", true},
	{"tickets", "รับเรื่องจากสมาชิก", "เปิดห้องส่วนตัวให้สมาชิกติดต่อผู้ดูแล", "🎫", "🎫 รับเรื่องจากสมาชิก", true},
	{"logs", "บันทึกเหตุการณ์", "ระบบบันทึกข้อความ, ย้ายห้องเสียง, เข้า/ออกเซิร์ฟเวอร์", "📋", "📋 บันทึกเหตุการณ์", true},
	{"voice", "กิจกรรมห้องเสียง", "การจับเวลาในห้องเสียง และจัดอันดับ /voicetop", "🎙️", "🎙️ กิจกรรมห้องเสียง", true},
	{"welcome", "ต้อนรับสมาชิก", "ข้อความต้อนรับสมาชิกใหม่เมื่อเข้าเซิร์ฟเวอร์", "🎭", "🎭 ต้อนรับสมาชิก", true},
	{"roles", "เลือกรับยศ", "ระบบเลือกรับยศด้วยตนเอง /role", "🏷️", "🎭 เลือกยศ", false},
	{"utility", "เครื่องมือทั่วไป", "เครื่องมือทั่วไป /avatar, /poll, /remind ฯลฯ", "⚙️", "⚙️ เครื่องมือทั่วไป", true},
	{"fun", "ความบันเทิง", "คำสั่งบันเทิง /roll, /coinflip, /choose", "🎲", "🎲 ความบันเทิง", true},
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
