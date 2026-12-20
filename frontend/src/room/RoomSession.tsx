import { createContext, useContext, useState, type ReactNode } from 'react'
import type { JoinResult } from '../types'
interface Session { join: JoinResult | null; enter: (join: JoinResult) => void; leave: () => void }
const Context = createContext<Session | null>(null)
export function RoomSessionProvider({ children }: { children: ReactNode }) {
  const [join, setJoin] = useState<JoinResult | null>(() => { try { return JSON.parse(sessionStorage.getItem('join') ?? 'null') } catch { return null } })
  const enter = (value: JoinResult) => { sessionStorage.setItem('join', JSON.stringify(value)); setJoin(value) }
  const leave = () => { sessionStorage.removeItem('join'); setJoin(null) }
  return <Context.Provider value={{ join, enter, leave }}>{children}</Context.Provider>
}
export function useRoomSession() { const c = useContext(Context); if (!c) throw new Error('RoomSessionProvider required'); return c }
