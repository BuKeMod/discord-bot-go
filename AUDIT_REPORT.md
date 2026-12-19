# Security, Authorization และ Business Logic Audit

ตรวจ workspace ที่เริ่มต้นจาก commit `606d0f4` และไม่มีไฟล์แก้ค้าง ณ ตอนเริ่มตรวจ ครอบคลุม 26 โมดูลใน `features/catalog_generated.go` รวมถึงเส้นทางรับคำสั่ง การตั้งค่า SQLite งานเบื้องหลัง และจุดติดตั้ง/อัปเดตที่กระทบขอบเขตความเชื่อถือ ตรวจจากซอร์สโค้ดและเอกสาร ไม่มีการเรียกบอท ทดสอบบน Production รันชุดทดสอบ หรือแก้ซอร์สโค้ด

พบ **23 ปัญหาที่ตรวจยืนยันจากโค้ด** ระดับสูง 6 กลาง 16 ต่ำ 1 และแยก **7 ความเสี่ยงที่ยังต้องยืนยัน** กับ **7 หัวข้อ Business Rules** ไว้ต่างหาก

**ลำดับแก้ก่อน** คือ ลำดับยศของคำสั่งลงโทษ (MOD-01), การเปิดเผย transcript และข้อความจากห้องส่วนตัว (TKT-01, LOG-01), การปิด Ticket ที่อาจทำให้ข้อมูลสูญหาย (TKT-03), การปะปนข้ามเซิร์ฟเวอร์ใน Voice Log (LOG-02) และการเรียกโปรแกรมอัปเดตด้วยสิทธิ์ root (OPS-01)

## 1. ขอบเขตและเกณฑ์

ตรวจจากจุดรับคำสั่งและ Gateway events ไปยัง handler, การอ่าน/เขียนตาม Guild ID, User ID หรือ Channel ID, การเรียก Discord ด้วยสิทธิ์ของบอท และการเปลี่ยนสถานะเมื่อทำซ้ำ/พร้อมกันหรือมีข้อผิดพลาด ข้อค้นพบที่ยืนยันหมายถึงตรวจพบพฤติกรรมหรือช่องว่างจากเส้นทางในโค้ด ผลกระทบจริงอาจต้องมีเงื่อนไขตามที่ระบุ ระดับ **สูง** ใช้กับการข้ามขอบเขตสิทธิ์ การเปิดเผยข้อมูลอ่อนไหว การสูญข้อมูลถาวร หรือการรันด้วยสิทธิ์ root ระดับ **กลาง** ใช้กับความเสียหายที่มีขอบเขตจำกัด การรบกวน และสถานะคลาดเคลื่อน ระดับ **ต่ำ** ใช้กับความถูกต้องของข้อความหรือผลตอบกลับที่กู้คืนได้ กรณีทดสอบด้านล่างเสนอสำหรับ mock Discord REST, event fixture และ SQLite ชั่วคราว

### พื้นฐานที่ตรวจพบ

- Slash command ผ่านตัวกรองเซิร์ฟเวอร์และโมดูล ก่อน `Registry.Execute` ตรวจสิทธิ์ผู้สั่งตาม `DefaultMemberPermissions` อีกชั้น ส่วนปุ่มผ่านตัวกรองเซิร์ฟเวอร์และโมดูล แต่ handler เจ้าของปุ่มต้องตรวจสิทธิ์ของการกระทำเอง (`internal/commands/commands.go:31,69,91`, `internal/feature/feature.go:114,229,266`)
- `/party` มีการตรวจหัวตี้ หรือ `Administrator`/`Manage Server` ก่อนยกเลิกจริง คนทั่วไปกดปุ่มที่มองเห็นได้ แต่จะถูกปฏิเสธ คำตอบก่อนหน้านี้ที่ว่าทุกคนยกเลิกได้ไม่ตรงกับ snapshot นี้ (`features/Utility_party/feature.go:378–400`)
- `/poll` ใน snapshot นี้มีเฉพาะการสร้าง Native Poll โดยตรวจ `Send Polls` ไม่มีคำสั่ง ปุ่ม หรือ handler ปิดโพล จึงยืนยันตัวอย่างปัญหาเดิมบน snapshot นี้ไม่ได้ และพฤติกรรม UI/การปิดโพลของ Discord เองอยู่นอกขอบเขต (`features/Utility_poll/feature.go:11,36,62`)
- `/role` ผูกเป้าหมายกับผู้กด ตรวจ allowlist ตาม Guild ID และอ่าน role จริงก่อนแก้ ผู้ดูแลเท่านั้นเปลี่ยน allowlist ส่วน `/remind list` และ `/remind cancel` ผูกทั้ง guild และเจ้าของ Ticket ตรวจเจ้าของ ทีมสนับสนุน หรือ Administrator ที่ปุ่มปิด/ยืนยัน (`features/roles/feature.go:20,26,70`, `features/Utility_remind/storage.go:54,70`, `features/Utility_ticket/close.go:61`)

## 2. ข้อค้นพบที่ยืนยันจากโค้ด

### Moderation

#### MOD-01 · สูง · คำสั่งลงโทษใช้ลำดับยศของบอทแทนผู้สั่ง

