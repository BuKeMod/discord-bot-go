# Phase 4 — ทดสอบและแจกจ่ายโปรแกรม

[Phase 1](phase-01-reliability.md) · [Phase 2](phase-02-easy-installation.md) · [Phase 3](phase-03-developer-experience.md) · **Phase 4** · [Phase 5](phase-05-user-experience.md)

สถานะ · สร้างและตรวจแพ็กเกจในเครื่องแล้ว รอผล GitHub Actions และ Ubuntu จริง

**เป้าหมาย** คนดาวน์โหลดเลือกแพ็กเกจตรงกับเครื่อง แตกไฟล์แล้วใช้ขั้นตอนจาก Phase 2 ได้ ผู้ดูแลสร้างไฟล์รุ่นเดียวกันซ้ำได้จาก Git

**ฐานที่มีแล้ว** `cmd/botdev build` รองรับ 6 เป้าหมาย ส่วน `scripts/package.sh` สร้างแพ็กเกจ Linux และ `scripts/deploy_test.sh` จำลองการติดตั้งกับ systemd

## งานตามลำดับ

- [x] **4.1 ตั้ง CI** ทดสอบจาก checkout ใหม่ใน GitHub Actions เมื่อ push หรือเปิด PR ตรวจ catalog, Go tests, vet และ race detector บน Linux รวมถึงการทดสอบสคริปต์แบบจำลอง
- [ ] **4.2 ทดลอง Linux จริง** ใช้ Ubuntu runner เปิด binary ด้วย `-check` และ config ทดสอบ ตรวจการติดตั้ง อัปเดต lock และ rollback ในสภาพแวดล้อมแยกที่มี systemd ใช้งานได้
- [x] **4.3 ทำชุด build และ package** ใช้ Windows, Linux และ macOS คู่กับ amd64 และ arm64 สร้าง ZIP สำหรับ Windows และ tar.gz สำหรับ Linux/macOS ระบุเวอร์ชันในชื่อไฟล์และในโปรแกรม
- [x] **4.4 ตรวจสิ่งที่จะแจก** ใช้รายชื่อไฟล์ที่อนุญาตให้บรรจุ เช่น binary, README และ `.env.example` รวมตัวติดตั้ง systemd เฉพาะ Linux ตรวจสิทธิ์รันและสร้าง SHA-256 checksums
- [x] **4.5 เตรียม Release** ให้ tag รุ่นใหม่เรียกขั้นตอนสร้างแพ็กเกจและร่าง release notes พร้อมวิธีอัปเกรด ทดสอบด้วย artifact ภายในก่อนเผยแพร่ กำหนดผู้อนุมัติและข้อกำหนด License กับเจ้าของโครงการ
- [x] **4.6 ประเมินการอัปเดตในตัว** หลังรูปแบบ Release คงที่ จึงประเมินคำสั่งตรวจเวอร์ชันและอัปเดตที่ยืนยันแหล่งที่มาและกู้คืนรุ่นเดิมได้

## เกณฑ์ปิด Phase

- [ ] CI ตรวจพบ catalog เก่าและการทดสอบล้มเหลวได้จริง งาน Release หยุดเมื่อขั้นตรวจไม่ผ่าน
- [x] แตกแพ็กเกจครบ 6 แบบ ตรวจชนิด binary, checksum, README และการไม่มี token หรือฐานข้อมูลผู้ใช้
- [ ] ระบุในผลทดสอบว่าเป้าหมายใดรันจริงและเป้าหมายใดตรวจได้เฉพาะ cross-build พร้อมผลติดตั้งและ rollback บน Ubuntu

## ผลตรวจวันที่ 12 ธันวาคม 2026

- ใช้ Go 1.27.5 บน Windows amd64 สร้างแพ็กเกจ `dev` สองรอบจาก source ชุดเดียวกัน ได้ SHA-256 ตรงกันทั้ง 6 ไฟล์ ตรวจชื่อไฟล์ที่อนุญาต README, LICENSE, ตัวอย่าง config ว่าง และสิทธิ์ไฟล์ใน tar.gz ด้วย `scripts/verify_release.py`
- รัน Windows amd64 ที่แตกจาก ZIP จริงด้วย `-version` และ `-check` ส่วน Windows arm64, Linux amd64/arm64 และ macOS amd64/arm64 ตรวจจากโครงสร้าง PE, ELF และ Mach-O โดย cross-build
- ผ่าน Go tests, vet, race detector, featuregen, actionlint และการจำลอง install, update, lock, rollback บน Git Bash ในสำเนาชั่วคราวตรวจพบ catalog เก่าและ test ที่ตั้งใจให้ล้มเหลว คำสั่ง release ปฏิเสธ catalog เก่า
- รอรัน workflow บน GitHub จาก checkout ใหม่ ใน Ubuntu VM จะตรวจ binary จริงแบบออฟไลน์ แล้วให้ systemd ควบคุมโปรแกรมจำลองการตอบ READY เพื่อทดสอบสคริปต์โดยไม่ใช้ Discord Token จริง งาน draft ต้องรอ verify ผ่าน
- เจ้าของ repo เลือก MIT และอนุมัติการเผยแพร่ด้วยตนเองผ่านหน้า Draft Release ยังไม่ได้สร้าง tag หรือเผยแพร่ ตัว workflow ไม่มีขั้น Publish อัตโนมัติ การจำกัดสิทธิ์ผู้กด Publish ขึ้นกับสิทธิ์บน GitHub

## การอัปเดตในตัว

คงการอัปเดตด้วยมือและ `scripts/update.sh` ในรุ่นนี้ SHA-256 ใช้ตรวจไฟล์เสียหาย แต่ผู้ที่แก้ทั้งไฟล์และ checksum จากแหล่งเดียวกันได้ยังเปลี่ยนผลตรวจได้ ก่อนเพิ่ม auto-update ควรกำหนดวิธีตรวจลายเซ็นจากคีย์ที่เชื่อถือได้ ทดสอบการย้อนรุ่นหลังเปลี่ยน schema และแยกขั้นดาวน์โหลดออกจากขั้นแทนที่ไฟล์ที่กำลังทำงาน
