import { useEffect, useRef, useState, type FormEvent } from 'react'
import { addNote, getRun, listNotes, searchRuns, type Note, type TestRun } from './api'
import { DISPLAY_TZ_LABEL, formatThaiDateTime } from './format'

type SearchState =
  | { kind: 'idle' }
  | { kind: 'loading'; serial: string }
  | { kind: 'error'; serial: string }
  | { kind: 'notfound'; serial: string }
  | { kind: 'found'; serial: string; runs: TestRun[] }

export default function App() {
  const [query, setQuery] = useState('')
  const [search, setSearch] = useState<SearchState>({ kind: 'idle' })
  const [selectedId, setSelectedId] = useState<number | null>(null)
  const abortRef = useRef<AbortController | null>(null)

  async function runSearch(serial: string) {
    abortRef.current?.abort()
    const ctrl = new AbortController()
    abortRef.current = ctrl
    setSelectedId(null)
    setSearch({ kind: 'loading', serial })
    try {
      const res = await searchRuns(serial, ctrl.signal)
      setSearch(res.runs.length ? { kind: 'found', serial, runs: res.runs } : { kind: 'notfound', serial })
    } catch (e) {
      if ((e as Error).name !== 'AbortError') setSearch({ kind: 'error', serial })
    }
  }

  function onSubmit(e: FormEvent) {
    e.preventDefault()
    const serial = query.trim()
    if (serial) runSearch(serial)
  }

  function updateRun(run: TestRun) {
    setSearch((s) => (s.kind === 'found' ? { ...s, runs: s.runs.map((r) => (r.id === run.id ? run : r)) } : s))
  }

  const runs = search.kind === 'found' ? search.runs : []
  const selected = runs.find((r) => r.id === selectedId) ?? null

  return (
    <div className="page">
      <header className="topbar">
        <div className="brand">
          <div>
            <h1>ตรวจผลทดสอบชิ้นงาน</h1>
          </div>
        </div>
        <form className="search" onSubmit={onSubmit} role="search">
          <label htmlFor="serial" className="sr-only">
            Serial Number
          </label>
          <input
            id="serial"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Serial Number เช่น CT-2048"
            autoComplete="off"
            spellCheck={false}
            autoFocus
          />
          <button type="submit" disabled={!query.trim() || search.kind === 'loading'}>
            ค้นหา
          </button>
        </form>
      </header>

      <main>
        <SearchStatus state={search} onRetry={() => search.kind !== 'idle' && runSearch(search.serial)} />

        {search.kind === 'found' && (
          <div className="layout">
            <section className="card runs">
              <div className="card-head">
                <h2>
                  {search.serial} <span className="muted">· ทดสอบ {runs.length} ครั้ง</span>
                </h2>
                <span className="tz">แสดงเป็น{DISPLAY_TZ_LABEL} · ล่าสุดอยู่บน</span>
              </div>
              <RunsTable runs={runs} selectedId={selectedId} onSelect={setSelectedId} />
            </section>

            <section className="card detail">
              {selected ? (
                <RunDetail key={selected.id} run={selected} onRunChanged={updateRun} />
              ) : (
                <div className="placeholder">เลือกรอบทดสอบทางซ้ายเพื่อดูคลิปและบันทึกของ QA</div>
              )}
            </section>
          </div>
        )}
      </main>
    </div>
  )
}

function SearchStatus({ state, onRetry }: { state: SearchState; onRetry: () => void }) {
  switch (state.kind) {
    case 'idle':
      return <div className="notice">พิมพ์ Serial Number ให้ตรงทุกตัวอักษร แล้วกดค้นหา</div>
    case 'loading':
      return <div className="notice">กำลังค้นหา {state.serial}…</div>
    case 'notfound':
      return (
        <div className="notice warn" role="status">
          <strong>ไม่พบชิ้นงาน</strong> {state.serial}
          <span className="muted"> · ตรวจตัวพิมพ์เล็ก-ใหญ่และขีดกลางอีกครั้ง</span>
        </div>
      )
    case 'error':
      return (
        <div className="notice error" role="alert">
          <strong>โหลดข้อมูลไม่สำเร็จ</strong> <span className="muted">เชื่อมต่อเซิร์ฟเวอร์ไม่ได้หรือเซิร์ฟเวอร์ขัดข้อง</span>
          <button className="link" onClick={onRetry}>
            ลองใหม่
          </button>
        </div>
      )
    default:
      return null
  }
}