- **ควรเป็น / ปัจจุบัน** ผู้สั่งควรลงโทษได้ตามสิทธิ์และลำดับยศของตนเอง ปัจจุบัน handler ตรวจ permission bit ของคำสั่ง แต่ไม่เทียบยศผู้สั่งกับเป้าหมายก่อนเรียก Discord ในฐานะบอท
- **หลักฐาน** `ban`, `kick`, `timeout` กรอง self/bot ID เท่านั้นก่อนส่ง REST และ `untimeout` ตรวจเพียงว่ามีเป้าหมาย (`features/Mod_actions/feature.go:230,276,298,324`, `internal/feature/feature.go:119,266`) Discord บังคับลำดับยศของผู้ดำเนินการ REST ซึ่งในเส้นทางนี้คือบอท สำหรับข้อกำหนดการแบนและเตะดู [Discord Roles and Permissions](https://support.discord.com/hc/en-us/articles/214836687-Discord-Roles-and-Permissions)
- **ผลกระทบ** ผู้ดูแลยศต่ำที่มี permission ของคำสั่งอาจสั่งให้บอทที่มียศสูงกว่าลงโทษเป้าหมายยศเท่ากันหรือสูงกว่าผู้สั่ง หาก Discord อนุญาตการกระทำนั้นแก่บอท ขอบเขตผลกระทบอยู่ในเซิร์ฟเวอร์ที่บอทสามารถจัดการเป้าหมายได้
- **แก้ / ทดสอบ** ตรวจ guild owner, ลำดับ role ของ actor/target และกฎของแต่ละ action ก่อน REST ใช้ข้อมูล membership ที่เชื่อถือได้และปฏิเสธเมื่ออ่านสิทธิ์ไม่ได้ ทดสอบเป้าหมายยศต่ำ เท่า สูง เจ้าของเซิร์ฟเวอร์ และกรณีบอทสูงกว่าทั้งสองฝ่าย โดยยืนยันว่าเคสปฏิเสธไม่มีการเรียก mutation

#### MOD-02 · กลาง · คำสั่งลงโทษยังส่ง log หลังปิดโมดูล Logs

- **ควรเป็น / ปัจจุบัน** หากปิด Logs ใน `/module` หรือเจ้าของบอทจำกัดกลุ่ม `logs` คำสั่ง Moderation ควรปฏิบัติตามนโยบายส่ง log เดียวกับ log event ปัจจุบัน `sendModEmbed` อ่านช่อง `mod`/`all` และส่งรายละเอียดโดยไม่เช็กสถานะ
- **หลักฐาน** `features/Mod_actions/feature.go:245,363,518,546–565` เทียบกับตัวตรวจใน `features/Logs_mod/feature.go:228–248` และ `internal/storage/storage.go:400`
- **ผลกระทบ** ชื่อเป้าหมายและเหตุผลลงโทษยังอาจถูกโพสต์ในปลายทางเดิมหลัง admin ปิด Logs ขณะที่การลงโทษหลักสำเร็จ
- **แก้ / ทดสอบ** รวมกฎตรวจนโยบายไว้ในทางส่ง moderation log และบันทึกผลส่งอย่างเหมาะสม ทดสอบ Logs เปิด/ปิด, owner deny, SQLite read failure และยืนยันว่าการลงโทษทำงานตามนโยบาย Moderation โดยไม่มี Discord log เมื่อปิด

#### MOD-03 · กลาง · ประวัติ Warn ยาวจนเปิดดูไม่ได้

- **ควรเป็น / ปัจจุบัน** รายการเตือนควรเปิดดูได้เมื่อข้อมูลโต ปัจจุบัน SQL อ่านทุกรายการและรวมเหตุผลทั้งหมดเป็น embed เดียว
- **หลักฐาน** `internal/storage/storage.go:277–291`, `features/Mod_actions/feature.go:372–393`, `internal/commands/embed_builder.go:55`, `internal/commands/commands.go:114–124` คำอธิบาย embed จำกัด 4,096 ตัวอักษร [Discord Message Resource](https://docs.discord.com/developers/resources/message#embed-limits)
- **ผลกระทบ** Discord ปฏิเสธ response เมื่อเกินขนาด ทำให้ผู้ดูแลอ่านประวัติและหา ID เพื่อจัดการรายการลำบาก แม้ข้อมูลยังอยู่
- **แก้ / ทดสอบ** แบ่งหน้าที่ query ด้วยลำดับคงที่ จำกัดความยาวที่ render และจัดการ response failure ทดสอบเหตุผลยาว หลายหน้า ลำดับเวลาเท่ากัน และแยกประวัติสอง guild

### Ticket และการตั้งค่า Logs

#### TKT-01 · สูง · Transcript ส่งไปห้องที่ผู้ชมกว้างกว่า Ticket ได้

- **ควรเป็น / ปัจจุบัน** transcript ควรส่งเฉพาะปลายทางที่อนุมัติให้รับข้อมูล Ticket และจำกัดผู้ชม ปัจจุบันตัวส่งเลือก `ticket → mod → all` แล้วตรวจ guild เท่านั้น และ `/logconfig set type:all` เขียนทับค่า `ticket` ที่แยกไว้ ขณะที่ `/setup` ตั้งช่องทั่วไปโดยไม่เขียนทับ `ticket` โดยตรง
- **หลักฐาน** `features/Utility_ticket/close.go:196,244–263`, `features/Logs_config/feature.go:89–111`, `features/setup/feature.go:117–135`, `internal/storage/storage.go:191–220` เอกสาร `docs/usage.md` กำหนดให้ใช้ช่องที่จำกัดผู้เข้าถึง
- **ผลกระทบ** ข้อความและลิงก์ไฟล์แนบจาก Ticket ส่วนตัวถูกคัดลอกไปห้องที่สมาชิกอื่นอ่านได้เมื่อปลายทางนั้นเปิดกว้างหรือเปลี่ยน ACL หลังตั้งค่า เป็นการเปิดเผยแบบมีเงื่อนไขตามการตั้งค่า ไม่มีหลักฐานว่าปลายทาง Production ตั้งแบบนี้
- **แก้ / ทดสอบ** แยกปลายทาง sensitive ออกจาก bulk setting ตรวจผู้ชมปลายทางก่อนส่งทุกครั้งตามนโยบายทีมงาน และใช้ DM เจ้าของหรือเก็บห้องไว้หากยืนยันไม่ได้ ทดสอบช่องสาธารณะ ช่อง restricted ช่องถูกเปิดสิทธิ์ทีหลัง bulk update และ fallback

#### TKT-02 · กลาง · การเปิด Ticket ทิ้งห้องที่ไม่มีข้อมูล หรือไม่มีปุ่มปิด

- **ควรเป็น / ปัจจุบัน** การเปิดซ้ำหลังความล้มเหลวควรคืนห้องเดิมที่ใช้ได้หรือกู้การเปิดที่ค้าง ปัจจุบันสร้างห้องก่อน insert SQLite ถ้า insert ล้มเหลวห้องค้าง ถ้าส่งข้อความเปิดงานล้มเหลว DB บันทึกว่ามี Ticket เปิดแล้วแต่เจ้าของไม่มีปุ่มปิด การกดเปิดซ้ำจะลิงก์กลับห้องเดิม
- **หลักฐาน** `features/Utility_ticket/feature.go:267–295,348–369,393–405` mutex ต่อ `(guild,user)` กันกดซ้ำใน process แต่ไม่กู้ API/DB failure หรือ restart `/ticket action:close` อยู่ใต้คำสั่ง Administrator (`feature.go:32–41`)
- **ผลกระทบ** เกิดห้องค้าง ห้องซ้ำ หรือ Ticket ที่ต้องให้ admin แก้ กินโควตาห้องและก่อให้เกิดสถานะไม่ตรงกัน
- **แก้ / ทดสอบ** บันทึก opening record ก่อนทำผลข้างเคียง ผูกห้องกับ operation ID และมี reconciliation/ชดเชย รวมทั้งส่งปุ่มใหม่ได้ ทดสอบ API สำเร็จแต่ DB fail, การส่งปุ่ม fail, restart ในแต่ละจุด และกดพร้อมกัน

#### TKT-03 · สูง · มีช่วงที่ Ticket ยังเขียนได้หลังตรวจ transcript ก่อนลบ

- **ควรเป็น / ปัจจุบัน** ปิดห้องหลังยืนยันว่าประวัติที่เก็บครอบคลุมข้อมูลจนถึงการปิด ปัจจุบันอ่าน snapshot สองรอบ อ่านข้อความล่าสุด แล้วเรียก `ChannelDelete` แยกกัน โดยไม่มีขั้นเปลี่ยนห้องเป็นอ่านอย่างเดียว
- **หลักฐาน** `features/Utility_ticket/close.go:173–234`; overwrite ตอนสร้างอนุญาตเจ้าของและทีมงานส่งข้อความ (`features/Utility_ticket/feature.go:321–338`) การอ่านล่าสุดตรวจ ID และครอบคลุมเฉพาะก่อน REST request นั้น
- **ผลกระทบ** ข้อความที่เพิ่มหลังการอ่านครั้งสุดท้าย หรือการแก้ไขหลังตรวจ digest อาจหายถาวรเมื่อห้องถูกลบ แม้โค้ดรายงานว่าบันทึกแล้ว
- **แก้ / ทดสอบ** เพิ่มขั้น `closing` ที่ทำให้การเขียนตามปกติหยุดก่อน snapshot และมีกลไกคืนสิทธิ์เมื่อเก็บไม่สำเร็จ พิจารณา soft close หากบังคับหยุดการเขียนจากผู้มีสิทธิ์ bypass ไม่ได้ ทดสอบ mock ที่มีข้อความเพิ่ม/แก้ระหว่างอ่านกับลบ, lockdown failure และ rollback

#### TKT-04 · กลาง · ห้องถูกลบแล้ว แต่ยังค้างเป็น Open ใน SQLite

- **ควรเป็น / ปัจจุบัน** หลัง Discord ลบห้องแล้ว สถานะควรปิดได้แม้ DB ล่มชั่วคราว ปัจจุบันเส้นทางไม่เก็บประวัติลบห้องก่อน `markClosed` และไม่มี checkpoint สำหรับ restart ส่วน archived recovery จำกัดเงื่อนไขที่ archived แล้วและเปิด policy ตรงกัน
- **หลักฐาน** `features/Utility_ticket/close.go:22–58,231–240,292–311`, `features/Utility_ticket/feature.go:274–295`, `internal/storage/storage.go:372–383` การเปิดครั้งถัดไปเชื่อ `GetActiveTicket` โดยไม่ตรวจว่าห้องยังมีอยู่
- **ผลกระทบ** เจ้าของถูกขวางจากการเปิด Ticket ใหม่ด้วยลิงก์ห้องที่ถูกลบ กรณี admin ลบห้องนอกบอทก็มีผลแบบเดียวกัน
- **แก้ / ทดสอบ** บันทึก close intent ก่อนลบและ reconcile เฉพาะผล `Unknown Channel` ที่ยืนยันได้ แยก 403/timeout จาก 404 และกู้รายการ orphan อย่างปลอดภัย ทดสอบลบสำเร็จแล้ว SQLite fail, restart, admin ลบนอกบอท และ API ห้ามอ่าน

#### TKT-05 · กลาง · ส่ง transcript ซ้ำได้ถ้า upload สำเร็จแต่ checkpoint ค้าง

- **ควรเป็น / ปัจจุบัน** retry ควรทำต่อจากส่วนล่าสุดที่ Discord รับแล้ว ปัจจุบัน `sendPart` ส่งก่อนอัปเดต `sent` จึงมีช่องให้ส่วนที่ส่งไปแล้วถูกส่งซ้ำ และเปลี่ยนผู้ปิด/เหตุผล/ปลายทางจะเริ่มส่วนแรกใหม่ตามโค้ด
- **หลักฐาน** `features/Utility_ticket/close.go:186–219,279–287` ไม่มี ID ของข้อความที่ส่งเก็บใน checkpoint และไม่มีการยืนยันผลส่งก่อน retry
- **ผลกระทบ** มีไฟล์ประวัติซ้ำ เพิ่มจำนวนสำเนาข้อมูลส่วนตัว และทำให้ทีมงานไม่แน่ใจว่าชุดไหนสมบูรณ์
- **แก้ / ทดสอบ** ผูก archive/part กับ operation ID และเก็บตัวระบุข้อความ ตรวจสถานะส่งที่ไม่ชัดเจนก่อนส่งซ้ำ ทดสอบ crash หลัง Discord รับไฟล์, checkpoint fail เฉพาะส่วนกลาง และเปลี่ยนปลายทางโดยผู้ดูแล

### Party

#### PTY-01 · กลาง · Worker หมดอายุข้ามขอบเขตเซิร์ฟเวอร์และโมดูล

- **ควรเป็น / ปัจจุบัน** งานเบื้องหลังควรใช้ guild allowlist และนโยบายของกลุ่ม `party` เหมือนคำสั่ง/ปุ่ม ปัจจุบัน worker อ่านตี้หมดอายุจากทุก guild ใน DB และอัปเดตพร้อมส่งข้อความโดยไม่เช็ก policy
- **หลักฐาน** worker ได้เฉพาะ repo (`features/Utility_party/feature.go:33–42`), query กรองแค่สถานะ/เวลา (`storage.go:339–343`), แล้วแก้ข้อความและประกาศ (`worker.go:42–83`) เทียบกับตัวกรองใน `internal/commands/commands.go:31–60`
- **ผลกระทบ** หาก DB มีตี้จาก guild ที่ถูกถอดออกจาก allowlist แต่บอทยังเข้าถึง Discord ได้ หรือปิดกลุ่มหลังสร้างตี้ บอทยังเปลี่ยนสถานะและโพสต์ข้อความที่นั่น
- **แก้ / ทดสอบ** ใช้ policy เดียวกับ ingress ใน worker และกำหนดกฎชัดเจนว่าจะพักหรือปิด state ภายในเมื่อปิดโมดูล ทดสอบสอง guild ใน SQLite เดียว, ปิดโมดูลหลังสร้าง และย้ายจาก multi-guild เป็น single-guild

#### PTY-02 · กลาง · สถานะปิดถูกเขียนทับ และการ์ดอาจสวนทางกับ DB

- **ควรเป็น / ปัจจุบัน** `expired`/`cancelled` ควรเป็นสถานะปลายทาง เปลี่ยนได้เพียงครั้งเดียวและประกาศตาม state ที่ commit ปัจจุบันการหมดอายุและยกเลิกเขียนตาม ID อย่างเดียว `leave` อ่าน status แต่ไม่ใช้เป็น guard ก่อนคำนวณ `open/full` และบางเส้นทางละเลย error จาก DB/Discord
- **หลักฐาน** `features/Utility_party/feature.go:202–225,262–275,324–368,402–417`, `storage.go:253–263,278–324,334–365`, `worker.go:50–82` ปุ่มยังเช็กสถานะก่อนเริ่ม แต่การเช็กนั้นอยู่คนละขั้นกับการเขียน
- **ผลกระทบ** interaction ที่เริ่มก่อนปิดแต่เขียนทีหลังสามารถทำให้ตี้เปิดอีกครั้งได้ การหมดอายุที่ค้างจากผล query ก่อนยกเลิกสามารถเขียนทับ `cancelled` ได้ Discord/SQLite ล้มเหลวบางจุดแล้วการ์ดอาจบอกว่าสำเร็จหรือแสดงผลเก่า นอกจากนี้ deadline พึ่ง worker รอบ 20 วินาที ปุ่มยังทำงานได้ก่อน worker เปลี่ยนสถานะ
- **แก้ / ทดสอบ** ใช้ conditional transition ใน transaction ที่ตรวจ status, deadline และสิทธิ์หัวตี้ที่เป็นปัจจุบัน ตรวจผล commit ก่อนประกาศ แล้วจัดลำดับ/กู้การ render ทดสอบ leave/cancel/expire สลับลำดับ, double cancel, click หลัง deadline และ fault injection ทั้งสองระบบ

#### PTY-03 · กลาง · ชื่อเกมถูกส่งในข้อความสาธารณะโดยไม่จำกัด mentions

- **ควรเป็น / ปัจจุบัน** การประกาศควร ping เฉพาะหัวตี้หรือผู้เล่นที่ระบบตั้งใจระบุ ปัจจุบันค่าชื่อเกมจากคำสั่งอยู่ใน `Content` รวมกับ mentions โดยไม่ส่ง `AllowedMentions` ในข้อความสร้าง/ประกาศ/ยกเลิก/หมดอายุ
- **หลักฐาน** `features/Utility_party/feature.go:133,171–175,277–287,417`, `worker.go:82` เทียบกับ `AllowedMentions` ที่กำหนดไว้ชัดเจนใน `/poll` และ `/remind` [Discord Allowed Mentions](https://docs.discord.com/developers/resources/message#allowed-mentions-object)
- **ผลกระทบ** หากบอทมีสิทธิ์ mention ที่เกี่ยวข้อง ชื่อเกมอาจทำให้เกิดการแจ้งเตือนที่ผู้ใช้ไม่ได้รับอนุญาตให้สั่งโดยตรง การแจ้งซ้ำอาจเกิดในหลายช่วงของตี้
- **แก้ / ทดสอบ** ส่ง `MessageSend` พร้อม allowlist ของ user IDs ที่อนุญาตในประกาศแต่ละแบบ ทดสอบ assertion ของ outbound JSON ว่าปิดการ parse mentions จาก input และคง ping ผู้เล่นที่กำหนดไว้

#### PTY-04 · กลาง · คิวสำรองไม่มีขอบเขต จนการ์ดและปุ่มอัปเดตไม่ได้

- **ควรเป็น / ปัจจุบัน** รายชื่อยาวควรยังแสดงสถานะจริงและจัดการจากการ์ดได้ ปัจจุบันสมัครสำรองได้ทุกครั้งที่ยังเปิดและข้อมูลทั้งคิวถูกต่อเป็น embed field เดียว
- **หลักฐาน** `features/Utility_party/storage.go:208–220`, `features/Utility_party/feature.go:292–320,434–452,502–511` Discord จำกัดค่าต่อ field ที่ 1,024 ตัวอักษร รายชื่อตัวจริงก็มีปัญหาแบบเดียวกันได้เมื่อใช้ขนาดตี้สูงสุด 50 คน [Discord Embed Limits](https://docs.discord.com/developers/resources/message#embed-limits)
- **ผลกระทบ** เมื่อรายชื่อยาวเกินขนาด DB ยังเปลี่ยน แต่ Discord ปฏิเสธแก้การ์ด การถอนตัว/หมดอายุอาจแสดงปุ่มและรายชื่อเดิมต่อไป
- **แก้ / ทดสอบ** แสดงรายการเท่าที่ใส่ได้พร้อมจำนวนที่เหลือ หรือแบ่งหน้า กำหนดเพดานสำรองตามกติกา และตรวจข้อผิดพลาดจากการแก้การ์ด ทดสอบจำนวนที่ขอบ 1,024, คิวล้น และปิดตี้เมื่อคิวยาว

#### PTY-05 · กลาง · การสร้างตี้สำเร็จบางส่วนทิ้งข้อมูลที่ใช้งานไม่ได้

- **ควรเป็น / ปัจจุบัน** ตี้เปิดต้องมีหัวตี้และการ์ดที่อ้างกลับได้ ปัจจุบัน insert ตี้กับสมาชิกหัวตี้แยกกัน โพสต์การ์ดหลัง insert และละเลย error ของการบันทึก message ID
- **หลักฐาน** `features/Utility_party/storage.go:67–90`, `features/Utility_party/feature.go:161–182`, `features/Utility_party/worker.go:63–83`
- **ผลกระทบ** SQLite อาจมีตี้ไม่มีหัวตี้หรือไม่มีการ์ด ถ้าการ์ดถูกสร้างแต่ message ID ไม่ถูกบันทึก worker จะหมดอายุใน DB โดยแก้การ์ดไม่ได้
- **แก้ / ทดสอบ** ทำ party+host ใน transaction ใช้สถานะเริ่มต้นและกู้หรือเก็บกวาดเมื่อโพสต์/บันทึก ID ไม่สำเร็จ ทดสอบ insert หัวตี้ fail, Discord timeout หลังรับข้อความ, message ID update fail และ restart

#### PTY-06 · ต่ำ · การ์ดบอกว่าคนไม่ครบแม้ตี้เต็มก่อนหมดเวลา

- **ควรเป็น / ปัจจุบัน** เมื่อหมดอายุ การ์ดควรแสดงจำนวนจริงและเหตุผลที่ปิด ปัจจุบัน worker ปิดทั้ง `open` และ `full` แต่ข้อความในการ์ด `expired` ระบุ “คนยังไม่ครบ” เสมอ
- **หลักฐาน** `features/Utility_party/storage.go:339–343`, `features/Utility_party/feature.go:459–470`, `worker.go:75–82` ข้อความประกาศในห้องใช้จำนวนจริง จึงอาจขัดกับการ์ด เช่น 5/5
- **ผลกระทบ** สมาชิกเข้าใจผิดว่าตี้ที่รวมครบแล้วล้มเหลว
- **แก้ / ทดสอบ** ให้ข้อความหมดเวลาสะท้อนผลจริงตามจำนวนผู้เล่น เพิ่ม fixture 4/5 และ 5/5 แล้วตรวจข้อความการ์ดและประกาศคู่กัน

#### PTY-07 · กลาง · อดีตหัวตี้ยังมีสิทธิ์เมื่อออกจากตี้ที่เหลือแต่ตัวสำรอง

- **ควรเป็น / ปัจจุบัน** สิทธิ์หัวตี้ควรอยู่กับสมาชิกปัจจุบัน หรือใช้กติกาปิดตี้เมื่อโอนหัวตี้ไม่ได้ ปัจจุบันหัวตี้สามารถเปลี่ยนตัวเองเป็นสำรองแล้วถอนตัวได้ หากตอนนั้นเหลือแต่สำรอง โค้ดไม่เลื่อนใครขึ้นเพราะผู้ถอนเป็นสำรอง แล้ว query หาหัวตี้ใหม่เฉพาะตัวจริง จึงเก็บ `HostID` ของผู้ที่ออกไป
- **หลักฐาน** `features/Utility_party/storage.go:208–220,283–314` และปุ่มยกเลิกตรวจ `Party.HostID` โดยไม่ตรวจการเป็นสมาชิก (`features/Utility_party/feature.go:378–399`)
- **ผลกระทบ** สมาชิกที่เหลือไม่มีหัวตี้ที่อยู่ในรายชื่อ ขณะที่ผู้ถอนตัวยังมีสิทธิ์ยกเลิกตี้ การเลือกว่าจะเลื่อนสำรอง โอนให้สมาชิกโดยตรง หรือปิดตี้ยังเป็นเรื่องของกติกา
- **แก้ / ทดสอบ** ทำให้การเปลี่ยน role และการส่งต่อหัวตี้รักษา invariant ว่าตี้ที่เปิดต้องมีหัวตี้ที่เป็นสมาชิก ทดสอบ walk-through ของ state ที่หัวตี้เป็นสำรองก่อนออก, ตี้เหลือแต่สำรอง และกดถอนตัวซ้ำ โดยตรวจ `host_id` และสิทธิ์ยกเลิกหลังการเปลี่ยน

### Message Logs, Member Logs, Moderation Logs และ Voice Logs

#### LOG-01 · สูง · Message Logs คัดลอกเนื้อหาจากห้องส่วนตัวข้ามขอบเขตผู้ชม

- **ควรเป็น / ปัจจุบัน** ผู้ชมปลายทางควรเป็นกลุ่มที่ได้รับอนุญาตให้อ่านเนื้อหาจากต้นทาง หรือให้ log บันทึกเฉพาะ metadata ปัจจุบัน cache รับข้อความจากทุกห้องที่บอทได้รับ event ใน guild ที่เปิดฟีเจอร์ และส่งเนื้อหาก่อน/หลังแก้ไข ข้อความที่ลบ และชื่อไฟล์ ไปช่อง log เดียว
- **หลักฐาน** `features/Logs_message/feature.go:92–127,138–197,221–270` ไม่มี scope ตามห้องต้นทางหรือ check ผู้ชมปลายทาง `features/Logs_config/feature.go:89–111` ตรวจสิทธิ์ของบอทในการส่ง ไม่ได้ตรวจสิทธิ์ของผู้อ่าน
- **ผลกระทบ** ข้อความจาก Ticket, หัวข้อส่วนตัว หรือห้องจำกัดสิทธิ์อาจไปถึงสมาชิกที่มองไม่เห็นห้องเดิม ภายใน guild เดียวกัน เงื่อนไขคือเปิด Message Content/Message Logs และบอทเข้าถึงทั้งสองด้าน
- **แก้ / ทดสอบ** กำหนด source allowlist และปลายทางตามระดับข้อมูล แยกข้อมูล Ticket ออกโดยปริยาย และปฏิเสธการคัดลอกเนื้อหาเมื่อยืนยันผู้ชมไม่ได้ ทดสอบ event แก้ไข/ลบในห้อง private, public, private thread และกรณี ACL เปลี่ยนหลังตั้งค่า

#### LOG-02 · สูง · Voice Log ใช้ session ข้าม guild ของบัญชีเดียวกัน

- **ควรเป็น / ปัจจุบัน** การเข้า/ย้าย/ออกต้องอ่าน session จาก guild ของ event ปัจจุบัน lookup/write/delete โดย `userID` อย่างเดียว แล้วใช้ `guildID` ของ event เลือกช่องส่ง log
- **หลักฐาน** `features/Voice_log/feature.go:41–85,105–139` เทียบ `features/Voice_activity/feature.go:135–152` ที่ใช้ `(guild,user)`
- **ผลกระทบ** เมื่อมีเหตุการณ์ของบัญชีเดียวจากคนละ guild สลับกัน หรือค้างจาก event ที่ไม่ได้ประมวลผล ข้อความในอีก guild อาจใส่ ID ห้องเดิมและระยะเวลาจาก guild แรก การแสดงชื่อห้องจริงยังขึ้นกับ Discord client
- **แก้ / ทดสอบ** ใช้ `(guildID,userID)` เป็นคีย์และใช้ before state เฉพาะ guild เดียวกัน ล้าง state เมื่อหยุดติดตาม ทดสอบสอง guild ที่ใช้ user ID เดียวกัน, event มาสลับลำดับ และ assert payload ไม่มี channel ID ของอีก guild

#### LOG-03 · กลาง · ระบุผู้ลบ ผู้เตะ หรือผู้ Timeout ผิดจาก Audit Log เก่า

- **ควรเป็น / ปัจจุบัน** ควรระบุผู้กระทำเมื่อจับคู่เหตุการณ์ได้มั่นใจ ปัจจุบันเลือกจากรายการล่าสุดที่มี Target ID ตรง โดยไม่เทียบช่อง เวลา หรือลักษณะการเปลี่ยนแปลงที่เกี่ยวข้องกับ event
- **หลักฐาน** `features/Logs_message/feature.go:234–247`, `features/Logs_mod/feature.go:143–166,192–210` และตรวจพบว่า `onMemberUpdate` อ่าน audit event ประเภทปรับสมาชิกทั่วไปเพียงสองรายการก่อนจับคู่ target
- **ผลกระทบ** เหตุการณ์ใหม่อาจถูกโยงกับผู้ดูแลหรือเหตุผลจากครั้งก่อน ทำให้บันทึกที่ใช้สืบสวนเข้าใจผิด
- **แก้ / ทดสอบ** เพิ่ม correlation ตาม action, target, time, channel และ field ที่เปลี่ยนเมื่อ Discord ให้ข้อมูลเพียงพอ ถ้าคลุมเครือระบุ “ไม่ทราบ” ทดสอบ target เดียวสองช่อง, audit entry เก่า, เปลี่ยน nickname กับ timeout ใกล้กัน และ audit API มาช้า

#### LOG-04 · กลาง · Member Logs ข้ามการเปลี่ยน role ครั้งแรกหลังเริ่มหรือเปิดใช้งาน

- **ควรเป็น / ปัจจุบัน** หาก Gateway มี before state ควรบันทึกการเปลี่ยนแปลงครั้งแรกได้ ปัจจุบัน `onMemberUpdate` เก็บ snapshot ใหม่แล้วคืนทันทีหากไม่มีค่าเดิมใน map แม้เป็นการเพิ่ม/ถอดยศที่สำคัญ
- **หลักฐาน** `features/Logs_member/feature.go:175–198,215–242` map แยกตาม guild/user แล้ว แต่เริ่มจากว่าง และ handler ใช้ค่าเดิมจาก map เท่านั้น
- **ผลกระทบ** การเปลี่ยนสิทธิ์ครั้งแรกของสมาชิกที่อยู่ก่อนบอทเริ่มอาจไม่อยู่ใน log ที่ทีมงานใช้ตรวจย้อนหลัง
- **แก้ / ทดสอบ** ใช้ before state ที่เชื่อถือได้เมื่อมี แยก baseline ที่ไม่ทราบจาก “ไม่มีการเปลี่ยนแปลง” และเสริม reconciliation ตามความสำคัญของ log ทดสอบ restart กับ member ที่มีอยู่เดิม, first update ที่เพิ่ม role และ event ที่ไม่มี before state

### Voice Activity และ Reminder

#### VOC-01 · กลาง · เวลาห้องเสียงสะสมหายเมื่อ process หยุดฉับพลัน

- **ควรเป็น / ปัจจุบัน** สถิติที่แสดงควรกู้คืนได้ตามช่วงสูญข้อมูลที่กำหนด ปัจจุบันช่วงที่ยัง active และเวลาที่ SQLite เขียนไม่สำเร็จอยู่ใน memory ตัวจับเวลาทุก 15 วินาที retry เฉพาะ `pending` เวลาของ session ปกติถูกเขียนตอนย้าย/ออกหรือหยุดอย่างปกติ
- **หลักฐาน** `features/Voice_activity/feature.go:37–75,138–186,203–232,236–252` ไม่มี persisted checkpoint สำหรับช่วง active
- **ผลกระทบ** เวลาที่เพิ่งแสดงใน `/voiceactivity` หรือช่วงยาวทั้งหมดนับจากเข้า voice อาจหายจากการ restart แบบไม่ผ่าน shutdown และ leaderboard ต่ำกว่าจริง
- **แก้ / ทดสอบ** กำหนดช่วงสูญข้อมูลที่รับได้และ checkpoint เช่น บันทึก timestamp ที่คิดเวลาไปล่าสุด แยก guild/user และ reconcile เมื่อกลับมา ทดสอบ restart ระหว่าง active, DB เขียนล้มเหลว และย้ายห้องใกล้เวลา checkpoint โดยไม่ double count

#### RMD-01 · กลาง · Reminder อาจส่ง DM ซ้ำหลังตกค้างใน lease

- **ควรเป็น / ปัจจุบัน** การส่งซ้ำหลังผลลัพธ์ไม่ชัดเจนควรมีขอบเขตหรือ deduplication ปัจจุบันส่ง DM สำเร็จแล้วค่อยลบ job เมื่อ process หยุดหรือ DB error ระหว่างสองขั้น job จะถูก claim อีกเมื่อครบ lease
- **หลักฐาน** `features/Utility_remind/worker.go:53–73`, `storage.go:78–88,118–141` `attempts` จำกัด retry ที่บันทึกผลการส่งล้มเหลวเท่านั้น ไม่มีตัวกรอง attempts สำหรับแถว `processing` ที่ lease หมด
- **ผลกระทบ** ผู้ใช้ได้รับ DM ซ้ำ งานที่ค้างจากข้อผิดพลาดเดิมอาจถูกเรียกซ้ำต่อเนื่องถ้าการบันทึกผลยังล้มเหลว
- **แก้ / ทดสอบ** ใช้ delivery ID ที่คงที่ จัดเก็บสถานะผลส่งที่ไม่แน่ชัดและจำกัดการ claim ซ้ำ พิจารณา Discord nonce สำหรับ retry ที่อยู่ในหน้าต่าง dedup ของ API ทดสอบ REST รับ DM แล้ว DB fail, context cancel หลัง send และ restart หลัง lease หมด [Discord Create Message](https://docs.discord.com/developers/resources/message#create-message)

#### RMD-02 · กลาง · รายการ Failed ครองโควตาเซิร์ฟเวอร์ได้ไม่มีกำหนด

- **ควรเป็น / ปัจจุบัน** โควตาควรป้องกันภาระงานโดยยังให้สมาชิกใหม่ใช้งานได้เมื่อรายการเก่าจบแล้ว ปัจจุบันนับทุกสถานะ และงาน `failed` เหลือใน DB จนเจ้าของสั่งยกเลิก
- **หลักฐาน** `features/Utility_remind/storage.go:32–52,70–76,128–145` กระบวนการตั้งสถานะ failed สำหรับ DM ที่ส่งไม่ได้ถาวรอยู่ที่ `worker.go:64–69` ไม่มีการคืนโควตาสำหรับงาน failed ในเส้นทาง worker
- **ผลกระทบ** guild ที่สะสมงาน failed ถึง 1,000 รายการจะเพิ่ม reminder ไม่ได้แม้ไม่มีงานรอส่ง สมาชิกที่ออกไปหรือปิด DM ทำให้งาน failed ค้างได้ตามปกติ
- **แก้ / ทดสอบ** แยกโควตางาน active จากประวัติ failed และกำหนด retention หรือทางดูแลโควตา ทดสอบมี failed เต็ม guild แล้วสมาชิกใหม่ยังสร้างได้ และงาน pending/processing ยังถูกจำกัดตามเดิม

### ติดตั้งและอัปเดต

#### OPS-01 · สูง · ตัวอัปเดตรันไบนารีใหม่ด้วย root ก่อนตรวจความพร้อม

- **ควรเป็น / ปัจจุบัน** ให้สิทธิ์ root เฉพาะขั้นสลับไฟล์และควบคุม service และตรวจ candidate ภายใต้สิทธิ์เท่าที่จำเป็น ปัจจุบัน updater คัดลอก candidate จาก `--binary` ลง staging แล้วรันโปรแกรมนั้นผ่าน `sudo ... -check` ก่อน service start และใช้ root เรียก installed binary เพื่อเช็ก readiness ตัวติดตั้งมีเส้นทางคล้ายกันเมื่อใช้ไฟล์ config เดิม
- **หลักฐาน** `scripts/update.sh:19–28,112–117,161–182`, `scripts/install.sh:18–27`, `deploy/discord-bot.service:6–28` ตัว service ใช้บัญชี `discord-bot` และ hardening แต่การรัน CLI ผ่าน sudo อยู่นอกข้อจำกัดนั้น
- **ผลกระทบ** ผลเสียจาก candidate ที่เสียหายหรือไม่อยู่ในขอบเขตความเชื่อถือขยายจากสิทธิ์บัญชี service เป็น root เมื่อผู้ดูแลรัน installer/updater ช่องทางนี้ต้องมีขั้นตอนของผู้ติดตั้งหรือ supply chain ไม่มีเส้นทางจากคำสั่ง Discord ที่พบ
- **แก้ / ทดสอบ** ตรวจ artifact ด้วย verifier ที่เชื่อถือได้ และทำ config/health check ด้วยการอ่านหรือภายใต้ service account ใช้ mock `sudo`/systemd และ binary ทดสอบที่บันทึก effective UID ยืนยันว่า candidate ไม่ถูกรันเป็น root ทั้ง install, update, readiness และ rollback

## 3. ความเสี่ยงที่ยังต้องยืนยัน

| ID / ระดับเบื้องต้น | พฤติกรรมที่ควรเป็นและหลักฐานที่มี | ผลกระทบที่คาดและแนวทางยืนยัน/แก้ |
| --- | --- | --- |
| RISK-01 · กลาง · Roles | การ deny ควรหยุด grant ตามช่วงเวลาที่นิยามไว้ `change` อ่าน allowlist แล้วเรียก Discord หลังตรวจ role จาก REST อีกหลายครั้ง (`features/roles/feature.go:26–46,73–108`) การเปลี่ยน allowlist, role permissions หรือ channel overwrite ระหว่างนั้นยังไม่ได้ตรวจแบบจำลองเวลา | สิทธิ์อาจถูก grant ต่อหลัง admin กดยกเลิกหรือหลัง policy เปลี่ยน ทดสอบ mock ให้คำสั่ง deny แทรกระหว่างตรวจและ grant รวมทั้งยศ permission 0 ที่มี channel overwrite ทบทวนว่าต้อง serialize การ deny/grant ใน process หรือ reconcile การเปลี่ยนสิทธิ์ภายนอก |
| RISK-02 · กลาง · Ticket | สิทธิ์ทีมงานในการปิด Ticket ควรตรงกับผู้ที่เข้าถึง Ticket เดิม `createTicket` ติด overwrite ตาม role ตอนเปิด แต่ `checkCloser` เทียบกับ role จาก config ปัจจุบัน และ close worker รับ request หลังผ่านสิทธิ์ (`features/Utility_ticket/feature.go:297,333–345`, `close.go:61–84,113–159`) | เปลี่ยนยศทีมงานระหว่างมี Ticket เปิดอาจทำให้ผู้เห็นห้องเดิมกับผู้มีสิทธิ์ปิดต่างกัน หรือมี close ที่เริ่มก่อนเพิกถอนสิทธิ์ ทดสอบ role rotation, การย้าย/ซิงก์ category permissions และ revoke ก่อนลบใน mock หากผูกกับ Ticket ให้บันทึก role ต่อ Ticket หรืออัปเดต overwrite/revalidate ตามนโยบายเดียวกัน |
| RISK-03 · กลาง · Ticket | ควรจำกัดทรัพยากรตามขนาดงาน `collectMessages` สะสมข้อความทุกหน้า ส่วน renderer เก็บชิ้น HTML ทั้งหมด และ `closeTicket` อ่านใหม่ระหว่าง verify (`features/Utility_ticket/transcript.go:31–70,95–123`, `close.go:173–227`) | Ticket ใหญ่หลายห้องที่ปิดพร้อมกันอาจทำให้ RAM/REST budget สูงหรือปิดไม่ได้ ยังไม่ได้วัดเพดานจริง ใช้ synthetic history และ mock rate limit วัด RAM, เวลาปิด และจำนวน worker ก่อนกำหนด streaming หรือคิวรวม |
| RISK-04 · กลาง · Gateway/Logs | ระบบควรรับ burst ตามทรัพยากร และไม่ใช้ event เก่าทับ state ใหม่ `gate.run` สร้าง goroutine ต่อ event และหลาย handler เรียก Discord พร้อมกัน (`main.go:27–47,294–348`, `features/Logs_message/feature.go:130–201`, `features/Voice_activity/feature.go:121–156`) | event ที่ซ้อนกันอาจทำลำดับประกาศผิดหรือทำให้ goroutine/REST ค้างจำนวนมาก ทดสอบ workload จำลองที่มี burst และ REST latency ตรวจ bounded queue, การจัดลำดับต่อ entity และ shutdown |
| RISK-05 · กลาง · Supply chain | ตัวอัปเดตควรยืนยัน provenance ของ release ปัจจุบันไบนารี/แพ็กเกจกับ `SHA256SUMS` มาจาก release เดียวกัน และ workflow อ้าง Actions ด้วย major tags (`internal/upgrade/download.go:31–104`, `scripts/get.sh:22–46`, `.github/workflows/ci.yml:17–23,53–76`) | checksum ตรวจความครบถ้วนได้ แต่ความเชื่อถือยังผูกกับ GitHub release และ build workflow ไม่ได้ตรวจสิทธิ์จริงของ repository/branch protections หรือ attestation ภายนอก ทดสอบ verifier ด้วย fixture ที่ hash ถูกแต่ signer/provenance ไม่ตรง ทบทวน pin actions, release attestation และการตรวจที่ฝั่งผู้ติดตั้ง |
| RISK-06 · กลาง · Reminder | ต้องกำหนดว่าปิดกลุ่ม `utility` แล้ว job ที่ claim อยู่ควรส่งต่อหรือหยุด ปัจจุบันตรวจ setting ตอน claim แต่ `deliverBatch` ส่ง DM โดยไม่ตรวจอีก (`features/Utility_remind/storage.go:85–105`, `worker.go:45–63`) | DM ที่กำลังประมวลผลอาจส่งหลังผู้ดูแลปิดฟีเจอร์ ทดสอบสลับนโยบายหลัง claim ก่อน send หากปิดต้องหยุดทันที ให้ตรวจซ้ำก่อนส่งและคืน lease เมื่อไม่ส่ง |
| RISK-07 · กลาง · Ticket HTML | ลิงก์ใน HTML ควรรับเฉพาะ scheme/origin ที่กำหนด ตัว renderer escape HTML แต่บันทึก attachment URL จาก Discord ตรง ๆ (`features/Utility_ticket/transcript.go:126–145`) | จากโค้ดนี้ยังยืนยันไม่ได้ว่า Discord จะคืน URL นอกนโยบายสำหรับข้อมูลจากผู้ใช้ เสริม scheme allowlist, `rel=noopener noreferrer` และทดสอบ renderer ด้วย fixture ของ URL และข้อความที่มีอักขระ HTML โดยไม่เปิด URL ภายนอก |

## 4. Business Rules ที่ต้องตกลง

| เรื่อง | พฤติกรรมปัจจุบัน | เรื่องที่ต้องตัดสินและ acceptance case |
| --- | --- | --- |
| Party หลังคนครบ | มี `full` และยังเห็นทุกปุ่ม คนที่พยายามเข้าตัวจริงเพิ่มถูกปฏิเสธ สำรองและถอนตัวยังทำได้ ผู้มีสิทธิ์ยังยกเลิกได้ เมื่อเติมจนเต็มอีกครั้งเส้นทาง `party_join` ประกาศได้อีก ไม่มีสถานะเริ่มเกม (`features/Utility_party/feature.go:216–290,531–565`) | ครบคนคือปิดรับสมัครหรือยังรอสำรอง ต้องประกาศครั้งเดียวตลอดอายุตี้หรือทุกครั้งที่กลับมาเต็ม ทดสอบ `full → open → full`, กดแต่ละปุ่มหลังเต็ม และเมื่อถึงเวลานัด |
| Party หมดเวลา/หัวตี้ | เวลานัดที่เร็วกว่า deadline ถูกใช้เป็น deadline ได้ ตี้เต็มก็หมดเวลา และผู้มี Manage Server ยกเลิกได้ (`features/Utility_party/feature.go:139–145,378–385`, `storage.go:339–343`) | อยากให้เวลานัดทำอะไรนอกเหนือจากปิดรับสมัคร ใครยกเลิกได้ และถ้าเหลือแต่สำรองจะโอนหัวตี้หรือปิด ทดสอบตี้เต็ม/ไม่เต็มที่เวลานัดและทุกกลุ่มสิทธิ์ |
| Poll | บอทเป็นผู้โพสต์ Native Poll พร้อมแสดงผู้สั่งในข้อความ โค้ดไม่ได้เก็บ ownership เพื่อใช้ปิดก่อนกำหนด (`features/Utility_poll/feature.go:36–66`) | ถ้าจะเพิ่ม manual close ให้กำหนดว่าจะให้เฉพาะผู้สร้างหรือมี moderator override และผูก `(guild, channel, message, creator)` ทดสอบผู้สร้าง คนอื่น moderator และคนจาก guild อื่น |
| Moderation ว่าด้วย Warn | ผู้มีสิทธิ์ `/warn` อ่านและลบ warning ของสมาชิกคนอื่นใน guild ได้ การลบเป็น hard delete (`features/Mod_actions/feature.go:163,372–409`, `internal/storage/storage.go:294–300`) | ลบได้เฉพาะผู้เตือนเดิมหรือ moderator ทุกคน ต้องเก็บผู้ลบและเหตุผล/ประวัติหรือไม่ ทดสอบผู้เตือนเดิม moderator อีกคน และ guild อื่น |
| Voice/ข้อมูลสมาชิก | `/voiceactivity` เปิดให้ดูผู้อื่นใน guild, แสดงสถานะปัจจุบันและเวลาห้องเสียงล่าสุด, `/voicetop` เปิดเผยอันดับ และ `/status` แสดงข้อมูล process ร่วมแก่ Administrator แต่ละ guild (`features/Voice_activity/feature.go:77–104,236–293`, `features/Admin_status/feature.go:20–37,45–110`) | กำหนดผู้ชม, opt-in, retention และว่าจะรวม private voice/อดีตสมาชิกไหม รวมถึงสิทธิ์ดูข้อมูล host ระหว่าง tenant ทดสอบปิดสิทธิ์การมองห้องและสิทธิ์ของ guild admin เทียบกับ bot owner |
| Roles | allowlist อนุญาตยศ permission ระดับ guild เท่ากับศูนย์ เอกสารระบุว่ายศนั้นอาจยังเปิดห้องผ่าน overwrite และ deny ไม่ถอนยศเดิม (`features/roles/feature.go:26–71`, `docs/usage.md`) | ยศที่เปิดห้อง restricted สามารถแจกเองได้ตามนโยบายหรือไม่ และต้องถอนสิทธิ์ย้อนหลังไหม ทดสอบ role ที่มี View Channel overwrite, ยศที่ถูก deny หลังผู้ใช้ได้รับแล้ว และการเอายศออกเอง |
| Ticket/Logs | ใช้นโยบายระดับ guild, transcript ส่ง DM เจ้าของเป็นหลักเมื่อไม่มี log target หรือส่งสำเนาแบบพยายามเมื่อมี target และเก็บไฟล์แนบเป็นลิงก์ (`features/Utility_ticket/close.go:196–219,244–276`, `transcript.go:142–146`) | ใครควรได้สำเนา เก็บไฟล์จริงหรือเพียงลิงก์ เก็บนานเท่าไร ห้าม export ห้องประเภทใด และควรปฏิบัติอย่างไรเมื่อปิดโมดูลระหว่างทำงาน ทดสอบ DM ปิด, ลิงก์หมดอายุ, เปลี่ยนปลายทางและ revoke ระหว่างปิด |

## 5. บัญชีฟีเจอร์และสถานะการตรวจ

| โมดูล | วัตถุประสงค์และเส้นทางที่ตรวจ | ผลอ้างอิง |
| --- | --- | --- |
| `Admin_module` | Administrator เปิด/ปิดกลุ่มตาม guild ตรวจสิทธิ์ slash และ component, owner limits และ bulk transaction | MOD-02, PTY-01, RISK-06 เป็นผลข้ามฟีเจอร์ที่ต้องแก้ใน worker/ปลายทาง |
| `Admin_status` | Administrator อ่าน uptime, CPU/RAM และข้อมูล process ที่ใช้ร่วมกัน | Business Rule เรื่องข้อมูล host |
| `Fun_choose` | เลือกหนึ่งคำตอบจากรายการที่ผ่าน validation | public utility ไม่มี state หรือเป้าหมายให้แก้ |
| `Fun_coinflip` | สุ่มหัว/ก้อย | public utility ไม่มี state |
| `Fun_roll` | สุ่มลูกเต๋าหรือช่วงตัวเลข ตรวจ parsing และขอบเขต | public utility ไม่มี state |
| `Logs_config` | Administrator เลือกห้อง log ใน guild และตรวจสิทธิ์บอท | TKT-01, LOG-01 |
| `Logs_member` | บันทึกเข้า/ออกและเปลี่ยน nickname/role, cache แยก guild | LOG-04 |
| `Logs_message` | cache ข้อความและ mirror edit/delete เมื่อเปิด policy | LOG-01, LOG-03, RISK-04 |
| `Logs_mod` | บันทึก ban/unban/kick/timeout จาก event | LOG-03 และตรวจเทียบ MOD-02 |
| `Mod_actions` | ban/unban/kick/timeout/untimeout/warn/purge ด้วย permission แยกคำสั่ง | MOD-01 ถึง MOD-03 |
| `Utility_avatar` | อ่าน avatar ของ user ที่เลือกหรือของผู้สั่ง | ไม่พบการอ่านข้อมูล guild ส่วนตัวหรือการแก้ state ใน handler นี้ |
| `Utility_party` | ตั้งตี้, join/sub/leave/cancel, โอนหัวตี้, expiry และประกาศ | PTY-01 ถึง PTY-07 |
| `Utility_poll` | สร้าง Native Poll ตามสิทธิ์ Send Polls | ไม่พบเส้นทางปิด Poll ใน snapshot นี้ |
| `Utility_remind` | เตือนตัวเองทาง DM, job ตาม guild+user, lease/retry/cancel | RMD-01, RMD-02, RISK-06 |
| `Utility_roleinfo` | อ่าน role ใน guild ปัจจุบันรวม permission สำคัญ | read-only ข้อมูล role, ตรวจเลือกตาม guild |
| `Utility_serverinfo` | อ่านข้อมูลและจำนวนรวมของห้อง/ยศของ guild ปัจจุบัน | read-only, อาจเปิดเผยจำนวนห้องที่ผู้ใช้มองไม่เห็นตามนโยบายที่เลือก |
| `Utility_ticket` | private channel, admission, close/confirm, transcript/DM, recovery | TKT-01 ถึง TKT-05, RISK-02/03/07 |
| `Utility_timestamp` | แปลงเวลาที่ผู้ใช้ป้อนเป็น Discord timestamp | public utility ไม่มี state |
| `Utility_userinfo` | โปรไฟล์ Discord และข้อมูลสมาชิกจาก guild ที่สั่ง | read-only, ขอบเขต membership ตาม guild |
| `Voice_activity` | เวลา voice รายคนและ leaderboard พร้อม SQLite | VOC-01, RISK-04 และ Business Rule ด้านความเป็นส่วนตัว |
| `Voice_log` | ข้อความเข้า/ออก/ย้ายห้องเสียง | LOG-02 |
| `help` | แสดงคำสั่งและตัวอย่างตามโมดูล/สิทธิ์ | ตรวจ `CanUse` และค่าของ guild |
| `ping` | แสดง latency/สถานะตอบสนองใน interaction | public utility ไม่มี state |
| `roles` | สมาชิกเพิ่ม/ถอด role ให้ตัวเอง, Administrator ตั้ง allowlist | RISK-01 และ Business Rule เรื่อง channel overwrite |
| `setup` | Administrator ตั้งค่า guild และ `/repair` เปลี่ยน reference ที่หาย | ตรวจสิทธิ์ component, guild/type, การเทียบค่าเดิมตอนเขียนใน `internal/storage/repair.go:30–57` รวม TKT-01 |
| `welcome` | ตั้งค่าข้อความต้อนรับและส่งเมื่อ member join | ตรวจ admin, guild/type, module/intent และจำกัด mention เฉพาะสมาชิกใหม่ (`features/welcome/events.go:24–44`) |

ตรวจระบบร่วมแบบเจาะเส้นทางสำคัญด้วย ได้แก่ `main.go`, registry/dispatch/permissions, Guild policy และ SQLite, การซิงก์คำสั่งและ feature catalog, การตั้งค่าและจัดเก็บข้อมูล credential, health endpoint ที่ bind loopback, backup/restore, desktop update และ Linux/systemd/CI ที่เกี่ยวกับการเผยแพร่และสิทธิ์การรัน พบ OPS-01 และ RISK-05 ในงานเผยแพร่/อัปเดต

### ส่วนที่ยังไม่ได้ตรวจหรือยืนยัน

- พฤติกรรม end-to-end บน Discord จริง รวมถึง installed command permissions, Role hierarchy, channel overwrites, actual Gateway intents, สถานะ/การตั้งค่า guild และข้อมูลจริงในฐานข้อมูล ไม่ได้ต่อ Production หรือ sandbox Discord
- ยังไม่ได้รัน unit, integration, race detector, load test, migration/rollback exercise หรือ fault injection กรณีทดสอบในรายงานเป็นเกณฑ์สำหรับยืนยันหลังแก้
- ยังไม่ได้ audit ซอร์สของ dependencies, CVE/SCA, ประวัติ git/secret scanning, binary/release assets ที่เผยแพร่จริง, ความปลอดภัยของบัญชีผู้เผยแพร่ หรือ effective ACL ของเครื่องติดตั้ง
- Windows/macOS installer/runtime, Linux hardening และ CLI ช่วยพัฒนา/สร้างแพ็กเกจได้รับการอ่านเฉพาะที่เกี่ยวข้องกับขอบเขตความเชื่อถือและผลกระทบต่อข้อมูล ยังไม่ได้ตรวจเชิงปฏิบัติแยกตาม OS
