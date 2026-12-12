# Personal Discord Bot (Go)

บอท Discord สำหรับจัดการสมาชิก นัดเล่นเกม เปิด Ticket และบันทึกกิจกรรม ข้อมูลเก็บใน SQLite

[เริ่มใช้งาน](#เริ่มใช้งาน) · [เปิดตลอดเวลาบน Ubuntu](#เปิดตลอดเวลาบน-ubuntu) · [ตั้งค่าใน Discord](#ตั้งค่าใน-discord) · [สำรองและกู้ข้อมูล](#สำรองและกู้ข้อมูล) · [เพิ่มคำสั่ง](#เพิ่มคำสั่ง) · [Build](#build) · [อัปเดตและตั้งค่า](#อัปเดตและตั้งค่า)

## เริ่มใช้งาน

### ตั้งค่า Discord ครั้งแรก

1. สร้าง Application และ Bot ใน [Discord Developer Portal](https://discord.com/developers/applications) แล้วเก็บ Bot Token ไว้ส่วนตัว
2. เชิญบอทเข้าเซิร์ฟเวอร์ด้วย scope `bot` และ `applications.commands` ให้บอทมี **View Channels** และ **Send Messages** ในห้องทดสอบ
3. เปิด Developer Mode ใน Discord คลิกขวาที่ชื่อเซิร์ฟเวอร์แล้วคัดลอก Server ID

### เลือกไฟล์ดาวน์โหลด

เมื่อมีรุ่นเผยแพร่แล้ว ให้เปิด [GitHub Releases](https://github.com/BuKeMod/discord-bot-go/releases) เลือกไฟล์ตามตารางแล้วแตกไฟล์ก่อนเปิด ถ้ายังไม่มีรุ่นเผยแพร่ให้ใช้วิธีรันจาก source ด้านล่าง

| ระบบ | Intel / AMD 64 บิต | ARM64 |
| --- | --- | --- |
| Windows | `windows-amd64.zip` | `windows-arm64.zip` |
| Ubuntu / Linux | `linux-amd64.tar.gz` | `linux-arm64.tar.gz` |
| macOS | `darwin-amd64.tar.gz` | `darwin-arm64.tar.gz` สำหรับ Apple Silicon |

ดูส่วนท้ายของชื่อ เช่น `discord-bot-v1.2.3-windows-amd64.zip` ตัวเลขเป็นตัวอย่าง ดาวน์โหลด `SHA256SUMS` ของรุ่นเดียวกัน เทียบค่าจาก `Get-FileHash .\discord-bot-v1.2.3-windows-amd64.zip` ใน PowerShell, `sha256sum` บน Linux หรือ `shasum -a 256` บน macOS กับบรรทัดชื่อไฟล์นั้น ถ้าค่าไม่ตรงให้หยุดก่อนเปิด

### เปิดบอทด้วยคำสั่งเดียว

สำหรับแพ็กเกจ Linux ให้ดู [ขั้นตอนแตกไฟล์ Ubuntu](#เปิดจากแพ็กเกจ-ubuntu) ส่วนไฟล์เดี่ยวและแพ็กเกจอื่นให้เปิด terminal ในโฟลเดอร์ที่เขียนไฟล์ได้ เลือก **หนึ่งคำสั่ง** ตามไฟล์ที่มี เครื่องที่ใช้ binary ไม่ต้องติดตั้ง Go

| สิ่งที่มี | คำสั่ง |
| --- | --- |
| Windows บน Intel หรือ AMD | `.\discord-bot-windows-amd64.exe` ใน PowerShell หรือดับเบิลคลิกไฟล์ |
| macOS บน Apple Silicon | `./discord-bot-darwin-arm64` |
| Ubuntu บน Intel หรือ AMD | `./discord-bot-linux-amd64` |
| Source จาก GitHub และ Go 1.26 ขึ้นไป | `go run ./cmd/botdev run` จากรากโปรเจกต์ |

เปลี่ยน `amd64` เป็น `arm64` สำหรับ Windows หรือ Linux บน ARM64 ส่วน Mac Intel ใช้ `darwin-amd64` หากขึ้น Permission denied ให้ใช้ `chmod +x` ตามด้วยชื่อไฟล์

1. วาง **Bot Token** แล้วกด Enter ระหว่างกรอกจะไม่เห็นตัวอักษร
2. วาง **Server ID** แล้วกด Enter ถ้าต้องการยกเลิก ให้เว้นว่างแล้วกด Enter
3. โปรแกรมตรวจ token และการเข้าถึงเซิร์ฟเวอร์กับ Discord ก่อนบันทึก `.env` แล้วเปิดบอทและลงทะเบียนคำสั่ง รอ `bot started` แล้วลอง `/ping`

กด Ctrl+C เพื่อหยุด ครั้งถัดไปใช้คำสั่งเดิมจาก **โฟลเดอร์เดิม** เพราะโปรแกรมอ่าน `.env` และเก็บ `data/bot.db` ในโฟลเดอร์ที่รัน เก็บ `.env` เป็นความลับ ทุกครั้งที่เปิด โปรแกรมจะเทียบกับ Discord และเขียนเฉพาะเมื่อมีการเปลี่ยนแปลง คำสั่งเก่าจะคงอยู่จนกว่าจะสั่งลบ

### เปิดจากแพ็กเกจ Ubuntu

ใช้ `uname -m` เพื่อเลือกไฟล์ ถ้าขึ้น `x86_64` ใช้ `amd64` ถ้าขึ้น `aarch64` ใช้ `arm64`

```sh
version=v1.2.3  # เปลี่ยนเป็นรุ่นที่ดาวน์โหลด
arch=amd64  # เปลี่ยนเป็น arm64 ตามเครื่อง
mkdir discord-bot
tar -xzf "discord-bot-$version-linux-$arch.tar.gz" -C discord-bot
cd discord-bot
"./bin/discord-bot-linux-$arch"
```

กรอกสองค่าเหมือนด้านบน ครั้งถัดไปรันเฉพาะไฟล์ใน `bin/` จากโฟลเดอร์ `discord-bot` เช่น `./bin/discord-bot-linux-amd64`

### ตั้งค่าใหม่และตรวจปัญหา

เติมตัวเลือกท้ายคำสั่งเปิดบอท เช่น `.\discord-bot-windows-amd64.exe -doctor` หรือ `go run ./cmd/botdev run -check`

| ตัวเลือก | ผลลัพธ์ |
| --- | --- |
| `-setup` | ตรวจและเปลี่ยน token กับ Server ID ใน `.env` แล้วออก เก็บการตั้งค่าอื่นไว้ เปิดบอทอีกครั้งเพื่อเริ่มใช้ |
| `-check` | ตรวจรูปแบบ config รายชื่อคำสั่ง ขอบเขต และ intents โดยไม่ต่อ Discord |
| `-doctor` | ตรวจแบบเดียวกับ `-check` พร้อมทดสอบสิทธิ์เขียนในตำแหน่ง SQLite ตรวจ token และการเข้าถึงเซิร์ฟเวอร์ โดยไม่ลงทะเบียนหรือเปิด Gateway |
| `-version` | แสดงเวอร์ชัน ระบบ และ CPU |
| `-plan` | ดูรายการเปลี่ยนแปลงจาก Discord โดยไม่เขียน |
| `-register` | ซิงก์คำสั่งแล้วออก |
| `-sync-commands=false` | เปิดบอทที่ตั้งค่าแล้วโดยข้ามการลงทะเบียน |

ตัวแปร environment มีผลเหนือ `.env` ถ้ากำหนด token หรือ Server ID ผ่าน environment ให้แก้ที่นั่น ใช้ `-check -env-file path/to/file` เพื่อตรวจไฟล์โดยไม่อ่าน environment โหมดหลายเซิร์ฟเวอร์ให้แก้ config โดยตรงและ `-doctor` จะข้ามการตรวจรายเซิร์ฟเวอร์

เมื่อรัน binary แบบไม่มี terminal โปรแกรมจะไม่ถามข้อมูลและไม่ลงทะเบียนเอง หากต้องการลงทะเบียนพร้อมเปิดให้ใช้ `-sync-commands` ส่วน systemd เรียก `-register` ก่อนเปิดอยู่แล้ว

## ตั้งค่าใน Discord

1. ลอง `/ping` แล้วเปิด `/help` เพื่อดูตัวอย่างตามหมวด ระบบแสดงเฉพาะคำสั่งที่สิทธิ์และกลุ่มในเซิร์ฟเวอร์อนุญาต
2. ผู้ดูแลที่มี **Administrator** เปิด `/setup` เลือกห้องต้อนรับ ห้อง log รวม และห้องบันทึก Ticket แต่ละรายการบันทึกทันทีในเซิร์ฟเวอร์ปัจจุบัน เลือกห้องบันทึกที่จำกัดผู้เข้าถึง
3. ใช้ `/module` เปิดหรือปิดกลุ่ม แล้วตรวจอีกครั้งด้วยบัญชีสมาชิก หากต้องการเปิดให้เลือกรับยศ ให้เปิด Roles ทั้งใน config และ `/module` แล้วเพิ่มยศที่อนุญาตผ่าน `/roleconfig`

![ตัวอย่างสถานะและเมนูจากการทดสอบ /setup ด้วยข้อมูลจำลอง](setup-preview.svg)

การเลือกห้อง Logs จะตั้งห้องสำหรับเสียง ข้อความ สมาชิก และการดูแลเซิร์ฟเวอร์พร้อมกัน หากไม่ได้ตั้งห้อง Ticket แยก ระบบอาจส่งประวัติไปที่ห้องดูแลเซิร์ฟเวอร์ จึงควรเลือกห้อง Ticket ที่จำกัดสิทธิ์ก่อนเปิดบันทึกประวัติ

การเลือกห้องไม่เปลี่ยนค่าใน `.env` หรือเปิด privileged intents ให้เอง ดู [ตารางการตั้งค่า](#อัปเดตและตั้งค่า) ก่อนเปิด Welcome, Logs และ Ticket transcripts ตรวจสิทธิ์ในห้องปลายทางด้วย เพราะแต่ละห้องอาจกำหนดสิทธิ์ต่างกัน

### เมื่อบอทไม่ตอบ

| อาการ | สิ่งที่ควรลอง |
| --- | --- |
| ไม่เห็น `/ping` | ตรวจ Server ID ด้วย `-doctor` แล้วดู `-plan` และซิงก์ด้วย `-register` |
| สมาชิกไม่เห็นคำสั่งหรือปุ่มเดิมใช้ไม่ได้ | ตรวจกลุ่มใน `/module` และสิทธิ์ของสมาชิกในห้องนั้น |
| ตั้งห้องแล้วไม่มีข้อความ | ตรวจ View Channel, Send Messages และ Embed Links ในห้องปลายทาง ตรวจ intents ด้วย `-check` แล้วเริ่มบอทใหม่หลังแก้ config |
| คำสั่งหมดเวลา | ตรวจว่ามีผลเกิดขึ้นแล้วหรือยังก่อนสั่งซ้ำ แจ้งชื่อคำสั่งและเวลาที่พบปัญหากับผู้ดูแล ห้ามส่ง Bot Token |

## เปิดตลอดเวลาบน Ubuntu

หยุดบอทที่เปิดใน terminal แล้วรันจากโฟลเดอร์ที่แตกแพ็กเกจ ตัวติดตั้งจะลงทะเบียนคำสั่ง เปิดบอท และตั้งให้เริ่มเองหลัง reboot

```sh
bash scripts/install.sh
```

ดูสถานะด้วย `sudo systemctl status discord-bot` และดู log ด้วย `sudo journalctl -u discord-bot -n 50 --no-pager`
config อยู่ที่ `/etc/discord-bot.env` ส่วน SQLite อยู่ที่ `/var/lib/discord-bot/bot.db`

ตัวติดตั้งจะสร้างสำเนา SQLite ที่ตรวจความสมบูรณ์แล้วจาก `data/bot.db` เมื่อปลายทางยังไม่มีฐานข้อมูล และเก็บต้นฉบับไว้ ถ้ามีไฟล์ WAL หรือ journal ค้างแต่ไม่มีฐานข้อมูลหลัก ให้กู้ข้อมูลก่อนติดตั้ง ถ้าใช้ `DB_PATH` ที่อื่น ให้หยุดบอทและย้ายข้อมูลก่อนติดตั้ง

## สำรองและกู้ข้อมูล

ตัวอย่างสำหรับ PowerShell บน Windows เปลี่ยนชื่อโปรแกรมและ `-db` ให้ตรงกับเครื่องและ `DB_PATH` ที่ใช้จริง สั่งได้โดยไม่ต้องใส่ Bot Token

```powershell
.\discord-bot-windows-amd64.exe backup -db data/bot.db -out backups/before-update.db
.\discord-bot-windows-amd64.exe restore -from backups/before-update.db -out recovery/bot.db
```

- สำรองได้ขณะบอททำงาน คำสั่งเก็บข้อมูลที่ SQLite บันทึกแล้วรวมถึงส่วนที่ยังอยู่ใน WAL และตรวจความสมบูรณ์ของสำเนา ใช้ชื่อไฟล์ใหม่เสมอ
- กู้ลงโฟลเดอร์แยกก่อน หยุดบอทเดิมแล้วตั้ง `DB_PATH=recovery/bot.db` เพื่อเปิดจากสำเนา ตรวจ `/setup`, Ticket, เวลาห้องเสียงและการเตือนที่ค้างอยู่ ห้ามเปิดสองตัวด้วย token เดียวกัน
- systemd ใช้ `/var/lib/discord-bot/bot.db` ให้สำรองและกู้ด้วยผู้ใช้ `discord-bot` หยุด service ก่อนสลับไฟล์ เก็บฐานเดิมพร้อมไฟล์ `-wal` และ `-shm` ที่มีอยู่ไว้ด้วยกัน และวางสำเนาที่กู้แล้วแทนที่ตำแหน่งเดิมก่อนเริ่ม service
- ก่อนอัปเกรด schema บอทเก็บสำเนาข้างฐานเดิมชื่อ `*.pre-migration-*.bak` เมื่อสร้างสำเนาอัตโนมัติครั้งใหม่จะเก็บไม่เกิน 5 ชุดและตัดชุดที่เก่ากว่า 30 วัน สำเนาที่สร้างเองให้ผู้ดูแลกำหนดวันลบและจำกัดสิทธิ์อ่านเฉพาะผู้ดูแลระบบกับบัญชีที่รันบอท เก็บ `.env` แยกจากฐานข้อมูล

## เพิ่มคำสั่ง

```sh
go run ./cmd/botdev new hello
```

แก้ `features/hello/feature.go` เพียงไฟล์เดียว เช่น

```go
func New(_ feature.Dependencies) feature.Module {
    return feature.Text("hello", "utility", "ทักทายสมาชิก", "สวัสดีครับ!")
}
```

ใช้ชื่อโฟลเดอร์และคำสั่งแบบ `lower_snake_case` เช่น `daily_quote` เริ่มด้วย a–z ยาวไม่เกิน 32 ตัว ห้ามใช้คำสงวน Go หรือชื่อที่ต่างกันแค่ตัวพิมพ์เล็กใหญ่ ชื่อกลุ่มอย่าง `utility` ใช้กับ `/help` และ `/module`

หยุดบอทเดิมแล้วใช้ `go run ./cmd/botdev run` เพื่อค้นหาฟีเจอร์ ซิงก์ และเปิดบอทในคำสั่งเดียว เก็บ `features/catalog_generated.go` ที่สร้างอัตโนมัติพร้อมโค้ด ถ้าแก้เฉพาะข้อความตอบกลับ แค่เปิดบอทใหม่ก็ใช้ได้โดยไม่ต้องเขียนคำสั่งไป Discord

### ดูความเปลี่ยนแปลงและลบคำสั่งเก่า

| งาน | คำสั่งจาก source |
| --- | --- |
| ตรวจรายชื่อในเครื่อง | `go run ./cmd/botdev run -check` |
| ดูความต่างกับ Discord | `go run ./cmd/botdev run -plan` |
| ดูผลรวมถึงคำสั่งที่จะลบ | `go run ./cmd/botdev run -plan -prune` |
| ซิงก์พร้อมลบคำสั่งเก่าแล้วออก | `go run ./cmd/botdev run -register -prune` |

ใช้ตัวเลือกเดียวกันกับ binary ได้ ดู `scope`, `add`, `edit`, `unchanged` และ `kept_until_prune` ใน log คำสั่งที่นำออกจากโค้ดจะหายจาก `/help` แต่ยังปรากฏใน Discord จนกว่าจะซิงก์ด้วย `-prune` ซึ่งลบ **ทุก slash command ของแอปที่ไม่มีในชุดปัจจุบัน** ภายใน scope นั้น ตรวจรายการ `remove` ก่อนเสมอ

ค่าเริ่มต้นซิงก์เฉพาะ Server ID ที่ตั้งไว้ การย้ายไป global ให้ตั้ง `GLOBAL_COMMANDS=true` แล้วตรวจ `-plan -clear-guild` ก่อนใช้ `-register -clear-guild` เพื่อเก็บกวาด slash commands ของ guild เดิม หากย้ายกลับให้ตั้ง `GLOBAL_COMMANDS=false` แล้วใช้ `-plan -clear-global` ก่อน `-register -clear-global` การล้าง global มีผลทุกเซิร์ฟเวอร์ หากซิงก์ล้มเหลว ให้แก้สาเหตุแล้วรันคำสั่งเดิมอีกครั้ง โปรแกรมจะอ่านสถานะล่าสุดก่อนทำต่อ

<details>
<summary>โครงสร้างฟีเจอร์และการทดสอบ</summary>

- `features/<name>/feature.go` export `New(d feature.Dependencies) feature.Module` ให้ประกาศคำสั่งและ handler ใน `New` ส่วนงาน Discord และ SQLite ทำใน handler หรือ lifecycle hook เพราะตอนตรวจ config และลงทะเบียนยังไม่มี session หรือ store
- ใช้ `Group` จาก `internal/guildmodule/groups.go` เพื่อให้ฟีเจอร์อยู่ใน `/help` และจัดการได้จาก `/module` คง group key เดิมเพื่ออ่านค่าจาก SQLite
- ปุ่มประกาศ `ComponentPrefix` ที่ไม่ซ้ำและ `ComponentHandler` ส่วน event hook ที่เคารพสวิตช์ราย guild ใช้ `Store.IsModuleEnabled` และขอ privileged intents ผ่าน config
- `internal/feature/` ดูแล registry และสิทธิ์คำสั่ง `internal/commands/` ดูแล routing และการลงทะเบียน `internal/config/` อ่าน config และ `internal/storage/` จัดการ SQLite

```sh
go run ./cmd/featuregen -check
go test ./...
go vet ./...
bash scripts/deploy_test.sh
```

ชุดทดสอบใช้ Discord และ systemd จำลองโดยไม่ต้องใช้ token จริง การตรวจรับบนเซิร์ฟเวอร์จริงเริ่มจาก `/ping` แล้วลองฟีเจอร์ที่เปิดด้วยบัญชีผู้ใช้ปกติและผู้ดูแล

</details>

## Build

รันจาก source บนเครื่องที่มี Go 1.26 ขึ้นไป

```sh
go run ./cmd/botdev build
```

คำสั่งนี้สร้าง binary ให้ตรงกับเครื่องปัจจุบันใน `bin/` ถ้าจะส่งไปเครื่องอื่น ให้ระบุ OS และ CPU ของเครื่องปลายทาง

```sh
go run ./cmd/botdev build -os linux -arch amd64
```

เลือก `-os linux`, `windows` หรือ `darwin` (macOS) กับ `-arch amd64` (x86-64) หรือ `arm64` (ARM64 รวม Apple Silicon) ไฟล์ Windows ลงท้ายด้วย `.exe`
ส่ง binary ให้ตรงกับเครื่องปลายทางแล้วทำตาม [เริ่มใช้งาน](#เริ่มใช้งาน) ไฟล์เดียวใช้ข้ามระบบปฏิบัติการหรือสถาปัตยกรรม CPU ไม่ได้

### สร้างแพ็กเกจทั้ง 6 แบบ

```sh
go run ./cmd/botdev release
```

ได้ไฟล์พร้อมแจกและ `SHA256SUMS` ใน `bin/releases/dev/` ตรวจชุดนี้ด้วย `python scripts/verify_release.py bin/releases/dev` (Python 3.9 ขึ้นไป บน Ubuntu ใช้ `python3`) ถ้าสร้างซ้ำให้ใช้ `-out bin/recheck` เพื่อเก็บผลอีกชุด โปรแกรมจะไม่ทับโฟลเดอร์เดิม

<details>
<summary>ขั้นตอนออกเวอร์ชันสำหรับผู้ดูแล</summary>

1. ใช้ checkout ของ commit ที่ต้องการออกและ Go รุ่นเดียวกัน ตรวจ catalog ด้วย `go run ./cmd/featuregen -check` แล้วสร้างด้วย `go run ./cmd/botdev release -version v1.2.3` ตรวจใน `bin/releases/v1.2.3/` เวอร์ชันต้องอยู่ในรูป `vX.Y.Z`
2. GitHub Actions ทดสอบทุก push และ PR รวมถึงการติดตั้งและ rollback บน Ubuntu ด้วยโปรแกรมจำลองการเชื่อมต่อ Discord ดูชุดทดสอบชื่อ `packages` ใน Actions ได้ 7 วัน
3. เมื่อ push tag รุ่นจริงและทุกขั้นผ่าน ระบบจะสร้าง GitHub Release แบบร่างจากไฟล์ชุดที่ตรวจแล้ว เจ้าของ repo เป็นผู้ตรวจไฟล์ checksum บันทึกรุ่น และวิธีอัปเกรดก่อนกด Publish ด้วยตนเอง

โปรเจกต์ใช้ [MIT License](LICENSE) ทุกแพ็กเกจมีไฟล์ LICENSE

</details>

## อัปเดตและตั้งค่า

**อัปเดตไฟล์เดี่ยว** หยุดบอท สำรอง `.env` และโฟลเดอร์ `data/` แล้วเปลี่ยนเฉพาะ binary ตรวจด้วย `-version` และ `-check` จากโฟลเดอร์เดิมก่อนเปิดใหม่

**อัปเดต Ubuntu ที่ใช้ systemd** แตกแพ็กเกจใหม่ในโฟลเดอร์แยกแล้วรันคำสั่งนี้จากโฟลเดอร์นั้น เปลี่ยนเป็น `arm64` ตามเครื่องที่ใช้

```sh
bash scripts/update.sh --binary bin/discord-bot-linux-amd64
```

ถ้า Ubuntu มี source และ Go ครบ ใช้ `bash scripts/update.sh --source` เพื่อ build ก่อนอัปเดต

**แก้ config** จากโฟลเดอร์ที่ยังไม่มี `.env` ให้คัดลอก config ปัจจุบันมาแก้แล้วส่งกลับเข้า service

```sh
(umask 077; sudo cat /etc/discord-bot.env > .env)
nano .env
bash scripts/update.sh --config .env
```

ตอนอัปเกรดจากรุ่นเก่า ให้ส่ง `--binary` และ `--config` ในคำสั่งเดียวเพื่อให้ binary ใหม่ตรวจ config ได้ เมื่อเริ่มระบบล้มเหลว สคริปต์จะคืน binary, systemd unit และ config ชุดเดิม การย้อนโปรแกรมไม่ย้อนข้อมูล SQLite ให้เก็บสำเนาแยกก่อนอัปเดต

| ต้องการเปิด | ค่าใน `.env` | สิ่งที่ต้องตั้งเพิ่ม |
| --- | --- | --- |
| ต้อนรับสมาชิก | `WELCOME_ENABLED=true` | Server Members Intent และห้องจาก `/welcome` |
| Member logs และตรวจ kick/timeout จาก event | `MEMBER_LOGS_ENABLED=true` | Server Members Intent และห้องจาก `/logconfig` |
| ล็อกการลบและแก้ไขข้อความ | `MESSAGE_LOGS_ENABLED=true` | Message Content Intent และห้องจาก `/logconfig` |
| บันทึกประวัติก่อนปิด Ticket | `TICKET_TRANSCRIPTS_ENABLED=true` | Message Content Intent และสิทธิ์ View Channel, Read Message History |
| ยศแบบเลือกเอง | `ROLES_ENABLED=true` | สิทธิ์ Manage Roles เปิดกลุ่ม Roles ใน `/module` และอนุญาตยศด้วย `/roleconfig` |
| หลายเซิร์ฟเวอร์ | `MULTI_GUILD=true` และ `GLOBAL_COMMANDS=true` | เชิญบอทเข้าแต่ละเซิร์ฟเวอร์ |

เปิด privileged intents ที่ [Discord Developer Portal](https://discord.com/developers/applications) ก่อนเปลี่ยน config ค่าเริ่มต้นใช้เซิร์ฟเวอร์เดียวและปิด member/message logs ถ้าอัปเกรดจากรุ่นที่ใช้ logs เหล่านี้อยู่ ให้เปิดค่าที่ใช้ก่อนอัปเดต

### การปิด Ticket

เปิด `TICKET_TRANSCRIPTS_ENABLED=true` หรือใช้ `MESSAGE_LOGS_ENABLED=true` ที่เปิดอยู่แล้ว จากนั้นเริ่มบอทใหม่ เลือกห้อง log ที่จำกัดสิทธิ์และให้บอทส่งไฟล์ได้ด้วย `/logconfig`

บอทส่งประวัติ HTML เรียงจากเก่าไปใหม่ไปยังห้อง log ตามลำดับ `ticket`, `mod`, `all` โดยเลือกห้องแรกที่ตั้งไว้ แล้วพยายามส่งสำเนาทาง DM ให้เจ้าของ หากไม่มีห้อง log จะใช้ DM เป็นปลายทางหลัก ไฟล์แนบแสดงเป็นลิงก์

เจ้าของ Ticket ทีมสนับสนุนที่กำหนด หรือผู้ดูแลปิดห้องผ่านปุ่มได้ บอทตรวจสิทธิ์ซ้ำเมื่อยืนยัน ห้ามเลือก @everyone เป็นทีมสนับสนุน

หากข้อความเปลี่ยนระหว่างส่งไฟล์ หรืออ่านประวัติหรือส่งไฟล์ไปปลายทางหลักได้ไม่ครบ ห้องจะยังเปิดอยู่ ให้ตรวจสิทธิ์และลองปิดอีกครั้ง ถ้าโปรแกรมหยุดหลังส่งครบ บอทจะตรวจประวัติเมื่อเริ่มใหม่และปิดห้องต่อเมื่อข้อมูลตรงกับที่บันทึกไว้ หากมีงานปิดค้างจากรุ่นที่บันทึกลายนิ้วมือ HTML แบบเดิม ให้ตรวจห้องและสั่งปิดอีกครั้ง อาจได้รับไฟล์ประวัติซ้ำ

<details>
<summary>ข้อกำหนดของยศแบบเลือกเอง</summary>

บอทรับเฉพาะยศใน allowlist ที่ไม่มี server permissions และอยู่ต่ำกว่ายศบอท พร้อมปฏิเสธ managed roles และ @everyone ให้ตรวจสิทธิ์เฉพาะห้องก่อนอนุญาตยศ เพราะ channel overwrites ยังให้สิทธิ์เข้าห้องได้ การนำยศออกจาก allowlist จะหยุดการเลือกยศนั้น ส่วนสมาชิกที่มียศอยู่แล้วต้องให้ผู้ดูแลจัดการ

</details>

## คำสั่งที่ใช้บ่อย

| งาน | คำสั่ง |
| --- | --- |
| เริ่มต้นและดูระบบ | `/ping`, `/help`, `/setup`, `/status`, `/module` |
| จัดการสมาชิกและห้อง | `/ban`, `/unban`, `/kick`, `/timeout`, `/untimeout`, `/warn`, `/purge` |
| นัดเล่นเกมและเปิด Ticket | `/party`, `/ticket` |
| บันทึกกิจกรรมและเวลาห้องเสียง | `/logconfig`, `/voiceactivity`, `/voicetop` |
| ต้อนรับและจัดการยศ | `/welcome`, `/role`, `/roleconfig` |
| ดูข้อมูล โพล และเตือนความจำ | `/avatar`, `/userinfo`, `/serverinfo`, `/roleinfo`, `/poll`, `/remind`, `/timestamp` |
| สุ่มและเล่นสนุก | `/roll`, `/coinflip`, `/choose` |
