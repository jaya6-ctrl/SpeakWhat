import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { AudioPresets, Room as LiveKitRoom, RoomEvent, Track } from 'livekit-client'
import { useAuth } from '../auth/AuthContext'
import { useRoomSocket } from '../hooks/useRoomSocket'
import VoiceDashboard from '../components/VoiceDashboard'
import ThemeSelect from '../components/ThemeSelect'
import type { PresenceUser } from '../types'
import { useRoomSession } from '../room/RoomSession'

const LIVEKIT_URL = import.meta.env.VITE_LIVEKIT_URL ?? 'ws://localhost:7880'
type VoiceStatus = 'idle' | 'connecting' | 'connected' | 'error'
const voiceLabels = { idle: '语音未连接', connecting: '正在连接语音', connected: '语音已连接', error: '语音连接失败' }

export default function Room({ compact = false }: { compact?: boolean }) {
  const navigate = useNavigate()
  const { user } = useAuth()
  const session = useRoomSession()
  const join = session.join
  const { messages, online, onlineUsers, hostId, kickReason, connected, operationError, roomName, send, sendChat } = useRoomSocket(join?.room_token ?? null)
  const [draft, setDraft] = useState('')
  const [voiceStatus, setVoiceStatus] = useState<VoiceStatus>('idle')
  const [micOn, setMicOn] = useState(false)
  const [canPublish, setCanPublish] = useState(false)
  const [voiceError, setVoiceError] = useState('')
  const [audioBlocked, setAudioBlocked] = useState(false)
  const [micBusy, setMicBusy] = useState(false)
  const [voiceAttempt, setVoiceAttempt] = useState(0)
  const [mediaRoom, setMediaRoom] = useState<LiveKitRoom | null>(null)
  const [pending, setPending] = useState('')
  const [speakers, setSpeakers] = useState<string[]>([])
  const lkRef = useRef<LiveKitRoom | null>(null)
  const micLock = useRef(false)
  const audioRef = useRef<HTMLDivElement | null>(null)
  const listRef = useRef<HTMLDivElement | null>(null)
  const stickToBottom = useRef(true)
  const self = onlineUsers.find((p) => p.user_id === user?.id)
  const currentHostId = hostId ?? join?.room.host_user_id
  const isHost = !!user && user.id === currentHostId
  const voiceMuted = !!self?.voice_muted

  useEffect(() => {
    if (roomName && join && roomName !== join.room.name) session.enter({ ...join, room: { ...join.room, name: roomName } })
  }, [roomName, join, session])

  useEffect(() => {
    if (!join?.livekit_token || kickReason) {
      setVoiceStatus('idle'); setCanPublish(false); setMicOn(false); setAudioBlocked(false)
      return
    }
    let cancelled = false
    const room = new LiveKitRoom({
      audioCaptureDefaults: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 },
      publishDefaults: { audioPreset: AudioPresets.speech, dtx: true, red: true, forceStereo: false, stopMicTrackOnMute: true },
      disconnectOnPageLeave: true,
    })
    lkRef.current = room
    setMediaRoom(room)
    setVoiceStatus('connecting')
    setCanPublish(false)
    setMicOn(false)
    setVoiceError('')
    setAudioBlocked(false)
    setSpeakers([])
    const audioElements = new Set<HTMLMediaElement>()
    const syncMic = () => {
      if (cancelled) return
      setMicOn(room.localParticipant.isMicrophoneEnabled)
      setCanPublish(room.localParticipant.permissions?.canPublish === true)
    }
    room.on(RoomEvent.TrackSubscribed, (track) => {
      if (cancelled || track.kind !== Track.Kind.Audio) return
      const el = track.attach()
      audioElements.add(el)
      audioRef.current?.appendChild(el)
    })
    room.on(RoomEvent.TrackUnsubscribed, (track) => {
      track.detach().forEach((el) => { el.remove(); audioElements.delete(el) })
    })
    room.on(RoomEvent.AudioPlaybackStatusChanged, () => { if (!cancelled) setAudioBlocked(!room.canPlaybackAudio) })
    room.on(RoomEvent.Reconnecting, () => { if (!cancelled) { setVoiceStatus('connecting'); setCanPublish(false) } })
    room.on(RoomEvent.Reconnected, () => { if (!cancelled) { setVoiceStatus('connected'); syncMic() } })
    room.on(RoomEvent.Disconnected, () => { if (!cancelled) { setVoiceStatus('idle'); setMicOn(false); setCanPublish(false) } })
    room.on(RoomEvent.TrackMuted, syncMic)
    room.on(RoomEvent.TrackUnmuted, syncMic)
    room.on(RoomEvent.LocalTrackPublished, syncMic)
    room.on(RoomEvent.LocalTrackUnpublished, syncMic)
    room.on(RoomEvent.ParticipantPermissionsChanged, syncMic)
    room.on(RoomEvent.ActiveSpeakersChanged, (participants) => { if (!cancelled) setSpeakers(participants.map((p) => p.identity)) })
    void room.connect(LIVEKIT_URL, join.livekit_token).then(async () => {
      if (cancelled) { await room.disconnect(); return }
      setVoiceStatus('connected')
      syncMic()
      setAudioBlocked(!room.canPlaybackAudio)
    }).catch(() => {
      if (!cancelled) { setVoiceStatus('error'); setVoiceError('语音连接失败。你可以重试连接，文字聊天仍可使用。') }
      void room.disconnect()
    })
    return () => {
      cancelled = true
      room.localParticipant.audioTrackPublications.forEach((pub) => pub.track?.stop())
      room.removeAllListeners()
      void room.disconnect()
      audioElements.forEach((el) => el.remove())
      if (lkRef.current === room) lkRef.current = null
    }
  }, [join?.livekit_token, kickReason, voiceAttempt])

  useEffect(() => {
    if (connected && voiceStatus === 'connected') send('voice_ready', {})
  }, [connected, voiceStatus, voiceAttempt, send])
  useEffect(() => {
    if (!connected || voiceMuted) {
      const room = lkRef.current
      if (room?.localParticipant.isMicrophoneEnabled) {
        void room.localParticipant.setMicrophoneEnabled(false).catch(() => {
          room.localParticipant.audioTrackPublications.forEach((pub) => pub.track?.stop())
        })
      }
      setMicOn(false)
    }
  }, [connected, voiceMuted])
  useEffect(() => {
    if (stickToBottom.current) listRef.current?.scrollTo({ top: listRef.current.scrollHeight })
  }, [messages])
  useEffect(() => { setPending('') }, [onlineUsers, operationError, messages])
  useEffect(() => {
    if (!pending) return
    const timer = setTimeout(() => setPending(''), 5000)
    return () => clearTimeout(timer)
  }, [pending])

  const toggleMic = useCallback(async () => {
    const room = lkRef.current
    if (!room || micLock.current || !connected || voiceMuted || !room.localParticipant.permissions?.canPublish) return
    micLock.current = true
    setMicBusy(true)
    try {
      const next = !room.localParticipant.isMicrophoneEnabled
      if (next) void room.startAudio().catch(() => setAudioBlocked(true))
      await room.localParticipant.setMicrophoneEnabled(next)
      if (lkRef.current !== room) { room.localParticipant.audioTrackPublications.forEach((pub) => pub.track?.stop()); return }
      setMicOn(room.localParticipant.isMicrophoneEnabled)
      setVoiceError('')
    } catch { if (lkRef.current === room) setVoiceError('无法打开麦克风。请检查浏览器麦克风权限、设备占用，或重试语音连接。') }
    finally { micLock.current = false; setMicBusy(false) }
  }, [connected, voiceMuted])

  const moderate = (type: string, target: PresenceUser) => {
    if (pending) return
    if (type === 'kick' && !window.confirm(`将 ${target.nickname} 移出当前房间？`)) return
    if (type === 'transfer_host' && !window.confirm(`将房主转交给 ${target.nickname}？`)) return
    if (send(type, { user_id: target.user_id, muted: type === 'voice_mute' ? !target.voice_muted : !target.muted })) setPending(`${type}:${target.user_id}`)
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!draft.trim() || self?.muted || kickReason) return
    if (sendChat(draft.trim())) { stickToBottom.current = true; setDraft('') }
  }
  const leave = () => {
    lkRef.current?.localParticipant.audioTrackPublications.forEach((pub) => pub.track?.stop())
    void lkRef.current?.disconnect()
    sessionStorage.removeItem('join')
    session.leave()
    navigate('/', { replace: true })
  }

  if (!join) return <div className="page-loading">未找到房间信息。<button onClick={leave}>返回首页</button></div>
  return <><main className="room-shell gaming-room" hidden={compact}>
    <header className="room-header">
      <div className="room-title"><Link className="room-back" to="/">‹ 返回组队大厅</Link><h1>{roomName || join.room.name || '语音房间'}</h1><p>房间号 <strong className="room-number">{join.room.room_number}</strong><span className="room-count">{online} 人在线</span></p></div>
      <div className="header-actions"><ThemeSelect /><button className="button secondary" onClick={leave}>离开房间</button></div>
    </header>
    {kickReason && <div className="notice danger" role="alert">{kickReason}<button onClick={leave}>返回首页</button></div>}
    {operationError && <div className="notice danger" role="alert">{operationError}</div>}
    <div className="room-layout">
      <aside className="room-sidebar">
        <section className="panel voice-controls">
          <div className="section-heading"><h2>我的语音</h2><span className={`status-dot ${voiceStatus === 'connected' ? 'online' : ''}`} /></div>
          <p className="muted">{voiceLabels[voiceStatus]}</p>
          <button className={`button mic-button ${micOn ? 'mic-active' : 'primary'}`} disabled={voiceStatus !== 'connected' || !connected || !canPublish || voiceMuted || micBusy || !!kickReason} onClick={toggleMic}>
            <span className="mic-symbol" aria-hidden="true">{micOn ? '◉' : '○'}</span>{micBusy ? '正在切换…' : voiceMuted ? '房主已禁麦' : micOn ? '关闭麦克风' : '打开麦克风'}
          </button>
          <p className="control-hint">{voiceMuted ? '仅当前房间生效，解除后可自行开麦。' : micOn ? '麦克风已打开，房间成员可以听到你。' : '当前仅收听，点击按钮开始说话。'}</p>
          {audioBlocked && <button className="button secondary full" onClick={() => { void lkRef.current?.startAudio().catch(() => setVoiceError('播放失败，请再次点击启用声音。')) }}>启用声音播放</button>}
          {voiceError && <p className="error-text" role="alert">{voiceError}</p>}
          <button className="text-button" disabled={!!kickReason || voiceStatus === 'connecting'} onClick={() => setVoiceAttempt((n) => n + 1)}>重试语音连接</button>
          <div ref={audioRef} className="hidden" />
        </section>
        <details className="network-details"><summary>连接质量与流量 <span>查看详情</span></summary><VoiceDashboard room={mediaRoom} connected={voiceStatus === 'connected' && !kickReason} /></details>
        <section className="panel members-panel">
          <div className="section-heading"><div><h2>队友席位</h2><p className="muted squad-hint">说话时头像亮起，随时开麦加入。</p></div><span className="room-tag">{online} 人在房间</span></div>
          <ul className="member-list">{onlineUsers.map((p) => <li key={p.user_id} className={`member-row ${speakers.includes(p.user_id) ? 'member-speaking' : ''} ${p.role === 'host' ? 'member-host' : ''}`}>
            <div className={`avatar ${speakers.includes(p.user_id) ? 'speaking' : ''}`}>{p.nickname.slice(0, 1)}</div>
            <div className="member-info"><div className="member-name"><Link to={`/profile/${p.user_id}`}>{p.nickname}</Link>{p.user_id === user?.id && <span className="muted"> · 我</span>}</div><div className="member-tags">{p.role === 'host' && <span>房主</span>}{p.muted && <span>文字禁言</span>}{p.voice_muted ? <span>语音禁麦</span> : speakers.includes(p.user_id) && <span className="speaking-text">正在说话</span>}</div></div>
            {isHost && p.user_id !== user?.id && <details className="member-menu"><summary aria-label={`管理 ${p.nickname}`}>···</summary><div className="member-menu-items">
              <button disabled={!connected || !!pending} onClick={() => moderate('mute', p)}>{p.muted ? '解除文字禁言' : '文字禁言'}</button>
              <button disabled={!connected || !!pending} onClick={() => moderate('voice_mute', p)}>{p.voice_muted ? '解除语音禁麦' : '语音禁麦'}</button>
              <button disabled={!connected || !!pending} onClick={() => moderate('transfer_host', p)}>转交房主</button>
              <button disabled={!connected || !!pending} className="error-text" onClick={() => moderate('kick', p)}>移出房间</button>
            </div></details>}
          </li>)}</ul>
          {pending && <p className="control-hint" role="status">正在处理…</p>}
        </section>
      </aside>
      <section className="panel chat-panel">
        <div className="chat-heading"><h2>房间聊天</h2><span className="muted"><span className={`status-dot ${connected ? 'online' : ''}`} />{connected ? '已连接' : kickReason ? '已断开' : '连接中'}</span></div>
        <div ref={listRef} className="message-list" role="log" aria-label="聊天消息" aria-live="polite" onScroll={() => { const el = listRef.current; if (el) stickToBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80 }}>
          {messages.length === 0 && <div className="chat-empty"><span className="empty-mark" aria-hidden="true">“</span><p>聊点什么？</p><span className="muted">语音和文字，都在这里。</span></div>}
          {messages.map((m) => m.type === 'system' ? <p key={m.id} className="system-message">{m.content}</p> : <article key={m.id} className="chat-message"><div className="message-meta"><strong>{m.nickname}{m.user_id === user?.id && <span className="muted"> · 我</span>}</strong><time>{new Date(m.created_at).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })}</time></div><p>{m.content}</p></article>)}
        </div>
        {self?.muted && <p className="chat-mute-notice">你在当前房间被文字禁言，解除后可继续发送。</p>}
        <form onSubmit={submit} className="chat-composer"><input aria-label="聊天消息" placeholder={self?.muted ? '当前房间已禁言' : '输入消息…'} value={draft} onChange={(e) => setDraft(e.target.value)} maxLength={2000} disabled={!!self?.muted || !!kickReason} /><button className="button primary" disabled={!connected || !!self?.muted || !!kickReason || !draft.trim()}>发送</button></form>
      </section>
    </div>
  </main>{compact && <div className="call-dock" role="region" aria-label="当前语音房间"><button className="dock-room" onClick={() => navigate('/room')}><span className={`status-dot ${voiceStatus === 'connected' ? 'online' : ''}`} /><span>{roomName || join.room.name}<small>{kickReason || voiceLabels[voiceStatus]}</small></span></button><button className={`button ${micOn ? 'mic-active' : 'secondary'}`} onClick={toggleMic} disabled={!connected || voiceStatus !== 'connected' || !canPublish || voiceMuted || micBusy || !!kickReason}>{voiceMuted ? '已禁麦' : micOn ? '关麦' : '开麦'}</button>{audioBlocked && <button className="button secondary" onClick={() => { void lkRef.current?.startAudio().catch(() => setVoiceError('播放失败，请返回房间重试。')) }}>启用声音</button>}<button className="button secondary" onClick={leave}>离开</button></div>}</>
}
