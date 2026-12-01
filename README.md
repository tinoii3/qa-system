# QA System: ค้นผลทดสอบตาม Serial Number

---

## 1. run project

```bash
docker compose up -d db

cd backend
go run ./cmd/seed ../fixtures/seed.json
go run ./cmd/server
```

**หน้าเว็บอยู่ที่ http://localhost:8080**

## 2. ตัวอย่างเรียก API

```bash
curl -i -X POST http://localhost:8080/api/test-runs \
  -H 'Content-Type: application/json' --data-binary @fixtures/retry.json

curl -i -X POST http://localhost:8080/api/test-runs \
  -H 'Content-Type: application/json' --data-binary @fixtures/conflict.json

curl -i -X POST http://localhost:8080/api/test-runs -H 'Content-Type: application/json' \
  -d '{"station_id":"","event_id":"017","serial_number":"CT-1","tested_at":"2026-11-20T09:12:00","result":"OK"}'

./scripts/concurrent.sh

curl 'http://localhost:8080/api/test-runs?serial_number=CT-2048'
curl 'http://localhost:8080/api/test-runs?serial_number=CT-2050'
```

## 3. run test

```bash
docker compose up -d db
cd backend && go test ./...
cd web && npm install && npm test
```

## 4. ออกแบบ Database โดยการใช้ unique constraint เพื่อแก้ไขปัญหาคำขอซ้ำกัน เพราะว่าจะมีโอกาสเกิดสองคำขอเช้ามาแล้วเกิดการ INSERT ทั้งคู่

## 5. การใช้ AI
**ส่วนที่ AI ช่วย**
- ให้ช่วยออกความเห็นว่าผมทำแบบนี้ๆ ดีไหม หรือควรจะทำอะไรเพิ่มดี
- ออกแบบร่างตัว UI เพราะผมไม่ค่อยถนัด design
- คลิป MP4
- ช่วยสร้าง Test
- เขียน README

**สิ่งที่ผมทำและตรวจเอง**
- เขียนโค้ด เขียน API, schema, docker
- เจอเทสบางเทสที่ AI ทำเป็น manual test บังคับให้มันผ่านเอง ก็ต้องดูดีๆและเข้าไปแก้ไข