function RunsTable({
  runs,
  selectedId,
  onSelect,
}: {
  runs: TestRun[]
  selectedId: number | null
  onSelect: (id: number) => void
}) {
  return (
    <table>
      <thead>
        <tr>
          <th>เวลาทดสอบ (เวลาไทย)</th>
          <th>สถานี</th>
          <th>รอบ</th>
          <th>ผลจากเครื่อง</th>
          <th>คลิปของรอบนี้</th>
        </tr>
      </thead>
      <tbody>
        {runs.map((r) => (
          <tr
            key={r.id}
            className={r.id === selectedId ? 'selected' : undefined}
            onClick={() => onSelect(r.id)}
            onKeyDown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onSelect(r.id))}
            tabIndex={0}
            aria-selected={r.id === selectedId}
          >
            <td className="nowrap">{formatThaiDateTime(r.tested_at)}</td>
            <td className="mono">{r.station_id}</td>
            <td className="mono">{r.event_id}</td>
            <td>
              <ResultBadge result={r.result} />
            </td>
            <td>
              <ClipCell run={r} />
              {r.note_count > 0 && <span className="pill">บันทึก {r.note_count}</span>}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function ClipCell({ run }: { run: TestRun }) {
  if (run.clip_status === 'none') return <span className="muted">ไม่มีคลิป</span>
  if (run.clip_status === 'pending') return <span className="muted">{run.clip_file} (รอไฟล์)</span>
  return <span className="mono">{run.clip_file}</span>
}

function ResultBadge({ result }: { result: TestRun['result'] }) {
  return <span className={`badge ${result === 'PASS' ? 'pass' : 'fail'}`}>{result}</span>
}

function RunDetail({ run, onRunChanged }: { run: TestRun; onRunChanged: (r: TestRun) => void }) {
  return (
    <>
      <div className="card-head">
        <h2>
          <span className="mono">{run.station_id}</span> · รอบ <span className="mono">{run.event_id}</span>
        </h2>
        <ResultBadge result={run.result} />
      </div>

      <ClipPlayer run={run} onRunChanged={onRunChanged} />

      <dl className="facts">
        <dt>Serial Number</dt>
        <dd className="mono">{run.serial_number}</dd>
        <dt>เวลาทดสอบ</dt>
        <dd>
          {formatThaiDateTime(run.tested_at, true)} <span className="muted">· {DISPLAY_TZ_LABEL}</span>
          <div className="muted small mono">สถานีส่งมา: {run.tested_at}</div>
        </dd>
        <dt>ผลจากเครื่อง</dt>
        <dd>
          {run.result} <span className="muted">· ค่าจากเครื่องทดสอบ แก้ไขผ่านหน้านี้ไม่ได้</span>
        </dd>
        <dt>ไฟล์คลิป</dt>
        <dd className="mono">{run.clip_file ?? '—'}</dd>
        <dt>รหัสอ้างอิงรอบ</dt>
        <dd className="mono">#{run.id}</dd>
      </dl>

      <NotesPanel run={run} onRunChanged={onRunChanged} />
    </>
  )
}

function ClipPlayer({ run, onRunChanged }: { run: TestRun; onRunChanged: (r: TestRun) => void }) {
  const [failed, setFailed] = useState(false)
  const [checking, setChecking] = useState(false)

  if (run.clip_status === 'none') {
    return <div className="player-msg">รอบนี้ไม่มีคลิป</div>
  }

  if (run.clip_status === 'pending') {
    const recheck = async () => {
      setChecking(true)
      try {
        onRunChanged(await getRun(run.id))
      } catch {

      } finally {
        setChecking(false)
      }
    }
    return (
      <div className="player-msg">
        <strong>ยังไม่ได้รับไฟล์คลิป</strong>
        <span>
          สถานีแจ้งว่ารอบนี้มีคลิป <span className="mono">{run.clip_file}</span> แต่ไฟล์ยังมาไม่ถึง
          ผลจากเครื่องด้านล่างบันทึกแล้ว
        </span>
        <button className="link" onClick={recheck} disabled={checking}>
          {checking ? 'กำลังตรวจ…' : 'ตรวจอีกครั้ง'}
        </button>
      </div>
    )
  }

  return (
    <div className="player">
      {failed ? (
        <div className="player-msg error" role="alert">
          <strong>เล่นคลิปไม่ได้</strong>
          <span>
            ไฟล์ <span className="mono">{run.clip_file}</span> เปิดไม่ได้หรืออาจเสียหาย รายละเอียดของรอบยังใช้ได้ตามปกติ
          </span>
        </div>
      ) : (
        <video
          src={run.clip_url!}
          controls
          preload="metadata"
          playsInline
          onError={() => setFailed(true)}
          aria-label={`คลิปของ ${run.station_id} รอบ ${run.event_id}`}
        />
      )}
      <div className="caption">
        คลิปของ <span className="mono">{run.station_id}</span> รอบ <span className="mono">{run.event_id}</span> ·{' '}
        <span className="mono">{run.clip_file}</span>
      </div>
    </div>
  )
}

const AUTHOR_KEY = 'qa.author'
function loadAuthor() {
  try {
    return localStorage.getItem(AUTHOR_KEY) ?? ''
  } catch {
    return ''
  }
}

function NotesPanel({ run, onRunChanged }: { run: TestRun; onRunChanged: (r: TestRun) => void }) {
  const [notes, setNotes] = useState<Note[] | null>(null)
  const [loadError, setLoadError] = useState(false)
  const [author, setAuthor] = useState(loadAuthor)
  const [body, setBody] = useState('')
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)

  useEffect(() => {
    const ctrl = new AbortController()
    listNotes(run.id, ctrl.signal)
      .then((r) => setNotes(r.notes))
      .catch((e) => (e as Error).name !== 'AbortError' && setLoadError(true))
    return () => ctrl.abort()
  }, [run.id])

  async function onSave(e: FormEvent) {
    e.preventDefault()
    if (!author.trim() || !body.trim()) return
    setSaving(true)
    setSaveError(null)
    try {
      const note = await addNote(run.id, author.trim(), body.trim())
      setNotes((n) => [...(n ?? []), note])
      setBody('')
      try {
        localStorage.setItem(AUTHOR_KEY, author.trim())
      } catch {

      }
      onRunChanged({ ...run, note_count: run.note_count + 1 })
    } catch {
      setSaveError('บันทึกไม่สำเร็จ ข้อความยังอยู่ในช่อง ลองกดบันทึกอีกครั้ง')
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="notes">
      <h3>
        บันทึกของ QA <span className="muted">· เฉพาะ {run.station_id} รอบ {run.event_id}</span>
      </h3>

      {loadError ? (
        <div className="notice error small">โหลดข้อมูลไม่สำเร็จ (บันทึก)</div>
      ) : notes === null ? (
        <div className="muted small">กำลังโหลด…</div>
      ) : notes.length === 0 ? (
        <div className="muted small">ยังไม่มีบันทึกสำหรับรอบนี้</div>
      ) : (
        <ol className="note-list">
          {notes.map((n) => (
            <li key={n.id}>
              <div className="note-meta">
                <strong>{n.author}</strong> · {formatThaiDateTime(n.created_at, true)}
              </div>
              <div className="note-body">{n.body}</div>
            </li>
          ))}
        </ol>
      )}

      <form className="note-form" onSubmit={onSave}>
        <input
          value={author}
          onChange={(e) => setAuthor(e.target.value)}
          placeholder="ชื่อผู้ตรวจ"
          aria-label="ชื่อผู้ตรวจ"
          maxLength={100}
        />
        <textarea
          value={body}
          onChange={(e) => setBody(e.target.value)}
          placeholder="เช่น ตรวจคลิปแล้ว เครื่องแสดง FAIL"
          aria-label="ข้อความบันทึก"
          rows={3}
          maxLength={5000}
        />
        {saveError && <div className="notice error small">{saveError}</div>}
        <button type="submit" disabled={saving || !author.trim() || !body.trim()}>
          {saving ? 'กำลังบันทึก…' : `บันทึกให้รอบ ${run.event_id}`}
        </button>
      </form>
    </div>
  )
}
