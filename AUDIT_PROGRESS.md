# Audit Progress

ทะเบียนติดตามจาก [AUDIT_REPORT.md](AUDIT_REPORT.md) ที่ commit `606d0f46d13ce9a41927c3e8b68839e99dd281fb` ดูผลการตรวจเริ่มต้นใน [AUDIT_BASELINE.md](AUDIT_BASELINE.md)

สถานะเริ่มต้นมี **23 ข้อค้นพบเปิดอยู่**, **7 ความเสี่ยงรอยืนยัน** และ **7 กติกาที่รอตกลง** ผลทดสอบ baseline ไม่เปลี่ยนสถานะ Finding โดยอัตโนมัติ

## ปิดงานแก้โค้ดใน working tree

แก้ข้อค้นพบที่ยืนยันแล้วครบ 23 รายการ ตรวจความเสี่ยงเพิ่มเติมครบ 7 รายการ ผลทดสอบรวมล่าสุดผ่าน 26 แพ็กเกจ และ `git diff --check` ผ่าน งานยังอยู่ในเครื่องที่ฐาน `606d0f4`

- งานออกรุ่น RISK-05 รอยืนยัน build attestation บน GitHub หลังรวม workflow ใหม่ผ่าน PR และ CI บน main ให้ Admin สร้าง tag ใหม่ เช่น `v1.1.1` บน commit ที่รวมแล้ว ตรวจว่า verify, attest และ draft ผ่าน จากนั้นตรวจ provenance ของไฟล์ใน draft ครบ 13 ไฟล์ก่อนเผยแพร่
- Draft `v1.1.0` สร้างจาก workflow เดิมที่ไม่มีขั้น attest การตรวจ digest รายไฟล์ยังค้างเพราะการเข้าสู่ระบบหมดเวลา
- งานกติกาธุรกิจแยกติดตามในตาราง Business Rules มี 5 เรื่องรอตกลงและ 2 เรื่องตกลงบางส่วน

## ข้อค้นพบที่ยืนยันจากโค้ด

