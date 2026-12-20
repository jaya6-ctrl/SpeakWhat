import { useCallback, useEffect, useRef, useState } from 'react'
import type { ChatMessage, PresenceUser } from '../types'

interface PresencePayload {
  online_count: number
  host_user_id?: string
  users: PresenceUser[]
}

export function useRoomSocket(token: string | null) {
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [online, setOnline] = useState(0)
  const [onlineUsers, setOnlineUsers] = useState<PresenceUser[]>([])
  const [hostId, setHostId] = useState<string | null>(null)
  const [kickReason, setKickReason] = useState<string | null>(null)
  const [connected, setConnected] = useState(false)
  const [operationError, setOperationError] = useState('')
  const [roomName, setRoomName] = useState<string | null>(null)
  const [voiceReady, setVoiceReady] = useState<{ muted: boolean; revision: number } | null>(null)
  const wsRef = useRef<WebSocket | null>(null)

  useEffect(() => {
    if (!token) return
    let stopped = false
    let retries = 0
    let retryTimer: ReturnType<typeof setTimeout> | undefined
    setKickReason(null)
    setMessages([])
    setHostId(null)
    setOnlineUsers([])
    setOnline(0)
    setConnected(false)
    setVoiceReady(null)
    setOperationError('')
    setRoomName(null)

    const proto = window.location.protocol === 'https:' ? 'wss' : 'ws'
    const connect = () => {
    if (stopped) return
    const ws = new WebSocket(`${proto}://${window.location.host}/ws?token=${encodeURIComponent(token)}`)
    wsRef.current = ws

    ws.onopen = () => {
      if (stopped) { ws.close(); return }
      retries = 0
      setConnected(true)
      setKickReason(null)
    }
    ws.onclose = (event) => {
      if (stopped) return
      setConnected(false)
      setVoiceReady(null)
      setOnline(0)
      setOnlineUsers([])
      if (event.code === 1008) {
        setKickReason(event.reason || '你已被移出房间')
      } else if (retries < 6) {
        retryTimer = setTimeout(connect, Math.min(1000 * 2 ** retries++, 15000))
      } else {
        setKickReason('连接已断开，请返回首页重新进入房间')
      }
    }
    ws.onerror = () => setConnected(false)
    ws.onmessage = (event) => {
      if (stopped) return
      let msg: { type: string; payload: unknown }
      try {
        msg = JSON.parse(event.data)
      } catch {
        return
      }

      switch (msg.type) {
        case 'room_updated':
          setRoomName((msg.payload as { name: string }).name)
          break
        case 'voice_ready':
          setVoiceReady((prev) => ({ muted: !!(msg.payload as { muted: boolean }).muted, revision: (prev?.revision ?? 0) + 1 }))
          setOperationError('')
          break
        case 'operation_error':
          setOperationError((msg.payload as { message: string }).message)
          break
        case 'history':
          if (Array.isArray(msg.payload)) {
            setMessages([...msg.payload].reverse() as ChatMessage[])
          }
          break
        case 'chat':
          setMessages((prev) => [...prev.slice(-199), msg.payload as ChatMessage])
          break
        case 'system': {
          const p = msg.payload as { id: string; content: string; created_at: string }
          setMessages((prev) => [
            ...prev.slice(-199),
            {
              id: p.id,
              user_id: '',
              nickname: '',
              type: 'system',
              content: p.content,
              created_at: p.created_at,
            },
          ])
          break
        }
        case 'presence': {
          const p = msg.payload as PresencePayload
          const users = [...new Map((p.users ?? []).map((u) => [u.user_id, u])).values()]
            .sort((a, b) => Number(b.role === 'host') - Number(a.role === 'host') || a.user_id.localeCompare(b.user_id))
          setOnline(users.length)
          setOnlineUsers(users)
          setHostId(p.host_user_id ?? p.users?.find((u) => u.role === 'host')?.user_id ?? null)
          break
        }
        case 'host_changed':
          setHostId((msg.payload as { host_user_id: string })?.host_user_id ?? null)
          break
      }
    }
    }
    connect()

    return () => {
      stopped = true
      clearTimeout(retryTimer)
      wsRef.current?.close()
      wsRef.current = null
    }
  }, [token])

  const send = useCallback((type: string, payload: unknown) => {
    const ws = wsRef.current
    if (ws && ws.readyState === WebSocket.OPEN) {
      setOperationError('')
      ws.send(JSON.stringify({ type, payload }))
      return true
    }
    return false
  }, [])

  const sendChat = useCallback((content: string) => send('chat', { content }), [send])

  return { messages, online, onlineUsers, hostId, kickReason, connected, voiceReady, operationError, roomName, send, sendChat }
}
