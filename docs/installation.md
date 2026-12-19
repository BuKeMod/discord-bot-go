# ติดตั้ง

[กลับหน้าแรก](../README.md) · [การใช้งาน](usage.md) · [ดูแลระบบ](maintenance.md)

## เตรียม Discord

1. สร้าง Application และ Bot ใน [Discord Developer Portal](https://discord.com/developers/applications) แล้วเก็บ Bot Token เป็นความลับ
2. เชิญบอทด้วย scope `bot` และ `applications.commands` ให้สิทธิ์ View Channels และ Send Messages ในห้องทดสอบ
3. โดยค่าเริ่มต้น บอทรับทุกเซิร์ฟเวอร์ที่เชิญเข้ามา จำกัดเซิร์ฟได้ด้วย `BOT_ALLOWED_GUILDS` ดู [การตั้งค่า ENV](maintenance.md#รายการ-env)

## ดาวน์โหลดและเปิดครั้งแรก

ดาวน์โหลดไฟล์สำหรับรุ่น v1.1.0 ขึ้นไปจาก [GitHub Releases](https://github.com/BuKeMod/discord-bot-go/releases) หากยังไม่พบรุ่นนี้ ให้ใช้คู่มือที่แนบมากับรุ่นที่ดาวน์โหลด ตารางนี้แสดงชื่อไฟล์เดี่ยว ส่วนแพ็กเกจใช้ชื่อเช่น `discord-bot-v1.1.0-windows-amd64.zip` และ `discord-bot-v1.1.0-linux-arm64.tar.gz`

| ระบบ | Intel / AMD 64 บิต | ARM64 |
| --- | --- | --- |
| Windows | `discord-bot-windows-amd64.exe` | `discord-bot-windows-arm64.exe` |
| Linux | `discord-bot-linux-amd64` | `discord-bot-linux-arm64` |
| macOS | `discord-bot-darwin-amd64` | `discord-bot-darwin-arm64` (Apple Silicon) |

แตกไฟล์ archive ในโฟลเดอร์ที่เขียนได้ สำหรับ binary เดี่ยวเปิด terminal ในโฟลเดอร์ที่เก็บไฟล์ แล้วรันคำสั่งที่ตรงกับเครื่อง:

| ระบบ | คำสั่ง |
| --- | --- |
| Windows Intel / AMD | `.\discord-bot-windows-amd64.exe` ใน PowerShell |
| Windows ARM64 | `.\discord-bot-windows-arm64.exe` ใน PowerShell |
| macOS Apple Silicon | `./discord-bot-darwin-arm64` |
| macOS Intel | `./discord-bot-darwin-amd64` |
| Linux Intel / AMD | `./discord-bot-linux-amd64` |
| Linux ARM64 | `./discord-bot-linux-arm64` |

หากแตกแพ็กเกจ Linux ให้ใช้ `./bin/discord-bot-linux-amd64` หรือ `./bin/discord-bot-linux-arm64` หาก Linux หรือ macOS แจ้ง Permission denied ให้รัน `chmod +x ชื่อไฟล์` แล้วเปิดใหม่ ไฟล์เดี่ยวไม่ต้องติดตั้ง Go

เมื่อโปรแกรมถาม ให้กรอก Bot Token แล้วกด Enter (ตัวอักษรจะไม่แสดง) โปรแกรมตรวจ Token กับ Discord แสดงลิงก์เชิญ บันทึก `.env` แล้วเริ่มบอทและลงทะเบียนคำสั่ง รอ `bot started` แล้วลอง `/ping`. กด Ctrl+C เพื่อหยุด

รุ่นแจกจ่ายเก็บ config และฐานข้อมูลในโฟลเดอร์ข้อมูลถาวร:

| ระบบ | โฟลเดอร์ |
| --- | --- |
| Windows | `%LOCALAPPDATA%\DiscordBot` |
| Linux | `$XDG_DATA_HOME/discord-bot` หรือ `~/.local/share/discord-bot` |
| macOS | `~/Library/Application Support/DiscordBot` |

เก็บ `.env` และฐานข้อมูลอย่างปลอดภัย ทั้งสองอย่างอาจมีข้อมูลลับหรือข้อมูลเซิร์ฟเวอร์

## ติดตั้ง Ubuntu เป็น service

ตัวติดตั้งออนไลน์ v1.1.0 จะทำงานหลัง release เผยแพร่แล้ว ต้องมี curl, tar, sha256sum, sudo และ systemd:

```sh
curl -fsSL https://raw.githubusercontent.com/BuKeMod/discord-bot-go/v1.1.0/scripts/get.sh | bash
```

สำหรับ release ที่ CI สร้าง GitHub build attestation แล้ว ใช้สคริปต์รุ่นที่รองรับด้วย `bash get.sh --require-provenance` เมื่อมี GitHub CLI โหมดนี้ตรวจ repository, workflow และ tag ก่อนแตกไฟล์หรือรันโปรแกรม สำหรับไบนารีที่ดาวน์โหลดเอง ใช้ `gh attestation verify <ไฟล์> --repo BuKeMod/discord-bot-go --signer-workflow BuKeMod/discord-bot-go/.github/workflows/ci.yml --source-ref refs/tags/<tag>`

แพ็กเกจ tar.gz มีสคริปต์สำหรับติดตั้งออฟไลน์ด้วย แตกไฟล์แล้วรันจากโฟลเดอร์แพ็กเกจ หากยังไม่มี config ให้สร้างก่อน จากนั้นติดตั้ง:

```sh
./bin/discord-bot-linux-amd64 --data-dir . -setup
bash scripts/install.sh
```

เปลี่ยน `amd64` เป็น `arm64` ตามเครื่อง หากเคยรันบอทในฐานะผู้ใช้ ให้หยุดบอท สำรอง `.env` และ `data/bot.db` แล้วนำสำเนาที่ปิดเรียบร้อยเข้าโฟลเดอร์แพ็กเกจ จากนั้นรันตัวติดตั้งจากบัญชีที่อ่านไฟล์เหล่านี้ได้ เพื่อให้ service นำข้อมูลเดิมเข้าได้ ตัวติดตั้งและตัวอัปเดตตรวจไบนารีและความพร้อมด้วยบัญชี `discord-bot`

ตรวจ service และ log:

```sh
sudo systemctl status discord-bot
sudo journalctl -u discord-bot -n 50 --no-pager
```

service ใช้ config ที่ `/etc/discord-bot.env` และ SQLite ที่ `/var/lib/discord-bot/bot.db`. ตัวติดตั้งคัดลอกฐานข้อมูลที่ตรวจความสมบูรณ์จาก `data/bot.db` เมื่อฐานปลายทางยังไม่มี โดยคงต้นฉบับไว้ หากพบ WAL หรือ journal โดยไม่มีฐานหลัก ให้กู้ข้อมูลก่อนติดตั้ง หากกำหนด `DB_PATH` ไปที่อื่น ให้หยุด service และย้ายข้อมูลก่อนติดตั้ง

## อัปเกรดจาก v1.0.0

หยุดบอทและสำรองข้อมูลเดิมก่อนเปิด binary ใหม่ โหมดเริ่มต้นตรวจโฟลเดอร์ที่รัน โฟลเดอร์โปรแกรม และตำแหน่งข้อมูลถาวร หากพบหลายชุด เลือกชุดข้อมูลตามหมายเลข Enter เพื่อยกเลิก หากปลายทางยังไม่มีข้อมูล ให้ตอบ `y` เพื่อคัดลอกพร้อมตรวจฐานข้อมูล หรือ `n` เพื่อใช้ตำแหน่งเดิม ต้นฉบับยังคงอยู่

หากตั้ง `DB_PATH` เป็น absolute path หรือเก็บ config นอกตำแหน่งที่ตรวจพบ ให้ส่ง `--data-dir "โฟลเดอร์ที่มี .env"` เป็นตัวเลือกแรกทุกครั้ง รวมถึงตอนอัปเดต การรันจาก source หรือกำหนด `DISCORD_TOKEN`/`DB_PATH` ใน environment จะใช้โฟลเดอร์ที่รันเป็นหลัก รายละเอียดการอัปเดตและการย้อนรุ่นอยู่ใน [คู่มือดูแลระบบ](maintenance.md)

## ติดตั้งจาก source

ต้องมี Go 1.26 ขึ้นไปและ source checkout:

```sh
go run ./cmd/botdev run
```

ดูวิธีพัฒนาใน [คู่มือพัฒนา](development.md).
