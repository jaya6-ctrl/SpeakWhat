import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { useAuth } from '../auth/AuthContext'
import { api, refreshAccessToken, clearAuth } from '../api/client'
export interface Profile { id: string; username: string; nickname: string; bio: string; avatar: string; visibility?: 'online' | 'invisible' }
export interface Contact extends Profile { status: string; requested_by: string; online: boolean; unread: number; blocked: boolean; last_message: string }
type ProfileUpdate = Partial<Pick<Profile, 'nickname' | 'bio' | 'avatar' | 'visibility'>>
interface SocialState { me: Profile | null; contacts: Contact[]; error: string; connected: boolean; messageVersion: number; epoch: number; refresh: () => Promise<void>; update: (p: ProfileUpdate) => Promise<void> }
const Context = createContext<SocialState | null>(null)
export function SocialProvider({ children }: { children: ReactNode }) {
  const { token } = useAuth()
  const [me, setMe] = useState<Profile | null>(null)
  const [contacts, setContacts] = useState<Contact[]>([])
  const [error, setError] = useState('')
  const [connected, setConnected] = useState(false)
  const [messageVersion, setMessageVersion] = useState(0)
  const [epoch, setEpoch] = useState(0)
  const mounted = useRef(true)
  const contactRequest = useRef(0), profileRequest = useRef(0)
  const refresh = useCallback(async () => {
    const version = ++contactRequest.current
    try { const data = await api<Contact[]>('/friends'); if (mounted.current && version === contactRequest.current) { setContacts(data); setError('') } }
    catch (e) { if (mounted.current && version === contactRequest.current) setError(e instanceof Error ? e.message : '加载好友失败') }
  }, [])
  const loadMe = useCallback(async () => {
    const version = ++profileRequest.current
    const p = await api<Profile>('/me'); if (!mounted.current || version !== profileRequest.current) return
    setMe(p); localStorage.setItem('user', JSON.stringify(p)); window.dispatchEvent(new Event('auth:changed'))
  }, [])
  const update = useCallback(async (p: ProfileUpdate) => {
    const version = ++profileRequest.current
    const saved = await api<Profile>('/me', { method: 'PATCH', body: JSON.stringify(p) })
    if (!mounted.current || version !== profileRequest.current) return
    setMe(saved); localStorage.setItem('user', JSON.stringify(saved)); window.dispatchEvent(new Event('auth:changed'))
  }, [])
  useEffect(() => {
    mounted.current = true
    let stopped = false, ws: WebSocket | null = null, timer: ReturnType<typeof setTimeout>, refreshTimer: ReturnType<typeof setTimeout>
    let tries = 0
    const connect = () => {
      if (stopped || !token) return
      ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/account?token=${encodeURIComponent(token)}`)
      ws.onopen = () => { if (stopped) return; tries = 0; setConnected(true); setEpoch((n) => n + 1); void refresh() }
      ws.onmessage = (event) => {
        if (stopped) return
        try {
          const m = JSON.parse(event.data)
          if (m.type === 'profile_changed') void loadMe().catch(() => {})
          if (m.type === 'message') setMessageVersion((n) => n + 1)
          clearTimeout(refreshTimer); refreshTimer = setTimeout(() => { void refresh() }, 120)
        } catch { /* Ignore malformed event. */ }
      }
      ws.onclose = (event) => {
        if (stopped) return; setConnected(false)
        if (event.code === 4001) { void refreshAccessToken().then((ok) => { if (!ok && !stopped) clearAuth() }); return }
        // After a sleeping/offline tab wakes, the handshake may reject an
        // expired token without a readable close reason. HTTP can refresh it.
        void loadMe().catch(() => {})
        timer = setTimeout(connect, Math.min(1000 * 2 ** tries++, 15000))
      }
    }
    void loadMe().catch((e) => { if (!stopped) setError(e.message) }); connect()
    return () => { stopped = true; mounted.current = false; clearTimeout(timer); clearTimeout(refreshTimer); ws?.close() }
  }, [token, refresh, loadMe])
  return <Context.Provider value={{ me, contacts, error, connected, messageVersion, epoch, refresh, update }}>{children}</Context.Provider>
}
export function useSocial() { const c = useContext(Context); if (!c) throw new Error('SocialProvider required'); return c }
export function Avatar({ person, size = '' }: { person: Pick<Profile, 'nickname' | 'avatar'>; size?: string }) {
  return person.avatar ? <img className={`user-avatar ${size}`} src={person.avatar} alt="" /> : <span className={`user-avatar ${size}`} aria-hidden="true">{person.nickname.slice(0, 1)}</span>
}
