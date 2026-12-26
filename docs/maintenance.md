# ดูแลระบบ

[กลับหน้าแรก](../README.md) · [ติดตั้ง](installation.md) · [การใช้งาน](usage.md)

## ตั้งค่าและตรวจระบบ

ตัวแปร environment มีผลเหนือ `.env` ใช้ `-check -env-file path/to/file` เพื่อตรวจค่าจากไฟล์ที่ระบุ คำสั่งนี้ยังตรวจว่ามีคีย์ขอบเขตเซิร์ฟเวอร์เดิมใน environment หรือไม่ บอทใช้ `DISCORD_TOKEN` เดียวสำหรับทุกเซิร์ฟเวอร์ที่เชิญเข้ามา และลงทะเบียนคำสั่งแบบ global

หากพบ `DISCORD_GUILD_ID`, `MULTI_GUILD` หรือ `BOT_ALLOWED_GUILDS` บอทจะหยุดก่อนเริ่มให้บริการ ตรวจว่าเซิร์ฟเวอร์ที่เชิญบอทตรงกับขอบเขตที่ต้องการ แล้วนำคีย์ทั้งสามออกจาก environment และ `.env` ที่ใช้ก่อนเปิดใหม่

### รายการ ENV

| ตัวแปร | จำเป็นหรือค่าเริ่มต้น | ผล / การย้ายค่าจากรุ่นเดิม |
| --- | --- | --- |
| `DISCORD_TOKEN` | จำเป็น | Bot Token จาก Developer Portal เก็บเป็นความลับ |
| `DB_PATH` | `data/bot.db` | ฐานข้อมูล Ticket, Party, Voice และค่าตั้ง Discord ใช้ path เดิมตอนอัปเกรด systemd ใช้ `/var/lib/discord-bot/bot.db` |
| `TICKET_TRANSCRIPTS_ENABLED`, `MESSAGE_LOGS_ENABLED` | `false` | ใช้กับการตรวจ Message Content Intent แบบออฟไลน์ |
| `MEMBER_LOGS_ENABLED`, `WELCOME_ENABLED` | `false` | ใช้กับการตรวจ Server Members Intent แบบออฟไลน์ |
| `BOT_DENIED_MODULES` | ไม่มี | จำกัดฟีเจอร์รายเซิร์ฟ เช่น `123456789012345678:party,223456789012345678:ticket_no_archive` |
| `BOT_STATUS` | `/help` | ข้อความกิจกรรมบนโปรไฟล์บอท |

เมื่อเปิดบอท ระบบตรวจ Gateway Intents จาก Discord ส่วนสถานะฟีเจอร์ใช้ค่าที่บันทึกใน SQLite แยกตามเซิร์ฟเวอร์ ผู้ดูแลเปลี่ยนค่าได้ผ่าน `/setup`

ตรวจ config ก่อนอัปเดตด้วยคำสั่งต่อไปนี้

```sh
discord-bot -check -env-file /path/to/config
```

- `-check` ตรวจรูปแบบ config ตัวแปรที่ขาดหรืออาจสะกดผิด ขอบเขตคำสั่งและ intents แบบออฟไลน์
- `-doctor` ตรวจตำแหน่ง SQLite และอ่านฐานเดิมเพื่อตรวจความสมบูรณ์ หากยังไม่มีฐานระบบจะแจ้งเตือน ให้ตรวจ `DB_PATH` ก่อนเปิดบอทที่เคยใช้งานแล้ว
- `-doctor` ตรวจ Token และเชื่อม Gateway ชั่วคราวเพื่อรอการตอบกลับ heartbeat โดยไม่ลงทะเบียนคำสั่งหรือเปิดฟีเจอร์ ควรใช้เมื่อบอทหยุดอยู่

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

เรียก `discord-bot status -db PATH` กับไฟล์ SQLite ที่มีอยู่เพื่อตรวจรุ่นแบบอ่านอย่างเดียว ตอนเปิดบอทระบบตรวจ Baseline และประวัติของ Core กับทุก Feature ที่ติดตั้งก่อนเริ่มให้บริการ ถ้าต้องปรับฐานที่รองรับ ระบบจะสำรองและตรวจสำเนาก่อนเปลี่ยน schema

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

## ล้างฐานข้อมูลด้วย Reset

หยุดบอทและปิดโปรแกรมที่ใช้ฐานนี้ก่อน ตรวจ `status` และตำแหน่ง `-db` ให้ตรงกับฐานที่ต้องการล้าง คำสั่งนี้ลบข้อมูลทุกเซิร์ฟเวอร์ในฐานเดียวกัน ใช้ชื่อสำเนาใหม่สำหรับ `-backup` เสมอ ห้ามใช้ชื่อที่ลงท้ายด้วย `-wal`, `-shm` หรือ `-journal` พาธสัมพัทธ์อ้างอิงโฟลเดอร์ที่รันคำสั่ง

```powershell
$bot = '.\discord-bot-windows-amd64.exe'
$data = Join-Path $env:LOCALAPPDATA 'DiscordBot'
$db = Join-Path $data 'data\bot.db'
$copy = Join-Path $data 'backups\before-reset.db'
& $bot status -db $db
```

