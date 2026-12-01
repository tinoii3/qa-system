export type ClipStatus = 'none' | 'available' | 'pending'

export interface TestRun {
  id: number
  station_id: string
  event_id: string
  serial_number: string
  tested_at: string
  tested_at_utc: string
  result: 'PASS' | 'FAIL'
  clip_file: string | null
  clip_url: string | null
  clip_status: ClipStatus
  received_at: string
  note_count: number
}

export interface Note {
  id: number
  test_run_id: number
  author: string
  body: string
  created_at: string
}

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      ...init,
      headers: { 'Content-Type': 'application/json', ...init?.headers },
    })
  } catch (e) {
    if ((e as Error).name === 'AbortError') throw e
    throw new ApiError(0, 'network error')
  }
  const body = await res.json().catch(() => null)
  if (!res.ok) throw new ApiError(res.status, body?.message ?? `HTTP ${res.status}`)
  return body as T
}

export function searchRuns(serial: string, signal?: AbortSignal) {
  return request<{ serial_number: string; found: boolean; runs: TestRun[] }>(
    `/api/test-runs?serial_number=${encodeURIComponent(serial)}`,
    { signal },
  )
}

export function getRun(id: number) {
  return request<TestRun>(`/api/test-runs/${id}`)
}

export function listNotes(runId: number, signal?: AbortSignal) {
  return request<{ notes: Note[] }>(`/api/test-runs/${runId}/notes`, { signal })
}

export function addNote(runId: number, author: string, body: string) {
  return request<Note>(`/api/test-runs/${runId}/notes`, {
    method: 'POST',
    body: JSON.stringify({ author, body }),
  })
}
