export type Status = 'DRAFT' | 'APPROVED' | 'SENT'

export interface Payout {
  id: string
  vendor_code: string
  week: string
  shipment_count: number
  gross: number
  tds: number
  net: number
  status: Status
}

export interface UploadResult {
  total_rows: number
  inserted: number
  duplicates: number
  errors: { row: number; reason: string }[]
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  const body = await res.json().catch(() => null)
  if (!res.ok) throw new Error(body?.error ?? `Request failed (${res.status})`)
  return body as T
}

export const api = {
  upload(file: File) {
    const form = new FormData()
    form.append('file', file)
    return request<UploadResult>('/shipments/upload', { method: 'POST', body: form })
  },
  calculate(week: string) {
    return request<Payout[]>(`/payouts/calculate?week=${encodeURIComponent(week)}`, { method: 'POST' })
  },
  list(week: string, limit: number, offset: number) {
    return request<Payout[]>(`/payouts?week=${encodeURIComponent(week)}&limit=${limit}&offset=${offset}`)
  },
  transition(id: string, action: 'approve' | 'send') {
    return request<Payout>(`/payouts/${id}/${action}`, { method: 'POST' })
  },
}