หากต้องการยกเลิก ให้หยุดที่ขั้นตอนนี้ เมื่อยืนยันด้วย `-confirm RESET` เท่านั้น ระบบจะล็อกฐาน สร้างสำเนาใหม่ เปิดตรวจด้วย SQLite และล้างฐานที่พาธเดิม หากล็อกไม่ได้ มีไฟล์สำเนาอยู่แล้ว หรือการสร้างและตรวจสำเนาล้มเหลว ระบบจะหยุดก่อนล้างข้อมูล

```powershell
& $bot reset -db $db -backup $copy -confirm RESET
& $bot status -db $db
```

ก่อนเริ่มบอทอีกครั้ง ฐานที่ล้างสำเร็จจะแสดง `empty` หากต้องการกู้คืน ให้รัน `& $bot restore -from $copy -out "$data\recovery\before-reset.db"` แล้วตรวจข้อมูลด้วยบอทรุ่นที่เข้ากันกับสำเนา การกู้ฐานเก่าจะคงรุ่นเดิมไว้

## ย้อนรุ่น

ย้อนรุ่นจะแทนที่ข้อมูลที่เกิดขึ้นหลังอัปเดต สำรองข้อมูลล่าสุดก่อน ใช้เมื่อหยุดบอทแล้ว:

```powershell
.\discord-bot-windows-amd64.exe rollback --yes
```

สำหรับ service ใช้ `sudo discord-bot rollback --yes` ระบบเก็บชุดก่อนย้อนใน `backups/versions` ใต้โฟลเดอร์ข้อมูล หรือ `/opt/discord-bot/rollback` บน service ตรวจว่ารุ่นโปรแกรม การตั้งค่า และฐานมาจากชุดเดียวกันเสมอ

## Ticket และข้อมูลลับ

ถ้าบอททำงานโดยไม่มี `.env` ในโฟลเดอร์ อาจรับค่าจาก environment ของโปรเซสหรือ `/etc/discord-bot.env` ใน systemd ค่าหมวดหมู่ ยศทีมงาน ห้องบันทึกและหมายเลข Ticket อยู่ใน SQLite ตรวจ `db_path` ด้วย `-check` ตามวิธีเริ่มเดิมก่อนแก้ค่า การเปิดจากคนละโฟลเดอร์อาจชี้ `data/bot.db` คนละไฟล์

ห้ามส่ง Bot Token, `.env`, ฐานข้อมูล หรือเนื้อหา Ticket ในรายงานปัญหา จำกัดสิทธิ์อ่านไฟล์เหล่านี้เฉพาะผู้ดูแลและบัญชีที่รันบอท


## Retire `BOT_DENIED_MODULES` safely

A normal start, explicit `-env-file` check, or interactive setup stops if `BOT_DENIED_MODULES` is present in the process environment or selected file, including an empty value. Preserve each `GUILD_ID:group` entry in SQLite before removing the old key.

Stop the bot and use the same data directory and database path that the next start will use. Run one command for every prior restriction:

```text
discord-bot --data-dir PATH policy set -db data/bot.db -actor OWNER_DISCORD_ID -guild GUILD_ID -group GROUP_KEY -restricted true
```

The command opens a supported baseline SQLite database; if the named path is new, it installs a fresh baseline. The restriction and audit event commit together. It reads the effective value back and confirms the latest matching audit event. Output includes actor, UTC timestamp, Guild, group, previous result, and new result. The offline `-actor` value is supplied by the operator and is not an OAuth-authenticated identity.

Inspect current active restrictions and audit history:

```text
discord-bot --data-dir PATH policy list -db data/bot.db
```

Check that every source entry appears as `restricted=true` under Active SQLite restrictions, and that its history shows the expected actor, Guild, group, and `new=true`. Active restrictions are listed independently from the 100 most recent audit events. Run the set command again if needed; matching state is verified without creating a duplicate history row.

After checking every entry, remove `BOT_DENIED_MODULES` from both the process environment and the selected configuration file, then start the bot. Keep the database with the application and configuration during upgrade or rollback. Audit history remains stored while `BOT_OWNER_ID` is unset; owner requests are denied and stored restrictions continue to apply. Configure `BOT_OWNER_ID` again to view the history in the Owner Dashboard.

The `member_logs` and `message_logs` keys remain valid and inherit a restriction on `logs`. For Ticket archive policy, use `ticket_archive_channel`, `ticket_archive_dm`, or `ticket_archive_no_archive` to restrict modes separately. `ticket_archive_dm` applies to primary DM delivery and optional DM copies. A restriction on `tickets` covers all three modes.

When checking older configuration entries, replace a `ticket_transcripts` denial with both `ticket_archive_channel` and `ticket_archive_dm`, and replace `ticket_no_archive` with `ticket_archive_no_archive`. A supported SQLite database upgrade applies the same conversion to existing restrictions and retains previous audit history. If a guild used the old fallback DM behavior, the administrator must explicitly select a close policy after upgrade.
