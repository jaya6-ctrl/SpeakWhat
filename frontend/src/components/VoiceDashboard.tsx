import { useEffect, useState } from 'react'
import type { Room } from 'livekit-client'
import { VoiceStatsSampler, type StatsRow, type VoiceMetrics } from '../lib/voiceStats'

export default function VoiceDashboard({ room, connected }: { room: Room | null; connected: boolean }) {
  const [metrics, setMetrics] = useState<VoiceMetrics | null>(null)
  const [quality, setQuality] = useState('unknown')
  useEffect(() => {
    setMetrics(null)
    if (!room || !connected) return
    let disposed = false
    let timer: ReturnType<typeof setTimeout>
    const sampler = new VoiceStatsSampler()
    const sample = async () => {
      try {
        const publications = [
          ...room.localParticipant.audioTrackPublications.values(),
          ...[...room.remoteParticipants.values()].flatMap((p) => [...p.audioTrackPublications.values()]),
        ]
        const reports = await Promise.all(publications.map(async (pub) => {
          const report = await pub.track?.getRTCStatsReport().catch(() => undefined)
          const rows: StatsRow[] = []
          report?.forEach((row) => rows.push(row as StatsRow))
          return { key: pub.trackSid, rows }
        }))
        if (!disposed) { setMetrics(sampler.sample(reports)); setQuality(room.localParticipant.connectionQuality) }
      } catch {
        if (!disposed) { setMetrics(null); setQuality('unknown') }
      } finally {
        if (!disposed) timer = setTimeout(sample, document.hidden ? 15000 : 3000)
      }
    }
    void sample()
    return () => { disposed = true; clearTimeout(timer) }
  }, [room, connected])
  const value = (n: number | null | undefined, unit: string) => n == null ? '—' : `${Math.round(n)} ${unit}`
  const poor = connected && (quality === 'poor' || (metrics?.loss ?? 0) > 5 || (metrics?.rtt ?? 0) > 300)
  const label = !connected ? '尚未连接' : poor ? '网络波动' : quality === 'unknown' ? '检测中' : '连接正常'
  return <section className="connection-panel" aria-label="个人连接状态">
    <div className="connection-heading"><span className={`status-dot ${!connected ? '' : poor ? 'warning' : 'online'}`} />{label}<span className="muted">仅当前设备</span></div>
    <dl className="metrics">
      <div title="当前媒体连接到语音服务器的往返时间，不是端到端语音延迟"><dt>往返延迟</dt><dd>{value(metrics?.rtt, 'ms')}</dd></div>
      <div title="接收音频的最大抖动"><dt>抖动</dt><dd>{value(metrics?.jitter, 'ms')}</dd></div>
      <div title="最近采样区间的接收音频丢包率"><dt>接收丢包</dt><dd>{metrics?.loss == null ? '—' : `${metrics.loss.toFixed(1)}%`}</dd></div>
      <div title="音频 RTP 流量，不含协议开销"><dt>上行 / 下行</dt><dd>{value(metrics?.upload, '')} / {value(metrics?.download, 'kbps')}</dd></div>
      <div title="本次连接采样到的音频收发总量，不含网页与信令"><dt>本次音频流量</dt><dd>{metrics ? `${(metrics.totalBytes / 1024 / 1024).toFixed(2)} MB` : '—'}</dd></div>
    </dl>
    {poor && <p className="connection-note">网络有波动，可尝试更稳定的 Wi-Fi 或移动网络。</p>}
    <p className="metrics-footnote">每 3 秒更新 · 无音轨或浏览器未提供的指标显示 —</p>
  </section>
}
