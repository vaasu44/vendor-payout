import { useCallback, useEffect, useState } from 'react'
import { api, type Payout, type Status, type UploadResult } from './api'

const LIMIT = 10
const WEEK_RE = /^\d{4}-W\d{2}$/

const inr = (n: number) =>
  '₹' + n.toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })

const badge: Record<Status, string> = {
  DRAFT: 'bg-gray-100 text-gray-700',
  APPROVED: 'bg-blue-100 text-blue-700',
  SENT: 'bg-green-100 text-green-700',
}

type Message = { type: 'ok' | 'err'; text: string }

export default function App() {
  const [week, setWeek] = useState('2026-W47')
  const [page, setPage] = useState(0)
  const [payouts, setPayouts] = useState<Payout[]>([])
  const [file, setFile] = useState<File | null>(null)
  const [upload, setUpload] = useState<UploadResult | null>(null)
  const [busy, setBusy] = useState<string | null>(null)
  const [msg, setMsg] = useState<Message | null>(null)

  const weekValid = WEEK_RE.test(week)

  const load = useCallback(async () => {
    if (!weekValid) {
      setPayouts([])
      return
    }
    try {
      setPayouts(await api.list(week, LIMIT, page * LIMIT))
    } catch (e) {
      setMsg({ type: 'err', text: (e as Error).message })
    }
  }, [week, weekValid, page])

  useEffect(() => {
    load()
  }, [load])

  // runs an action, shows success/error, then refreshes the table
  async function run(key: string, fn: () => Promise<string>) {
    setBusy(key)
    setMsg(null)
    try {
      setMsg({ type: 'ok', text: await fn() })
    } catch (e) {
      setMsg({ type: 'err', text: (e as Error).message })
    } finally {
      setBusy(null)
      load()
    }
  }

  const onUpload = () => {
    if (!file) return setMsg({ type: 'err', text: 'Choose a CSV file first' })
    run('upload', async () => {
      const r = await api.upload(file)
      setUpload(r)
      return `Upload done: ${r.inserted} inserted, ${r.duplicates} duplicates, ${r.errors.length} rejected`
    })
  }

  const onCalculate = () => {
    if (!weekValid) return setMsg({ type: 'err', text: 'Week must look like 2026-W47' })
    run('calc', async () => {
      const r = await api.calculate(week)
      setPage(0)
      return `Calculated ${r.length} payout(s) for ${week}`
    })
  }

  const onTransition = (p: Payout, action: 'approve' | 'send') =>
    run(p.id + action, async () => {
      const r = await api.transition(p.id, action)
      return `${r.vendor_code} is now ${r.status}`
    })

  return (
    <div className="min-h-screen bg-gray-50 text-gray-900">
      <div className="mx-auto max-w-5xl space-y-6 p-6">
        <h1 className="text-2xl font-bold">Vendor Payouts</h1>

        {msg && (
          <div
            className={`rounded border p-3 text-sm ${
              msg.type === 'ok'
                ? 'border-green-300 bg-green-50 text-green-800'
                : 'border-red-300 bg-red-50 text-red-800'
            }`}
          >
            {msg.text}
          </div>
        )}

        {/* 1. Upload */}
        <section className="rounded-lg bg-white p-5 shadow">
          <h2 className="mb-3 font-semibold">1. Upload shipments (CSV)</h2>
          <div className="flex flex-wrap items-center gap-3">
            <input
              type="file"
              accept=".csv"
              onChange={(e) => setFile(e.target.files?.[0] ?? null)}
              className="text-sm"
            />
            <button
              onClick={onUpload}
              disabled={busy === 'upload'}
              className="rounded bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-700 disabled:opacity-50"
            >
              {busy === 'upload' ? 'Uploading…' : 'Upload'}
            </button>
          </div>

          {upload && (
            <div className="mt-4 text-sm">
              <div className="flex gap-6">
                <span>Total rows: <b>{upload.total_rows}</b></span>
                <span>Inserted: <b>{upload.inserted}</b></span>
                <span>Duplicates: <b>{upload.duplicates}</b></span>
                <span>Rejected: <b>{upload.errors.length}</b></span>
              </div>
              {upload.errors.length > 0 && (
                <table className="mt-3 w-full max-w-md border text-left">
                  <thead className="bg-gray-100">
                    <tr><th className="p-2">Row</th><th className="p-2">Reason</th></tr>
                  </thead>
                  <tbody>
                    {upload.errors.map((er) => (
                      <tr key={er.row} className="border-t">
                        <td className="p-2">{er.row}</td>
                        <td className="p-2 text-red-700">{er.reason}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </div>
          )}
        </section>

        {/* 2. Calculate + list */}
        <section className="rounded-lg bg-white p-5 shadow">
          <h2 className="mb-3 font-semibold">2. Weekly payouts</h2>
          <div className="flex flex-wrap items-center gap-3">
            <input
              value={week}
              onChange={(e) => {
                setWeek(e.target.value.trim())
                setPage(0)
              }}
              placeholder="2026-W47"
              className={`rounded border px-3 py-2 text-sm ${weekValid ? '' : 'border-red-400'}`}
            />
            <button
              onClick={onCalculate}
              disabled={busy === 'calc'}
              className="rounded bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-700 disabled:opacity-50"
            >
              {busy === 'calc' ? 'Calculating…' : 'Calculate payouts'}
            </button>
          </div>

          <div className="mt-4 overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="bg-gray-100">
                <tr>
                  <th className="p-2">Vendor</th>
                  <th className="p-2">Week</th>
                  <th className="p-2 text-right">Shipments</th>
                  <th className="p-2 text-right">Gross</th>
                  <th className="p-2 text-right">TDS</th>
                  <th className="p-2 text-right">Net</th>
                  <th className="p-2">Status</th>
                  <th className="p-2">Actions</th>
                </tr>
              </thead>
              <tbody>
                {payouts.length === 0 && (
                  <tr>
                    <td colSpan={8} className="p-4 text-center text-gray-500">
                      No payouts for this week. Upload shipments and click Calculate.
                    </td>
                  </tr>
                )}
                {payouts.map((p) => (
                  <tr key={p.id} className="border-t">
                    <td className="p-2 font-medium">{p.vendor_code}</td>
                    <td className="p-2">{p.week}</td>
                    <td className="p-2 text-right">{p.shipment_count}</td>
                    <td className="p-2 text-right">{inr(p.gross)}</td>
                    <td className="p-2 text-right">{inr(p.tds)}</td>
                    <td className="p-2 text-right font-semibold">{inr(p.net)}</td>
                    <td className="p-2">
                      <span className={`rounded px-2 py-1 text-xs font-medium ${badge[p.status]}`}>
                        {p.status}
                      </span>
                    </td>
                    <td className="space-x-2 p-2">
                      <button
                        onClick={() => onTransition(p, 'approve')}
                        disabled={p.status !== 'DRAFT' || busy !== null}
                        className="rounded bg-blue-600 px-3 py-1 text-xs text-white disabled:opacity-40"
                      >
                        Approve
                      </button>
                      <button
                        onClick={() => onTransition(p, 'send')}
                        disabled={p.status !== 'APPROVED' || busy !== null}
                        className="rounded bg-green-600 px-3 py-1 text-xs text-white disabled:opacity-40"
                      >
                        Send
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <div className="mt-4 flex items-center justify-between text-sm">
            <button
              onClick={() => setPage((p) => Math.max(0, p - 1))}
              disabled={page === 0}
              className="rounded border px-3 py-1 disabled:opacity-40"
            >
              ← Prev
            </button>
            <span>Page {page + 1}</span>
            <button
              onClick={() => setPage((p) => p + 1)}
              disabled={payouts.length < LIMIT}
              className="rounded border px-3 py-1 disabled:opacity-40"
            >
              Next →
            </button>
          </div>
        </section>
      </div>
    </div>
  )
}
