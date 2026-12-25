# ดูแลระบบ

[กลับหน้าแรก](../README.md) · [ติดตั้ง](installation.md) · [การใช้งาน](usage.md)

## ตั้งค่าและตรวจระบบ

ตัวแปร environment มีผลเหนือ `.env` หากกำหนด Token หรือ Server ID ใน environment ให้แก้ค่าที่นั่น ใช้ `-check -env-file path/to/file` เพื่อตรวจไฟล์โดยไม่อ่าน environment โหมดหลายเซิร์ฟเวอร์ให้แก้ config โดยตรง และ `-doctor` จะข้ามการตรวจรายเซิร์ฟเวอร์

### รายการ ENV

| ตัวแปร | จำเป็นหรือค่าเริ่มต้น | ผล / การย้ายค่าจากรุ่นเดิม |
| --- | --- | --- |
| `DISCORD_TOKEN` | จำเป็น | Bot Token จาก Developer Portal เก็บเป็นความลับ |
| `DISCORD_GUILD_ID` | จำเป็นในโหมดเซิร์ฟเวอร์เดียว | Server ID 17–20 หลัก ใช้จำกัดเซิร์ฟเวอร์และลงทะเบียนคำสั่งแบบ guild |
| `DB_PATH` | `data/bot.db` | ฐานข้อมูล Ticket, Party, Voice และค่าตั้ง Discord ใช้ path เดิมตอนอัปเกรด systemd ใช้ `/var/lib/discord-bot/bot.db` |
| `TICKET_TRANSCRIPTS_ENABLED` | `false` | ค่าเดิมสำหรับการบังคับเก็บประวัติ ต้องใช้ Message Content Intent |
| `MESSAGE_LOGS_ENABLED` | `false` | ค่าเดิมสำหรับ log การแก้/ลบข้อความและเก็บประวัติ Ticket ต้องใช้ Message Content Intent |
| `MEMBER_LOGS_ENABLED` | `false` | ค่าเดิมสำหรับ log สมาชิก ต้องใช้ Server Members Intent |
| `WELCOME_ENABLED` | `false` | ค่าเดิมสำหรับข้อความต้อนรับ ต้องใช้ Server Members Intent และตั้งห้องใน `/setup` |
| `ROLES_ENABLED` | รองรับไฟล์เก่า | สถานะกลุ่ม Roles ใน SQLite เป็นหลักและปิดโดยค่าเริ่มต้น ตั้งยศผ่าน `/roleconfig` |
| `BOT_ALLOWED_GUILDS` | ทุกเซิร์ฟเวอร์ | จำกัดเซิร์ฟที่ใช้ได้ด้วย ID คั่นด้วยจุลภาค คำสั่ง global อาจยังปรากฏในเซิร์ฟที่ถูกจำกัด |
| `BOT_DENIED_MODULES` | ไม่มี | จำกัดฟีเจอร์รายเซิร์ฟ เช่น `123456789012345678:party,223456789012345678:ticket_no_archive` |
| `MULTI_GUILD` | `true` เมื่อไม่มี Server ID | เปิดการทำงานหลายเซิร์ฟเวอร์โดยแยกข้อมูลแต่ละ guild ต้องลงทะเบียนคำสั่งแบบ global |
| `GLOBAL_COMMANDS` | `false` โหมดเซิร์ฟเวอร์เดียว | ตั้ง `true` เพื่อลงทะเบียนแบบ global โหมดหลายเซิร์ฟใช้ `true` เมื่อไม่ระบุ |
| `BOT_STATUS` | `/help` | ข้อความกิจกรรมบนโปรไฟล์บอท |

ค่าตั้งเดิมของ Welcome, Member logs, Message logs และ Ticket transcripts ใช้เป็นค่าเริ่มต้นเมื่อแต่ละเซิร์ฟเวอร์เข้าใช้ครั้งแรก ค่าที่บันทึกใน SQLite มีผลก่อนเสมอ เปลี่ยนผ่าน `/setup` ได้ ไม่ต้องย้ายค่า ENV เหล่านี้เพื่อเปลี่ยนการตั้งค่ารายเซิร์ฟ

ตรวจ config ก่อนอัปเดตด้วยคำสั่งต่อไปนี้

```sh
discord-bot -check -env-file /path/to/config
```

