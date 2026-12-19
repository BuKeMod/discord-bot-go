# Audit Baseline

Baseline ก่อนแก้ Findings จาก [AUDIT_REPORT.md](AUDIT_REPORT.md) ติดตามแต่ละรายการใน [AUDIT_PROGRESS.md](AUDIT_PROGRESS.md)

## Git snapshot

- Branch `codex/v1.1.0-phase8` ติดตาม `origin/codex/v1.1.0-phase8` ตาม refs ในเครื่อง
- Commit `606d0f46d13ce9a41927c3e8b68839e99dd281fb` — Share a root-owned deployment lock across user installs and sudo rollbacks
- ตอนเริ่มตรวจไม่มีการแก้ไฟล์ที่ Git ติดตามทั้งใน working tree และ staging area มีเพียง `AUDIT_REPORT.md` ที่ยังไม่ถูก track
- ตรวจ Git ด้วย `-c safe.directory=E:/Desktop/Fullstack/discord-bot-go` เฉพาะคำสั่ง เนื่องจากบัญชี sandbox กับเจ้าของ repo ต่างกัน

## วิธีรัน

ใช้ Go `go1.27.5` บน Windows/amd64 ค่าเริ่มต้น `CGO_ENABLED=0` และ `CC=gcc` รันจากสำเนา commit ที่แตกในโฟลเดอร์ชั่วคราวด้วย `git archive` เพื่อทดสอบซอร์สเดียวกับ HEAD โดยไม่ใช้ไฟล์นอก Git สำเนาไม่มี `.env` ล้าง token และ Guild ID จาก environment ของคำสั่ง ชี้ DB ไปโฟลเดอร์ชั่วคราว ปิดการดาวน์โหลด Go modules และกำหนดตัวแปร proxy ให้ชี้ไป loopback ที่ไม่รับการเชื่อมต่อ โดยให้ HTTP fixtures บน localhost ทำงานได้ตามปกติ ใช้ mock Discord REST/Gateway และ SQLite ทดสอบของโปรเจกต์ ไม่มีการเชื่อมต่อ Production

## ผลคำสั่ง

| คำสั่ง | ผล | รายละเอียด |
| --- | --- | --- |
| `go test ./...` | ผ่าน (exit 0) | 23 packages ขึ้น `ok`, 16 packages ขึ้น `[no test files]`, ไม่มี package ที่รายงาน failure |
| `go vet ./...` | ผ่าน (exit 0) | ไม่มี diagnostics |
| `go test -race ./...` | รันชุดทดสอบไม่ได้ (exit 1) | ครั้งแรก `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1` เมื่อลองใหม่ด้วย `CGO_ENABLED=1` build หยุดที่ `runtime/cgo` เพราะไม่พบ `gcc` ใน PATH ไม่มีผลจาก race detector สำหรับซอร์สของโปรเจกต์ |

## ปัญหาและข้อจำกัดที่มีอยู่ก่อนแก้

- **Build cache ของเครื่อง** — รอบแรกของ `go test ./...` หยุดที่ขั้น setup เพราะอ่าน cache เดิมใต้ `AppData\\Local\\go-build` ไม่ได้ (`Access is denied`) รันซ้ำสำเร็จหลังตั้ง `GOCACHE` ในโฟลเดอร์ชั่วคราว ข้อผิดพลาดรอบแรกจึงเป็นข้อจำกัดของสภาพแวดล้อม
- **Race detector** — ยืนยันทั้งข้อจำกัด CGO และ compiler ที่หายไปแล้ว เครื่องมี `wsl.exe` แต่คำสั่งแสดงรายการไม่พบ Linux distro ที่ใช้รันซ้ำ จึงยังไม่มี race baseline ควรใช้ runner แยกที่มี toolchain พร้อมเมื่อต้องยืนยันผลส่วนนี้
- **ขอบเขตชุดทดสอบ** — 16 packages ที่ไม่มีไฟล์ทดสอบคือ `examples/hello`, `features/Fun_choose`, `features/Fun_coinflip`, `features/Logs_config`, `features/Logs_mod`, `features/Mod_actions`, `features/Utility_avatar`, `features/Utility_roleinfo`, `features/Utility_serverinfo`, `features/Utility_timestamp`, `features/Utility_userinfo`, `features/Voice_log`, `features/ping`, `features/welcome`, `internal/featurename`, `internal/guildmodule` ผลนี้ไม่แสดงว่าไม่มีการทดสอบทางอ้อมจาก package อื่น
- **ประเด็นจาก audit** — Findings ที่ยืนยันจากโค้ด 23 รายการยังเปิดทั้งหมด ผล `go test` และ `go vet` เป็นผลของชุดตรวจเดิม และยังไม่ได้ยืนยัน regression cases ที่เสนอในรายงาน ไม่มีข้อผิดพลาดในชุด test/vet ที่ต้องรับต่อหลังแก้ปัญหา cache

หลังบันทึก baseline ไม่มี source diff หรือ staged changes ไฟล์ที่ยังไม่ถูก track คือ `AUDIT_REPORT.md`, `AUDIT_BASELINE.md` และ `AUDIT_PROGRESS.md`
