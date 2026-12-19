# พัฒนา

[กลับหน้าแรก](../README.md) · [ติดตั้ง](installation.md) · [การใช้งาน](usage.md) · [ดูแลระบบ](maintenance.md)

## เริ่มจาก source

ต้องมี Go 1.26 ขึ้นไปและตั้งค่า Bot Token ใน `.env`:

```sh
go run ./cmd/botdev run
```

คำสั่งนี้ค้นหา feature, ซิงก์ slash commands และเปิดบอท หากต้องการตรวจ config โดยไม่เชื่อม Discord ใช้ `go run ./cmd/botdev run -check`.

## เพิ่ม feature

สร้างโครงด้วย:

```sh
go run ./cmd/botdev new hello
```

แก้ `features/hello/feature.go` ให้สร้าง module เช่น:

```go
func New(_ feature.Dependencies) feature.Module {
	return feature.Text("hello", "utility", "ทักทายสมาชิก", "สวัสดีครับ!")
}
```

ใช้ชื่อโฟลเดอร์และคำสั่ง `lower_snake_case` เริ่มด้วย a–z ยาวไม่เกิน 32 ตัว ห้ามใช้คำสงวน Go หรือชื่อที่ต่างกันแค่ตัวพิมพ์เล็กใหญ่ ชื่อกลุ่มอย่าง `utility` ใช้กับ `/help` และ `/module` เก็บ `features/catalog_generated.go` ที่สร้างอัตโนมัติไว้กับโค้ด

ประกาศคำสั่งและ handler ใน `New`; งาน Discord และ SQLite ทำใน handler หรือ lifecycle hook เพราะช่วงตรวจ config และลงทะเบียนยังไม่มี session หรือ store ปุ่มประกาศ `ComponentPrefix` ที่ไม่ซ้ำและ `ComponentHandler`. Event hook ที่เคารพสวิตช์ราย guild ใช้ `Store.IsModuleEnabled` และขอ privileged intents ผ่าน config

จุดหลักในโค้ด: `internal/feature/` ดูแล registry และสิทธิ์คำสั่ง, `internal/commands/` routing และลงทะเบียน, `internal/config/` อ่าน config, `internal/storage/` จัดการ SQLite

## ตรวจรายการ slash commands

| งาน | คำสั่ง |
| --- | --- |
| ตรวจรายการในเครื่อง | `go run ./cmd/botdev run -check` |
| ดูความต่างกับ Discord | `go run ./cmd/botdev run -plan` |
| ดูรายการรวมคำสั่งที่จะลบ | `go run ./cmd/botdev run -plan -prune` |
| ซิงก์และลบคำสั่งเก่าจาก scope | `go run ./cmd/botdev run -register -prune` |

ตัวเลือกเดียวกันใช้กับ binary ได้ คำสั่งที่นำออกจากโค้ดจะหายจาก `/help` แต่ยังอยู่ใน Discord จนซิงก์ด้วย `-prune`; ตัวเลือกนี้ลบ slash command ของแอปทั้งหมดที่ไม่มีในชุดปัจจุบันภายใน scope นั้น ตรวจรายการ `remove` ก่อนเสมอ

การติดตั้งใหม่ซิงก์แบบ global หากมี Server ID เดิมจะซิงก์เฉพาะเซิร์ฟเวอร์นั้น ย้ายไป global ให้ตั้ง `GLOBAL_COMMANDS=true` แล้วตรวจ `-plan -clear-guild` ก่อน `-register -clear-guild`. ย้ายกลับให้ตั้ง `GLOBAL_COMMANDS=false` และตรวจ `-plan -clear-global` ก่อน `-register -clear-global`; การล้าง global มีผลทุกเซิร์ฟเวอร์ หากซิงก์ล้มเหลว แก้สาเหตุแล้วรันซ้ำ ระบบอ่านสถานะล่าสุดก่อนทำต่อ

## Build และแพ็กเกจ

สร้าง binary สำหรับเครื่องปัจจุบัน:

```sh
go run ./cmd/botdev build
```

ระบุ OS และ CPU เมื่อต้อง build ให้เครื่องอื่น:

```sh
go run ./cmd/botdev build -os linux -arch amd64
```

เลือกระบบ `linux`, `windows` หรือ `darwin` และ CPU `amd64` หรือ `arm64`. ไฟล์ Windows ลงท้าย `.exe`; binary ใช้ข้ามระบบปฏิบัติการหรือสถาปัตยกรรมไม่ได้

สร้างแพ็กเกจทั้ง 6 แบบและ checksum:

```sh
go run ./cmd/botdev release
python scripts/verify_release.py bin/releases/dev
```

ผลลัพธ์อยู่ใน `bin/releases/dev/`. Python ต้องเป็น 3.9 ขึ้นไป (บน Ubuntu ใช้ `python3`); ใช้ `-out bin/recheck` เพื่อเก็บชุดตรวจซ้ำโดยไม่เขียนทับ

## ส่งมอบรุ่น

ใช้ checkout ของ commit ที่ต้องการและ Go รุ่นเดียวกัน ตรวจ catalog แล้วสร้างชุดรุ่น:

```sh
go run ./cmd/featuregen -check
go run ./cmd/botdev release -version v1.2.3
```

ตรวจไฟล์ใน `bin/releases/v1.2.3/`; รูปแบบรุ่นคือ `vX.Y.Z`. GitHub Actions ทดสอบ push และ PR รวมการติดตั้งและ rollback บน Ubuntu ด้วย Discord จำลอง ชุดงาน `packages` อยู่ใน Actions 7 วัน เมื่อ push tag ระบบสร้าง GitHub Release แบบร่างจากชุดที่ตรวจแล้ว เจ้าของ repo ตรวจไฟล์ checksum รุ่นและวิธีอัปเกรด ก่อนกด Publish ด้วยตนเอง