- `-check` ตรวจรูปแบบ config ตัวแปรที่ขาดหรืออาจสะกดผิด ขอบเขตคำสั่งและ intents แบบออฟไลน์
- `-doctor` ตรวจตำแหน่ง SQLite และอ่านฐานเดิมเพื่อตรวจความสมบูรณ์ หากยังไม่มีฐานระบบจะแจ้งเตือน ให้ตรวจ `DB_PATH` ก่อนเปิดบอทที่เคยใช้งานแล้ว
- `-doctor` ตรวจ Token และการเข้าถึงเซิร์ฟในโหมดเซิร์ฟเดียว จากนั้นเชื่อม Gateway ชั่วคราวเพื่อรอการตอบกลับ heartbeat โดยไม่ลงทะเบียนคำสั่งหรือเปิดฟีเจอร์ ควรใช้เมื่อบอทหยุดอยู่

บน Ubuntu service ใช้ `-health` ตรวจ Gateway และการอ่าน SQLite ในโปรเซสที่กำลังทำงาน endpoint คือ `127.0.0.1:8765/ready` เท่านั้น ถ้าเปิดบอทด้วยมือให้เพิ่ม `-serve-health -sync-commands` ตอนเริ่ม แล้วตรวจใน terminal อีกหน้าต่าง ตัวตรวจไม่ครอบคลุมสิทธิ์ของบอทในทุกห้อง

## อัปเดต

หยุดบอทก่อนอัปเดตไฟล์เดี่ยวบน Windows, macOS หรือ Linux binary จะตรวจ Stable, SHA-256, OS และ CPU ทดลอง migration บนสำเนา SQLite และตรวจ Gateway ก่อนสลับไฟล์:

```powershell
.\discord-bot-windows-amd64.exe update
```

เปลี่ยนชื่อไฟล์ตามระบบ หากออฟไลน์ใช้ `update PATH_TO_BINARY PATH_TO_SHA256SUMS` ซึ่งตรวจฐานข้อมูลในเครื่องโดยไม่เชื่อม Discord ใช้กับ config จากไฟล์ที่ไม่มี `DISCORD_TOKEN` หรือ `DB_PATH` ถูก environment ทับ

สำหรับ release ที่มี build attestation ใช้ `update --require-provenance` กับ GitHub CLI ที่ลงชื่อเข้าใช้แล้ว ตัวอัปเดตตรวจ workflow, tag และ commit ที่ GitHub ระบุก่อนรันไบนารี บน Ubuntu ใช้ `bash get.sh --update --require-provenance` หรือ `discord-bot update --require-provenance` เมื่อสคริปต์ที่ติดตั้งรองรับตัวเลือกนี้ โหมดบังคับจะหยุดเมื่อ release เก่ายังไม่มี attestation

สำหรับ Ubuntu service ใช้ `sudo discord-bot update` เพื่ออัปเดตและเปิดใหม่ หากตรวจความพร้อมไม่ผ่าน ระบบคืน binary, config, unit และฐานข้อมูลก่อนอัปเดต

อัปเดตออฟไลน์จากแพ็กเกจใหม่ที่แตกไว้ในโฟลเดอร์แยก (เปลี่ยน CPU ให้ตรงเครื่อง):

```sh
bash scripts/update.sh --binary bin/discord-bot-linux-amd64
```

หากมี source และ Go ครบ ใช้ `bash scripts/update.sh --source`. การแก้ config service ให้คัดลอก config ปัจจุบันอย่างจำกัดสิทธิ์ แก้แล้วส่งกลับ:

```sh
(umask 077 && sudo cat /etc/discord-bot.env > .env)
nano .env
bash scripts/update.sh --config .env
```

ส่ง `--binary` และ `--config` ในคำสั่งเดียวเมื่อเปลี่ยนทั้งคู่ ตัวอัปเดตตรวจ config ก่อนหยุดบอท แล้วสำรอง SQLite และ sidecar ขณะ service หยุด หากตั้ง `DB_PATH` เองใน config service ให้ย้ายฐานไปตำแหน่งมาตรฐานก่อนอัปเดต เพื่อให้สคริปต์สำรองฐานที่ใช้งานจริง

## ตรวจความเข้ากันได้ก่อนเปลี่ยนฐาน

เรียก `discord-bot status -db PATH` กับไฟล์ SQLite ที่มีอยู่เพื่อตรวจรุ่นแบบอ่านอย่างเดียว คำสั่งนี้เทียบกับ Baseline ใหม่ที่กำลังทดสอบ (รุ่น 1 สำหรับ Core และแต่ละ Feature ที่ติดตั้ง) การเปิดบอทตามปกติยังใช้ schema เดิม