| ID | ระดับ | ข้อค้นพบ | สถานะ | หลักฐานการแก้/ทดสอบ |
| --- | --- | --- | --- | --- |
| MOD-01 | สูง | คำสั่งลงโทษใช้ลำดับยศของบอทแทนผู้สั่ง | แก้แล้วใน working tree | [ตรวจสิทธิ์ก่อนแก้สถานะ](features/Mod_actions/hierarchy.go) และ [ผลทดสอบ MOD-01](#mod-01-verification) |
| MOD-02 | กลาง | คำสั่งลงโทษยังส่ง log หลังปิดโมดูล Logs | แก้แล้วใน working tree | ตรวจนโยบาย Logs ก่อนส่ง การลงโทษยังสำเร็จเมื่อปิด Logs หรือ owner deny [เทสต์](features/Mod_actions/warn_test.go) |
| MOD-03 | กลาง | ประวัติ Warn ยาวจนเปิดดูไม่ได้ | แก้แล้วใน working tree | `/warn action:list page:` แบ่งหน้าตามเวลาและ ID จำกัดขนาดเหตุผลและอ่านเฉพาะ guild เดิม [เทสต์](features/Mod_actions/warn_test.go) |
| TKT-01 | สูง | Transcript ส่งไปห้องที่ผู้ชมกว้างกว่า Ticket ได้ | แก้แล้วใน working tree | ตรวจสิทธิ์ห้อง Ticket ก่อนทุกไฟล์ ใช้ DM เจ้าของเมื่อยืนยันไม่ได้ และกัน `set all` เขียนทับ [เทสต์](features/Utility_ticket/close_test.go) |
| TKT-02 | กลาง | การเปิด Ticket ทิ้งห้องที่ไม่มีข้อมูล หรือไม่มีปุ่มปิด | แก้แล้วใน working tree | บันทึกงานเปิดก่อนสร้างห้อง กู้ห้องด้วยตัวระบุ และกู้ปุ่มปิดเมื่อเปิดซ้ำ [เทสต์](features/Utility_ticket/create_test.go) |
| TKT-03 | สูง | มีช่วงที่ Ticket ยังเขียนได้หลังตรวจ transcript ก่อนลบ | แก้แล้วใน working tree | ปิด Ticket โดยเก็บห้องต้นฉบับ ลบได้จากคำสั่งยืนยันแยกของ Administrator และตรวจประวัติซ้ำ [เทสต์](features/Utility_ticket/close_test.go) |
| TKT-04 | กลาง | ห้องถูกลบแล้ว แต่ยังค้างเป็น Open ใน SQLite | แก้แล้วใน working tree | บันทึกเจตนาก่อนลบ ตรวจ `404 Unknown Channel` เมื่อกู้สถานะหลัง restart หรือเปิดใหม่ ไม่ถือ 403 ว่าห้องหาย [เทสต์](features/Utility_ticket/close_test.go) |
| TKT-05 | กลาง | ส่ง transcript ซ้ำได้ถ้า upload สำเร็จแต่ checkpoint ค้าง | แก้แล้วใน working tree | เก็บ receipt ต่อไฟล์และกู้จากประวัติ Discord ด้วยตัวระบุเดิมเมื่อผลบันทึกไม่ชัดเจน [เทสต์](features/Utility_ticket/close_test.go) |
| PTY-01 | กลาง | Worker หมดอายุข้ามขอบเขตเซิร์ฟเวอร์และโมดูล | แก้แล้วใน working tree | ตรวจ guild allowlist และสถานะ Party ก่อนเปลี่ยนสถานะหรือส่งออก [เทสต์](features/Utility_party/feature_test.go) |
| PTY-02 | กลาง | สถานะปิดถูกเขียนทับ และการ์ดอาจสวนทางกับ DB | แก้แล้วใน working tree | ตรวจสถานะปลายทางและ deadline ที่ DB จัดลำดับการแก้การ์ด และเก็บคิวกู้การอัปเดตที่ล้มเหลว [เทสต์](features/Utility_party/feature_test.go) |
| PTY-03 | กลาง | ชื่อเกมถูกส่งในข้อความสาธารณะโดยไม่จำกัด mentions | แก้แล้วใน working tree | ส่ง `AllowedMentions` เฉพาะ ID ที่ต้องแจ้งในแต่ละประกาศ [เทสต์](features/Utility_party/feature_test.go) |
| PTY-04 | กลาง | คิวสำรองไม่มีขอบเขต จนการ์ดและปุ่มอัปเดตไม่ได้ | แก้แล้วใน working tree | จำกัดจำนวนที่แสดงตามขนาด field พร้อมยอดสมาชิกจริงและจำนวนรายการที่เหลือ [เทสต์](features/Utility_party/feature_test.go) |
| PTY-05 | กลาง | การสร้างตี้สำเร็จบางส่วนทิ้งข้อมูลที่ใช้งานไม่ได้ | แก้แล้วใน working tree | บันทึกหัวตี้พร้อมตี้ ใช้สถานะรอการเผยแพร่ และกู้ ID จากการ์ดที่บอทส่งจริง [เทสต์](features/Utility_party/feature_test.go) |
| PTY-06 | ต่ำ | การ์ดบอกว่าคนไม่ครบแม้ตี้เต็มก่อนหมดเวลา | แก้แล้วใน working tree | การ์ดหมดเวลาแสดงข้อความตามจำนวนตัวจริง [เทสต์](features/Utility_party/feature_test.go) |
| PTY-07 | กลาง | อดีตหัวตี้ยังมีสิทธิ์เมื่อออกจากตี้ที่เหลือแต่ตัวสำรอง | แก้แล้วใน working tree | เมื่อเหลือแต่ตัวสำรอง โอนหัวตี้ให้คนแรกตามคิวโดยไม่เปลี่ยนบทบาท ตรวจว่าเป็นสมาชิกก่อนอนุญาตยกเลิก [เทสต์](features/Utility_party/feature_test.go) |
| LOG-01 | สูง | Message Logs คัดลอกเนื้อหาจากห้องส่วนตัวข้ามขอบเขตผู้ชม | แก้แล้วใน working tree | เก็บเฉพาะข้อความจากห้องที่ทุกคนอ่านได้ ตรวจสิทธิ์ล่าสุดก่อนส่ง และข้าม Ticket/เธรด [เทสต์](features/Logs_message/isolation_test.go) |
| LOG-02 | สูง | Voice Log ใช้ session ข้าม guild ของบัญชีเดียวกัน | แก้แล้วใน working tree | แยก session ด้วย `(guildID, userID)` ตรวจขอบเขต `BeforeUpdate` และล้าง session ของ guild เมื่อปิด Logs [เทสต์](features/Voice_log/feature_test.go) |
| LOG-03 | กลาง | ระบุผู้ลบ ผู้เตะ หรือผู้ Timeout ผิดจาก Audit Log เก่า | แก้แล้วใน working tree | Kick/Timeout ตรวจเวลาและเหตุการณ์เฉพาะ ไม่ระบุผู้ลบข้อความเมื่อ Audit Log ไม่มี Message ID [เทสต์](features/Logs_mod/audit_match_test.go) |
| LOG-04 | กลาง | Member Logs ข้ามการเปลี่ยน role ครั้งแรกหลังเริ่มหรือเปิดใช้งาน | แก้แล้วใน working tree | ใช้ `BeforeUpdate` ของผู้ใช้และ guild เดียวกันเมื่อมี [เทสต์](features/Logs_member/isolation_test.go) |
| VOC-01 | กลาง | เวลาห้องเสียงสะสมหายเมื่อ process หยุดฉับพลัน | แก้แล้วใน working tree | เขียนช่วงเวลาที่สะสมทุก 15 วินาทีและเริ่มต่อจากสถานะเสียงที่สังเกตใหม่ [เทสต์](features/Voice_activity/feature_test.go) |
| RMD-01 | กลาง | Reminder อาจส่ง DM ซ้ำหลังตกค้างใน lease | แก้แล้วใน working tree | บันทึก `sending` ก่อน POST และเก็บ `delivery_unknown` เมื่อยืนยันผลไม่ได้ งานก่อนถึงขั้น POST กู้ตาม lease ได้ [เทสต์](features/Utility_remind/storage_test.go) |
| RMD-02 | กลาง | รายการ Failed ครองโควตาเซิร์ฟเวอร์ได้ไม่มีกำหนด | แก้แล้วใน working tree | นับโควตา guild เฉพาะงานที่ยังต้องจัดการ คงประวัติและโควตาส่วนตัว [เทสต์](features/Utility_remind/storage_test.go) |
| OPS-01 | สูง | ตัวอัปเดตรันไบนารีใหม่ด้วย root ก่อนตรวจความพร้อม | แก้แล้วใน working tree | `-check` และ `-health` ทำงานด้วยบัญชี `discord-bot` ระหว่าง install, update และ rollback [เทสต์จำลอง](scripts/deploy_test.sh) |

### MOD-01 verification

- `Registry.Execute` ตรวจสิทธิ์ใช้คำสั่ง แต่เดิม `/ban`, `/kick`, `/timeout` และ `/untimeout` เรียก Discord ในนามบอทโดยไม่มีการตรวจลำดับยศของผู้สั่ง ตอนนี้ทั้งสี่คำสั่งอ่านข้อมูล guild และสมาชิกผ่าน Discord REST เพื่อตรวจสิทธิ์ปัจจุบันของผู้สั่ง ลำดับยศ และเจ้าของ guild ก่อนส่งคำขอเปลี่ยนสถานะ
- เจ้าของ guild ทำรายการกับสมาชิกที่ยศสูงกว่าได้ตามกฎของคำสั่ง เป้าหมายที่เป็นเจ้าของ guild ถูกปฏิเสธทั้งสี่คำสั่ง และคำสั่งเกี่ยวกับ Timeout ปฏิเสธเป้าหมายที่มี `Administrator` การแบนคนนอก guild ยังทำได้เมื่อ Discord ตอบ `404 Unknown Member` โดยตรง ข้อผิดพลาดอื่นหรือข้อมูลไม่ครบจะหยุดคำสั่ง [Discord Permissions](https://docs.discord.com/developers/topics/permissions#permission-hierarchy) · [Discord Guild API](https://docs.discord.com/developers/resources/guild#modify-guild-member)
- ก่อนแก้ Regression Test ผ่านกรณียศต่ำกว่า และล้มเหลว 8 กรณีเมื่อเป้าหมายยศเท่ากันหรือสูงกว่า เพราะ REST จำลองได้รับคำขอเปลี่ยนสถานะ หลังแก้ผ่านครบ 72 กรณีผ่าน `Registry.Execute` โดยทุกกรณีปฏิเสธมีคำขอเปลี่ยนสถานะ 0 ครั้ง
- ชุดทดสอบ `features/Mod_actions`, `internal/feature` และ `internal/commands` ผ่าน `go test -count=1 ./...` ผ่าน 24 packages และ 15 packages ไม่มีไฟล์ทดสอบ เทียบกับ baseline ที่ผ่าน 23 และไม่มีไฟล์ทดสอบ 16 เพราะเพิ่มเทสต์ใน `features/Mod_actions` ส่วน `go vet ./...` ผ่านโดยไม่มี diagnostics เช่นเดิม
- `go test -race ./...` ยังทดสอบไม่ได้เหมือน baseline เพราะ `CGO_ENABLED=0` และเมื่อเปิด CGO เครื่องไม่มี `gcc` การตรวจสิทธิ์เพิ่ม REST reads สูงสุด 3 ครั้งต่อคำสั่งและอาจปฏิเสธเมื่อ Discord อ่านข้อมูลไม่ได้ ยศหรือสมาชิกอาจเปลี่ยนระหว่างการตรวจและคำขอเปลี่ยนสถานะ ผลนี้มาจาก REST จำลอง ไม่มีการทดสอบกับ Discord จริง

- ตรวจซ้ำรอบ High Findings แล้ว ชุด `features/Mod_actions`, `internal/feature` และ `internal/commands` ผ่าน โดยคงโค้ด MOD-01 จากรอบก่อน

### LOG-02 verification

- เทสต์สลับเหตุการณ์ของบัญชีเดียวกันในสอง guild ก่อนแก้พบห้องของ guild A ใน payload ที่ส่งไป guild B หลังแก้การเข้าและออกใช้ห้องของ guild ที่ถูกต้อง ปฏิเสธ before state ต่าง guild และเริ่ม session ใหม่หลังปิด Logs
- `go test -count=1 ./features/Voice_log ./features/Voice_activity ./features/Mod_actions ./internal/feature ./internal/commands` ผ่านทั้งห้า packages

### TKT-01 / LOG-01 verification

- TKT-01 เดิมใช้ `ticket → mod → all` และตรวจเฉพาะ guild ส่วน `set all` เขียนทับ setting ของ `ticket` เทสต์ก่อนแก้พบ upload ไปห้องที่เปิดกว้างและการเขียนทับ หลังแก้ผ่านกรณีห้องทีมสนับสนุน ห้องสาธารณะ ห้องผู้ชมคนละกลุ่ม สิทธิ์เปลี่ยนก่อนส่ง DM ปิด และการรักษาค่าเมื่อ bulk update รวมถึงการปิด Ticket ที่ย้ายมาจาก v1.0.0
- LOG-01 เดิม cache และส่งรายละเอียดโดยตรวจเพียงสถานะโมดูลกับ guild เทสต์ก่อนแก้พบเนื้อหาใน payload ที่ส่งจากห้อง private และ Ticket หลังแก้อนุญาตเฉพาะห้องข้อความหรือประกาศที่สมาชิกทุกคนมี `View Channel` และ `Read Message History` เทสต์ยืนยันว่าห้องสาธารณะยังส่งข้อมูล edit/delete และกรณี private, private thread, Ticket หรืออ่าน ACL ไม่ได้จะไม่ส่งรายละเอียด กรณีห้องเปิดเป็น public หลังข้อความเดิมถูกสร้าง ข้อมูลจากแคชส่วนตัวไม่ถูกนำออก
- `go test -count=1 ./features/Utility_ticket ./features/Logs_config ./features/Logs_message ./features/setup ./internal/storage ./internal/commands` ผ่าน ช่วงระหว่างการอ่าน ACL กับส่งไฟล์หรือข้อความยังไม่เป็น atomic และ ACL ที่กว้างขึ้นภายหลังอาจเปิดให้เห็นเอกสารที่ส่งก่อนหน้า
- เทสต์เพิ่มเติมยืนยันว่าห้องจำกัดอายุหยุดการส่งทั้ง Message Logs และ Ticket transcript เนื่องจาก ACL ของ role ไม่ครอบคลุมข้อจำกัดอายุของ Discord [Discord Age-Restricted Channels](https://support.discord.com/hc/en-us/articles/115000084051-Age-Restricted-Channels-and-Content)

### TKT-03 verification

- ยืนยันว่า `closeTicket` อ่าน transcript ตรวจ digest ตรวจข้อความล่าสุด และเรียก `ChannelDelete` ผ่านคำขอแยกกัน Discord ไม่มีเงื่อนไขให้ลบเฉพาะเมื่อประวัติยังตรง การล็อกส่งข้อความปกติยังไม่ครอบคลุม Administrator หรือเจ้าของ guild และการลบห้องกู้คืนไม่ได้ [Discord Permissions](https://docs.discord.com/developers/topics/permissions#permission-overwrites) · [Delete Channel](https://docs.discord.com/developers/resources/channel#deleteclose-channel)
- ตามกติกาที่ผู้ใช้เลือก การปิดพร้อม transcript รวมถึงการกู้หลัง restart จะเก็บห้องต้นฉบับไว้ ผู้มีสิทธิ์ Administrator เรียก `/ticket action:delete_archived` แล้วกดปุ่มยืนยันลบกับ transcript ฉบับปัจจุบัน ถ้าประวัติเปลี่ยนให้บันทึกใหม่ก่อน Discord ยังไม่มี conditional delete สำหรับการลบที่ผู้ดูแลยืนยันเอง
- เทสต์ก่อนแก้พบ `DELETE` หลังส่ง transcript เทสต์หลังแก้ยืนยันว่าเส้นทางปิดและ recovery ไม่มีคำขอลบ และปุ่มปฏิเสธผู้ที่ไม่ใช่ Administrator, ต่าง guild, digest เก่า และข้อความที่เปลี่ยน `go test -count=1 ./features/Utility_ticket ./features/help ./internal/commands` ผ่าน

### OPS-01 verification

- ตัวติดตั้งเดิมใช้ `sudo` รัน candidate เมื่อมี config ติดตั้งค้าง ตัวอัปเดตเดิมใช้ `sudo` รัน candidate, readiness และ rollback checks แม้ systemd unit จะกำหนด `User=discord-bot` เทสต์ก่อนแก้หยุดเมื่อพบการรัน `-check` ด้วย root
- ตอนนี้แยกไบนารีและสำเนา config สำหรับ preflight ไว้ชั่วคราวในไดเรกทอรีที่ root เป็นเจ้าของ โดยเปิดสิทธิ์อ่าน config ให้กลุ่ม `discord-bot` เท่านั้น ตัวติดตั้งและตัวอัปเดตรัน `-check` และ `-health` ด้วยบัญชี service การนำเข้า SQLite จากเครื่องเดิมใช้บัญชีผู้เรียกที่ไม่ใช่ root หรือบัญชีต้นทางของ `sudo`
- `bash -n` ผ่านสำหรับสคริปต์ที่เปลี่ยน และ `scripts/deploy_test.sh` กับ `scripts/get_test.sh` ผ่านใน Git Bash โดยใช้ sudo/systemd จำลอง เพิ่ม assertion ตรวจ UID จริงใน `scripts/systemd_test.sh` สำหรับ runner Ubuntu การทดสอบ systemd จริงยังไม่ได้รันในเครื่อง Windows
- ไบนารียังได้รับสิทธิ์ของบัญชี service จึงยังต้องมาจากแหล่งที่เชื่อถือได้ และอาจเข้าถึงข้อมูลที่บัญชี service อ่านหรือเขียนได้ การแก้ครั้งนี้ตัดการรันไบนารีด้วย root จากเส้นทางที่ตรวจพบ

### ผลรวมรอบ High Findings

- `go test -count=1 ./...` ผ่าน 25 packages และ 14 packages ไม่มีไฟล์ทดสอบ เทียบกับ baseline ที่ผ่าน 23 และไม่มีไฟล์ทดสอบ 16 โดยมีเทสต์เพิ่มใน `Mod_actions` และ `Voice_log` ส่วน `go vet ./...` ผ่านโดยไม่มี diagnostics
- `go test -race ./...` ยังรันไม่ได้ใน Windows เช่นเดียวกับ baseline เมื่อเปิด CGO แล้วไม่พบ `gcc` ผลทดสอบ Discord ใช้ REST จำลอง และผล deployment ใช้ sudo/systemd จำลอง
- รอบดังกล่าวตรวจ `git diff --check` แล้ว HEAD อยู่ที่ `606d0f4` และยังไม่มี commit หรือ deploy ผล TKT-03 รอบถัดมาอยู่ในหัวข้อ verification ด้านบน

### MOD-02 / MOD-03 / RMD-01 / RMD-02 verification

- ยืนยันจากโค้ดและเทสต์ก่อนแก้ว่า moderation ส่ง log ขณะปิด Logs, Warn ยาวทำให้ response เกิน 4,096 อักขระ, Reminder ที่หมด lease หลังเริ่มส่งถูก claim ซ้ำ และสถานะ Failed ทำให้โควตา guild เต็ม ผลหลังแก้ `go test -count=1 ./features/Mod_actions ./internal/storage ./features/Utility_remind ./features/Utility_ticket` ผ่าน
- Reminder ที่ Discord อาจรับแล้วจะแสดงว่ายืนยันผลส่งไม่ได้และหยุด retry อัตโนมัติ จึงมีโอกาสต้องสร้างรายการใหม่หากคำขอเดิมไม่ถึง Discord ประวัติยังลบได้ด้วย `/remind cancel` โดยเจ้าของรายการ

### TKT-02 / TKT-04 / TKT-05 verification

- ทดสอบให้ SQLite เขียน Ticket ไม่ได้หลังสร้างห้องและให้การส่งปุ่มปิดล้มเหลว เปิดใหม่หลัง restart แล้วยังใช้ห้องเดิมและส่งปุ่มได้ ทดสอบ 404 ที่ยืนยันว่าห้องหายเทียบกับ 403 และกู้สถานะหลังคำขอลบสำเร็จแต่ SQLite ล้มเหลว การกู้สถานะไม่ส่ง `DELETE` ซ้ำ
- ทดสอบให้ Discord รับ transcript แล้ว SQLite บันทึก receipt ไม่ได้ การปิดซ้ำอ่าน receipt จากประวัติและไม่ upload ไฟล์อีก การเปลี่ยนปลายทางหรือแก้ประวัติเป็นชุด archive ใหม่ หากยืนยันผลส่งไม่ได้จากประวัติที่อ่านได้ ระบบเก็บห้องไว้ให้ลองอีกครั้ง [Discord nonce](https://docs.discord.com/developers/resources/message#create-message)
- การสร้างห้องกับการเขียน SQLite ยังเป็นคนละระบบ เมื่อผลสร้างห้องคลุมเครือ ระบบใช้ topic เดิมเพื่อค้นคืนและรอ 60 วินาทีก่อนส่งคำขอสร้างใหม่ หาก Discord แสดงห้องล่าช้าเกินช่วงนี้ยังอาจเกิดห้องซ้ำ การใช้ nonce สำหรับไฟล์ช่วยลดการส่งซ้ำเฉพาะในช่วงที่ Discord รองรับ

### PTY-01 ถึง PTY-07 verification

- เทสต์ครอบคลุม guild ที่ถูกถอดจาก allowlist และปิด Party, สถานะปลายทางที่ไม่ถูกเปิดซ้ำ, การกู้เมื่อแก้การ์ดล้มเหลว, รายการตัวจริงและตัวสำรองยาว, mention allowlist, การกู้การ์ดที่ส่งก่อน restart และการโอนหัวตี้ให้ตัวสำรองคนแรกโดยคงบทบาทเดิม เหตุผลหมดเวลาบนการ์ดสอดคล้องกับจำนวนตัวจริง
- Worker รออ่านการ์ดจากประวัติ Discord หรือกู้จากการกดปุ่มบนการ์ดของบอทเมื่อบันทึก Message ID ไม่สำเร็จ หากอ่านประวัติไม่ได้หรือการ์ดเก่ากว่าช่วงที่ค้นได้ ตี้จะยังอยู่ในสถานะรอการเผยแพร่ การแก้การ์ดซ้ำไม่ส่งประกาศครบหรือหมดเวลาซ้ำ

### LOG-03 / LOG-04 / VOC-01 verification

- เทสต์ audit attribution ปฏิเสธ entry เก่า การแก้ชื่อเล่นและหลาย entry ที่ตรงกัน Discord รวมรายการลบข้อความและไม่ส่ง Message ID ในรายการลบ จึงแสดงผู้ลบว่าไม่ทราบ เทสต์ Member Logs แสดงการเปลี่ยน role ครั้งแรกเมื่อ `BeforeUpdate` ตรงผู้ใช้และ guild และไม่ใช้ baseline ต่าง guild [Discord Audit Log](https://docs.discord.com/developers/resources/audit-log#optional-audit-entry-info)
- เทสต์ checkpoint เสียงยืนยันว่าการเขียนล้มเหลวชั่วคราวแล้ว retry ไม่นับเวลาซ้ำ และหลัง restart เริ่มนับจากสถานะที่อ่านได้โดยไม่รวมช่วงบอทออฟไลน์ หาก process หยุดระหว่าง checkpoint อาจเสียเวลาช่วงท้ายประมาณ 15 วินาทีเมื่อ SQLite ปกติ หาก SQLite เขียนไม่ได้ ช่วงที่รอบันทึกอาจสูญหายมากกว่านั้น

### ผลตรวจรวมหลังแก้ข้อค้นพบที่ยืนยันแล้ว

- ปิดครบ **23 จาก 23 Confirmed Findings** ใน working tree รายการความเสี่ยงที่ยังต้องยืนยันและกติกาอื่นมีสถานะแยกด้านล่าง
- `go test -count=1 ./...` ผ่าน **26 packages** และ **13 packages** ไม่มีไฟล์ทดสอบ เทียบกับ baseline ที่ผ่าน 23 และไม่มีไฟล์ทดสอบ 16 ส่วน `go vet ./...`, `git diff --check`, `bash -n`, `scripts/deploy_test.sh` และ `scripts/get_test.sh` ผ่าน
- `go test -race ./...` ยังรันไม่ได้ใน Windows เมื่อเปิด CGO แล้วไม่พบ `gcc` ชุด Discord และ deployment ใช้ REST และ sudo/systemd จำลอง HEAD ยังอยู่ที่ `606d0f4` และไม่มี commit หรือ deploy

## ความเสี่ยงที่ยังต้องยืนยัน

| ID | ระดับเบื้องต้น | พื้นที่ | สถานะ | หลักฐานการยืนยัน |
| --- | --- | --- | --- | --- |
| RISK-01 | กลาง | Roles | ยืนยันและแก้แล้ว | อ่าน allowlist ซ้ำใต้ล็อกของ guild/role ก่อนเปลี่ยน role คำสั่ง deny ใช้ล็อกเดียวกัน [เทสต์](features/roles/feature_test.go) |
| RISK-02 | กลาง | Ticket | ยืนยันและแก้แล้ว | ทีมสนับสนุนต้องมียศที่ตั้งอยู่และเข้าถึงห้องเดิม ตรวจสิทธิ์สดก่อนส่ง transcript หรือยืนยันลบ [เทสต์](features/Utility_ticket/close_test.go) |
| RISK-03 | กลาง | Ticket | ยืนยันและแก้แล้ว | จำกัดจำนวนงานพร้อมกัน 2 งาน ประวัติสูงสุด 5,000 ข้อความหรือ 16 MiB และผล HTML สูงสุด 24 MiB เกินเพดานจะเก็บห้องต้นฉบับไว้ [เทสต์](features/Utility_ticket/transcript_test.go) |
| RISK-04 | กลาง | Gateway/Logs | ยืนยันและแก้แล้ว | คิว FIFO แบบมีเพดานตามผู้ใช้หรือห้อง แยกคิวคำสั่งออกจาก Gateway events และนับเหตุการณ์ที่คิวรับไม่ไหว [เทสต์](gateway_work_test.go) |
| RISK-05 | กลาง | Supply chain | ยืนยันช่องว่างบน GitHub · เปิดการป้องกัน repository แล้ว · workflow ใหม่อยู่ใน working tree | เปิด ruleset ของ tag และ main พร้อม Immutable Releases แล้ว ส่วน workflow ใหม่ที่ตรวจ tag และสร้าง attestation กับ strict provenance ใน desktop updater ยังอยู่ใน working tree [ผลตรวจ GitHub](#risk-05-ยืนยันการตั้งค่า-github-ด้วยบัญชี-admin) |
| RISK-06 | กลาง | Reminder | ยืนยันและแก้แล้ว | ตรวจสถานะ Utility ในคำสั่ง SQL ที่เริ่มส่ง หากปิดหลัง claim จะคืน lease โดยไม่ใช้จำนวน retry [เทสต์](features/Utility_remind/worker_test.go) |
| RISK-07 | กลาง | Ticket HTML | ปิดช่องโหว่ที่ยืนยันใน renderer | ลิงก์ไฟล์แนบเปิดได้เฉพาะ HTTPS บน Discord CDN ที่อนุญาตและเส้นทาง `/attachments/` URL อื่นจะแสดงเฉพาะชื่อไฟล์ เทสต์ด้วย URL จำลอง [เทสต์](features/Utility_ticket/transcript_test.go) |

### ขอบเขตและข้อจำกัดหลังตรวจความเสี่ยง

- การเปลี่ยน role และ ACL จาก Discord ภายนอกยังเกิดได้หลังการตรวจครั้งสุดท้าย ยศที่ใช้ channel overwrite ยังเป็นกติกาที่แอดมินเลือกได้ตามเดิม การปิด Utility จะหยุดงานที่ยังไม่ผ่านขั้นเริ่มส่ง โดยคำขอ DM ที่ส่งไปแล้วอยู่นอกการควบคุมของบอท
- Gateway events ที่เข้าคิวเรียงตามลำดับต่อผู้ใช้หรือห้อง เมื่อคิวเต็มระบบทิ้งเหตุการณ์ที่เกินเพดานและบันทึกจำนวน งานคำสั่งมีคิวแยก และงานที่ยังไม่เริ่มจะถูกยกเลิกเมื่อหยุดระบบ
- Workflow สร้างและตรวจ attestation สำหรับ tag ที่ build ด้วย workflow ใหม่นี้ การบังคับตรวจที่เครื่องผู้ใช้เปิดด้วย `--require-provenance` เพื่อให้ release เก่าที่ยังไม่มี attestation ยังใช้งานได้ ผลตรวจ GitHub อยู่ในหัวข้อด้านล่าง [GitHub attestation verification](https://cli.github.com/manual/gh_attestation_verify)
- RISK-07 ยืนยันได้ว่า renderer เดิมยอมรับ URL นอกขอบเขตจาก fixture ผลนี้ยังไม่ยืนยันว่า Discord API จริงสามารถคืน URL นอกนโยบายจากไฟล์ที่ผู้ใช้แนบได้ [Discord CDN documentation](https://github.com/discord/discord-api-docs/blob/main/developers/reference.mdx#signed-attachment-cdn-urls)
- รอบตรวจความเสี่ยง `go test -count=1 ./...` ผ่าน 26 packages มี 13 packages ที่ไม่มีไฟล์ทดสอบ ส่วน `go vet ./...`, `go run ./cmd/featuregen -check`, `bash -n`, `scripts/get_test.sh`, `scripts/deploy_test.sh` และ `git diff --check` ผ่าน เมื่อเปิด CGO แล้ว race detector ยังติด `gcc` ที่ไม่มีในเครื่อง เทสต์ provenance จำลองกรณี signer ไม่ตรงและตรวจว่าหยุดก่อนรันไบนารี ยังไม่มี commit หรือ deploy

### RISK-05 ตรวจจริงบน GitHub

- GitHub Actions run ของ `v1.1.0` สําเร็จในงาน `verify` และ `draft` ภายใต้ workflow เดิมที่อ้าง Actions ด้วย major tag และไม่มีขั้น attestation โดย `v1.1.0` ชี้ไปที่ `606d0f4` ซึ่งอยู่หน้า `main` สอง commit ขณะตรวจ API สาธารณะตอบ 404 สำหรับ release `v1.1.0` แม้ขั้นสร้าง draft จะผ่าน [Actions run](https://github.com/BuKeMod/discord-bot-go/actions/runs/49377949270) · [เปรียบเทียบ main กับ tag](https://github.com/BuKeMod/discord-bot-go/compare/main...v1.1.0)
- release สาธารณะล่าสุด `v1.0.0` มี `immutable=false` และ endpoint attestations ตอบ 404 สำหรับ digest ของทั้ง 7 assets ไม่มี tag ruleset ที่ API สาธารณะมองเห็น `main` รายงาน `protected=false` ส่วน endpoint การตั้งค่า repository ตอบ 401 [Release](https://github.com/BuKeMod/discord-bot-go/releases/tag/v1.0.0) · [Rulesets API](https://api.github.com/repos/BuKeMod/discord-bot-go/rulesets?includes_parents=true&targets=tag)
- Workflow ใน working tree ตรวจว่า tag ชี้ commit ที่ checkout และอยู่ในประวัติ default branch ก่อน build ใช้ commit นั้นในการตรวจ attestation และเช็ก tag ปัจจุบันอีกครั้งก่อนสร้าง draft ตัวติดตั้ง Ubuntu และ desktop updater ในโหมด `--require-provenance` pin repository, signing workflow, tag และ commit ก่อนแตกไฟล์หรือรัน candidate คำสั่งเดิมยังใช้ checksum เพื่อรองรับ release เก่า
- งานที่ต้องใช้สิทธิ์ Settings ได้แก่เปิด tag ruleset สำหรับ `v*` เพื่อกันแก้หรือลบ tag และจำกัดผู้สร้าง tag ด้วยกฎอีกชุด ป้องกัน `main` ด้วย PR และผล CI และเปิด Immutable Releases สำหรับรุ่นถัดไป ควรกำหนดผู้มีสิทธิ์สร้าง tag โดยไม่ให้สิทธิ์ bypass กฎห้ามย้ายหรือลบ tag ไปด้วย [GitHub rulesets](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets) · [Immutable Releases](https://docs.github.com/en/code-security/how-tos/secure-your-supply-chain/establish-provenance-and-integrity/prevent-release-changes)

- `go test -count=1 ./...` ผ่าน 26 packages, `go vet ./...`, การตรวจ feature catalog, `actionlint` และ regression tests ของ tag และ provenance ผ่าน โดยตรวจว่า candidate ที่ไม่ผ่าน provenance ถูกลบจาก staging ก่อนรัน ผล workflow รุ่นใหม่เป็นการตรวจไฟล์ local เพราะยังไม่ได้ส่งขึ้น GitHub

## Business Rules

รหัส BR ในตารางนี้ใช้ติดตามแถวตามลำดับในรายงาน

| ID | เรื่อง | สถานะ | ข้อสรุป/หลักฐาน |
| --- | --- | --- | --- |
| BR-01 | Party หลังคนครบ | รอตกลงกติกา | — |
| BR-02 | Party หมดเวลา/หัวตี้ | ตกลงบางส่วน | เมื่อหัวตี้ออกและเหลือแต่ตัวสำรอง ให้คนแรกตามคิวรับหน้าที่หัวตี้และยังเป็นตัวสำรอง |
| BR-03 | Poll | รอตกลงกติกา | — |
| BR-04 | Moderation ว่าด้วย Warn | รอตกลงกติกา | — |
| BR-05 | Voice/ข้อมูลสมาชิก | รอตกลงกติกา | — |
| BR-06 | Roles | รอตกลงกติกา | — |
| BR-07 | Ticket/Logs | ตกลงบางส่วน | หลัง archive เก็บห้องเดิมไว้และใช้ปุ่มยืนยันลบแยกสำหรับ Administrator ยังเปิดสำหรับการ export จากแหล่งหรือให้ผู้ชมเพิ่มเติมนอกขอบเขตที่ยืนยันได้ |

เมื่อเริ่มดำเนินการ ให้บันทึก commit หรือ PR และผลทดสอบที่เกี่ยวข้องในแถวของรายการนั้น เปลี่ยนสถานะเป็น “แก้แล้ว” หลังมีหลักฐานตาม acceptance case ในรายงาน

### RISK-05 ยืนยันการตั้งค่า GitHub ด้วยบัญชี Admin

- Ruleset ของ tag `v*` ทั้งสองชุดมีสถานะ `active` กฎสร้าง tag ให้เฉพาะ Repository Admin สร้างได้ กฎอีกชุดห้ามย้ายหรือลบ tag และไม่มี bypass [กฎสร้าง tag](https://github.com/BuKeMod/discord-bot-go/rules/29982295) · [กฎห้ามย้ายหรือลบ tag](https://github.com/BuKeMod/discord-bot-go/rules/29982294)
- GitHub รายงาน `main` เป็น `protected=true` และรายการกฎที่มีผลบังคับให้ใช้ pull request พร้อมผล `verify` จาก GitHub Actions บนฐานล่าสุด ห้ามลบและ force-push ไม่มี bypass และตั้งจำนวน approval ขั้นต่ำเป็น 0 เพื่อให้เจ้าของ repo รวม PR ได้หลัง CI ผ่าน [กฎ main](https://github.com/BuKeMod/discord-bot-go/rules/29982296) · [กฎที่มีผลกับ main](https://api.github.com/repos/BuKeMod/discord-bot-go/rules/branches/main)
- GitHub รายงาน `Immutable Releases enabled=true` มีผลกับ release ที่เผยแพร่หลังเปิดใช้ ตรวจด้วยบัญชี Admin แล้วพบว่า `v1.0.0` ที่เผยแพร่เดิมยังเป็น mutable และ `v1.1.0` ยังเป็น draft [Immutable Releases](https://docs.github.com/en/code-security/how-tos/secure-your-supply-chain/establish-provenance-and-integrity/prevent-release-changes)
- ตรวจผ่าน GitHub API แล้วพบว่า SHA ของ `main` และ tag `v*` เดิมตรงกับค่าก่อนตั้งกฎ การทดสอบตั้งค่าครั้งนี้ใช้การอ่านผลจาก API โดยไม่มีการทดลอง push หรือเผยแพร่ release ส่วนการยืนยัน attestation จาก workflow ใหม่ยังต้องรอการรันบน GitHub
