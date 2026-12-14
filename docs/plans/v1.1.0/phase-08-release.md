# v1.1.0 Phase 8 — ตรวจรับก่อนออก v1.1.0

สถานะ ตรวจในเครื่องแล้ว ติดตามผล Ubuntu และ Draft ใน GitHub Actions · [ก่อนหน้า](phase-07-docs.md)

## เป้าหมาย

รวมผล Phase 1–7 และหลักฐานก่อนให้เจ้าของอนุมัติ

## งาน

- รัน go test -count=1 ./..., go vet ./..., go run ./cmd/featuregen -check และทดสอบ deploy กับ systemd ใน Ubuntu CI
- สร้างข้อมูลด้วยรุ่น v1.0.0 แล้วอัปเกรด ตรวจ Ticket เปิดและปิดด้วยปุ่มเก่า Party เข้าร่วมและออก Voice สะสมเวลาต่อ ทดสอบข้าม guild และย้อนรุ่น

## เกณฑ์ตรวจรับ

- [x] ตรวจแพ็กเกจทั้งหกด้วย scripts/verify_release.py แยกผลจำลองออกจากผลบน Discord และระบบจริง บันทึกข้อจำกัดที่ยังเหลือ
- [ ] ระงับ release เมื่อข้อมูลสูญหาย สิทธิ์รั่ว หรือ rollback ไม่ผ่าน จัดทำ Draft พร้อมวิธีอัปเกรดและกู้คืนเมื่อได้รับอนุญาต ให้เจ้าของ repo อนุมัติก่อน Publish

## หลักฐานและวิธีตรวจซ้ำ

- `go test -count=1 ./...` ทดสอบปุ่ม Ticket จากฐานเก่า ยืนยันส่ง HTML ไปห้อง log ก่อนลบห้อง ตรวจ Party ข้ามเซิร์ฟ และ Voice ออกซ้ำแล้วไม่บวกเวลาเพิ่ม โดยจำลอง Discord
- `python scripts/verify_release.py bin/releases/v1.1.0` ตรวจทั้งหกแพ็กเกจ ทดสอบรันเฉพาะ CPU และระบบของเครื่องที่ตรวจ
- `python scripts/verify_upgrade.py bin/releases/v1.1.0/discord-bot-windows-amd64.exe` ใช้ประวัติ Git ของ tag v1.0.0 ที่ commit 2b8527e สร้างฐานด้วยโค้ดเก่า ทดสอบเปลี่ยนโปรแกรมด้วยกลไก snapshot ของรุ่นใหม่ แก้ config และ DB แล้วเรียก rollback ตรวจ SHA-256 ทั้งสามไฟล์และเปิดโปรแกรมเก่าอีกครั้ง ผ่านบน Windows amd64
- CI ทำซ้ำบน Linux amd64 และรัน race detector กับ systemd จริงใน VM โดยใช้โปรแกรมจำลอง Discord ในการทดสอบ service ตรวจผลขั้น verify ของ commit ที่ตรงกันก่อนสร้าง Draft
- [ ] ก่อน Publish ให้ทดสอบ Discord จริงด้วยเซิร์ฟทดสอบ ตรวจปุ่มเดิม การซ่อมปลายทาง สิทธิ์ข้ามเซิร์ฟ และให้ผู้ใช้ใหม่ทดลองคู่มือ เก็บข้อมูลสำรองแยกจากเครื่องทดสอบ
