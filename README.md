# Personal Discord Bot (Go)

บอท Discord สำหรับจัดการสมาชิก นัดเล่นเกม เปิด Ticket และบันทึกกิจกรรม โดยเก็บข้อมูลใน SQLite

![ภาพตัวอย่างการตั้งค่าบอท](setup-preview.svg)

## ดาวน์โหลดและลองใช้

**ก่อนใช้กับข้อมูลเดิม** ตรวจด้วย `discord-bot status -db PATH` ฐานก่อน Baseline รวมถึง v1.0.0 ใช้กับรุ่นนี้ไม่ได้ เก็บโปรแกรม การตั้งค่า และสำเนาฐานรุ่นเดิมไว้ด้วยกัน หากต้องการเริ่มใหม่ ให้เลือกโฟลเดอร์ว่างด้วย `--data-dir PATH` แล้วตรวจสิทธิ์และข้อจำกัดก่อนเปิดบอท อ่าน [วิธีสำรองและกู้คืน](docs/maintenance.md) ก่อนเปลี่ยนฐาน

เลือกไฟล์ที่ตรงกับเครื่องจาก [GitHub Releases](https://github.com/BuKeMod/discord-bot-go/releases) รุ่น v1.1.0 ขึ้นไปใช้ไฟล์เดี่ยวได้โดยไม่ต้องติดตั้ง Go ถ้าต้องการคู่มือออฟไลน์ให้เลือก ZIP หรือ tar.gz หากยังเห็นเฉพาะ v1.0.0 ให้ใช้วิธีติดตั้งที่มากับรุ่นนั้น

| ระบบ | Intel / AMD 64 บิต | ARM64 |
| --- | --- | --- |
| Windows | `discord-bot-windows-amd64.exe` | `discord-bot-windows-arm64.exe` |
| Ubuntu / Linux | `discord-bot-linux-amd64` | `discord-bot-linux-arm64` |
| macOS | `discord-bot-darwin-amd64` | `discord-bot-darwin-arm64` (Apple Silicon) |

สร้าง Bot ใน [Discord Developer Portal](https://discord.com/developers/applications) เก็บ Token ไว้เป็นความลับ แล้วเชิญบอทด้วย scope `bot` และ `applications.commands` ให้สิทธิ์ View Channels และ Send Messages ในห้องทดสอบ จากนั้นคลิกเปิดไฟล์บน Windows หรือรัน `chmod +x ./discord-bot-linux-amd64 && ./discord-bot-linux-amd64` บน Linux (เปลี่ยนชื่อไฟล์ตามตาราง) กรอก Token เมื่อระบบถาม และลอง `/ping` ใน Discord

ขั้นตอนติดตั้ง รวมถึงการตั้งค่าอัตโนมัติครั้งแรก อยู่ใน [คู่มือติดตั้ง](docs/installation.md) ส่วนการตั้งห้องและใช้คำสั่งดูที่ [คู่มือใช้งาน](docs/usage.md)

## คู่มือตามงาน

- [ติดตั้งบน Windows, macOS และ Linux](docs/installation.md)
- [ใช้คำสั่งและตั้งค่าใน Discord](docs/usage.md)
- [อัปเดต สำรอง กู้คืน และตั้งค่า ENV](docs/maintenance.md)
- [พัฒนาและ build จาก source](docs/development.md)

โปรเจกต์ใช้ MIT License ดู [LICENSE](LICENSE).
