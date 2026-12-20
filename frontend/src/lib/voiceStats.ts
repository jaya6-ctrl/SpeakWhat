export interface VoiceMetrics {
  rtt: number | null
  jitter: number | null
  loss: number | null
  upload: number | null
  download: number | null
  totalBytes: number
}

type Counter = { timestamp: number; bytes: number; packets: number; lost: number }
export type StatsRow = { id: string; type: string; timestamp: number; [key: string]: unknown }
const numeric = (value: unknown): number | null => typeof value === 'number' && Number.isFinite(value) ? value : null

// Only audio RTP bytes are counted, not duplicated ICE transport totals.
// RTT is a media round trip to the server, never presented as mouth-to-ear delay.
export class VoiceStatsSampler {
  private previous = new Map<string, Counter>()
  private totalBytes = 0

  sample(reports: { key: string; rows: StatsRow[] }[]): VoiceMetrics {
    const next = new Map<string, Counter>()
    const rtts: number[] = [], jitters: number[] = []
    let upload = 0, download = 0, lost = 0, received = 0
    let hasUpload = false, hasDownload = false, hasLoss = false
    for (const { key, rows } of reports) {
      for (const row of rows) {
        const rtt = numeric(row.type === 'remote-inbound-rtp' ? row.roundTripTime :
          row.type === 'candidate-pair' && row.state === 'succeeded' && row.nominated ? row.currentRoundTripTime : undefined)
        if (rtt !== null && rtt >= 0) rtts.push(rtt * 1000)
        if (!['inbound-rtp', 'outbound-rtp'].includes(row.type) || (row.kind ?? row.mediaType) !== 'audio') continue
        const id = `${key}:${row.id}`
        if (next.has(id)) continue
        const incoming = row.type === 'inbound-rtp'
        const bytes = numeric(incoming ? row.bytesReceived : row.bytesSent)
        if (bytes === null) continue
        const counter = { timestamp: row.timestamp, bytes, packets: numeric(row.packetsReceived) ?? 0, lost: numeric(row.packetsLost) ?? 0 }
        next.set(id, counter)
        const prev = this.previous.get(id)
        const jitter = numeric(row.jitter)
        if (incoming && jitter !== null) jitters.push(jitter * 1000)
        if (!prev || counter.bytes < prev.bytes) { this.totalBytes += Math.max(0, bytes); continue }
        const deltaBytes = counter.bytes - prev.bytes
        this.totalBytes += deltaBytes
        const elapsed = counter.timestamp - prev.timestamp
        if (elapsed <= 0) continue
        const kbps = deltaBytes * 8 / elapsed
        if (incoming) {
          download += kbps; hasDownload = true
          if (numeric(row.packetsLost) !== null && numeric(row.packetsReceived) !== null && counter.packets >= prev.packets) {
            lost += Math.max(0, counter.lost - prev.lost)
            received += counter.packets - prev.packets
            hasLoss = true
          }
        } else { upload += kbps; hasUpload = true }
      }
    }
    this.previous = next
    return {
      rtt: rtts.length ? Math.max(...rtts) : null,
      jitter: jitters.length ? Math.max(...jitters) : null,
      loss: hasLoss && received + lost > 0 ? lost * 100 / (received + lost) : null,
      upload: hasUpload ? upload : null, download: hasDownload ? download : null,
      totalBytes: this.totalBytes,
    }
  }
}