- `empty` คือฐานว่าง ส่วน `supported` หมายถึงประวัติรุ่นที่ตรวจพบอยู่ในช่วงที่รองรับ หากพบ `not installed` ให้ตรวจรายการ Feature ที่ถอดออกและเก็บข้อมูลเดิมไว้
- `legacy` หมายถึงฐานเดิมที่ไม่ตรงกับ Baseline ใหม่ แม้เลขรุ่นอาจตรงกัน สำรองและตรวจสำเนาก่อนใช้ฐานใหม่แยกไฟล์
- `newer` ให้เทียบรุ่นที่บันทึก (`recorded`) กับรุ่นที่รองรับ (`supported`) แล้วอัปเกรดบอทหรือกู้คืนบอทและสำเนาฐานที่ตรวจแล้วจากรุ่นที่เข้ากัน คำสั่งนี้จะไม่ลดรุ่นฐาน

## สำรองและกู้คืน

ตัวอย่างนี้ใช้ตำแหน่งเริ่มต้นบน Windows ถ้าเคยย้ายข้อมูล ให้เปลี่ยน path ให้ตรงกับฐานจริง เพราะ backup และ restore ใช้ path ตามโฟลเดอร์ที่รันคำสั่ง

คำสั่ง backup ใช้ได้ขณะบอททำงาน เก็บข้อมูลที่ SQLite บันทึกแล้วรวมถึง WAL และตรวจความสมบูรณ์ของสำเนา ใช้ชื่อไฟล์ใหม่เสมอ คำสั่ง restore เขียนไปยังปลายทางที่กำหนด อย่าเขียนทับฐานที่กำลังใช้งาน:

```powershell
$data = Join-Path $env:LOCALAPPDATA 'DiscordBot'
.\discord-bot-windows-amd64.exe backup -db "$data\data\bot.db" -out "$data\backups\before-update.db"
.\discord-bot-windows-amd64.exe restore -from "$data\backups\before-update.db" -out "$data\recovery\bot.db"
```

กู้ลงโฟลเดอร์แยก หยุดบอท แล้วเปิดสำเนาด้วย `DB_PATH=recovery/bot.db` ตรวจ `/setup`, Ticket, เวลาห้องเสียงและการเตือนที่ค้างอยู่ ห้ามเปิดสองตัวด้วย Token เดียวกัน

สำหรับ systemd ฐานข้อมูลอยู่ที่ `/var/lib/discord-bot/bot.db` สำรองและกู้ด้วยผู้ใช้ `discord-bot`. หยุด service ก่อนสลับไฟล์ เก็บฐานเดิมพร้อม `-wal` และ `-shm` ไว้ด้วยกัน วางสำเนาที่กู้แล้ว ณ ตำแหน่งฐานก่อนเริ่ม service

ก่อนอัปเกรด schema บอทสร้างสำเนาข้างฐานเดิมชื่อ `*.pre-migration-*.bak` การสร้างสำเนาอัตโนมัติครั้งใหม่เก็บไม่เกิน 5 ชุดและตัดชุดที่เก่ากว่า 30 วัน สำเนาที่สร้างเองให้ผู้ดูแลกำหนดวันลบและจำกัดสิทธิ์อ่าน เก็บ `.env` แยกจากฐานข้อมูล

## ย้อนรุ่น

ย้อนรุ่นจะแทนที่ข้อมูลที่เกิดขึ้นหลังอัปเดต สำรองข้อมูลล่าสุดก่อน ใช้เมื่อหยุดบอทแล้ว:

```powershell
.\discord-bot-windows-amd64.exe rollback --yes
```

สำหรับ service ใช้ `sudo discord-bot rollback --yes`. ระบบเก็บชุดก่อนย้อนใน `backups/versions` ใต้โฟลเดอร์ข้อมูล หรือ `/opt/discord-bot/rollback` บน service หากย้อนถึง v1.0.0 ใช้ `sudo bash /opt/discord-bot/scripts/update.sh --rollback --yes` เมื่อต้องการสลับกลับ

## Ticket และข้อมูลลับ

ถ้าบอททำงานโดยไม่มี `.env` ในโฟลเดอร์ อาจรับค่าจาก environment ของโปรเซสหรือ `/etc/discord-bot.env` ใน systemd ค่าหมวดหมู่ ยศทีมงาน ห้องบันทึกและหมายเลข Ticket อยู่ใน SQLite ตรวจ `db_path` ด้วย `-check` ตามวิธีเริ่มเดิมก่อนแก้ค่า การเปิดจากคนละโฟลเดอร์อาจชี้ `data/bot.db` คนละไฟล์

ห้ามส่ง Bot Token, `.env`, ฐานข้อมูล หรือเนื้อหา Ticket ในรายงานปัญหา จำกัดสิทธิ์อ่านไฟล์เหล่านี้เฉพาะผู้ดูแลและบัญชีที่รันบอท
