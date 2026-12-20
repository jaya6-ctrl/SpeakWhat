import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { api } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import type { CreateRoomResult, JoinResult } from '../types'
import ThemeSelect from '../components/ThemeSelect'

export default function Home() {
  const { user, logout } = useAuth()
  const navigate = useNavigate()

  const [roomName, setRoomName] = useState('')
  const [roomPassword, setRoomPassword] = useState('')
  const [joinNumber, setJoinNumber] = useState('')
  const [joinPassword, setJoinPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const prepareVoice = () => { void import('./Room').catch(() => {}) }

  const enterRoom = async (roomNumber: string, password: string) => {
    const res = await api<JoinResult>('/rooms/join', {
      method: 'POST',
      body: JSON.stringify({ room_number: roomNumber, password }),
    })
    sessionStorage.setItem('join', JSON.stringify(res))
    navigate('/room')
  }

  const handleCreate = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      const created = await api<CreateRoomResult>('/rooms', {
        method: 'POST',
        body: JSON.stringify({ name: roomName, password: roomPassword }),
      })
      await enterRoom(created.room_number, roomPassword)
    } catch (err) {
      setError(err instanceof Error ? err.message : '创建房间失败')
    } finally {
      setBusy(false)
    }
  }

  const handleJoin = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    setBusy(true)
    try {
      await enterRoom(joinNumber, joinPassword)
    } catch (err) {
      setError(err instanceof Error ? err.message : '加入房间失败')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="home-shell">
      <header className="home-header">
        <span className="brand">SpeakWhat<span className="muted">.</span></span>
        <div className="header-actions">
          <span>{user?.nickname}</span>
          <ThemeSelect />
          <button className="button secondary" onClick={logout}>
            退出登录
          </button>
        </div>
      </header>

      <div className="home-intro"><span className="eyebrow">语音 · 文字</span><h1>你的房间</h1><p className="muted">创建房间，或输入朋友分享的房间号加入。</p></div>
      {error && <p className="notice danger" role="alert">{error}</p>}

      <div className="home-grid">
        <form onSubmit={handleCreate} className="panel home-form">
          <h2 className="font-semibold">创建房间</h2>
          <input
            aria-label="房间名"
            placeholder="房间名（可选）"
            value={roomName}
            onChange={(e) => setRoomName(e.target.value)}
          />
          <input
            aria-label="创建房间密码" autoComplete="new-password" name="new-room-password"
            type="password"
            placeholder="房间密码（可选，至少 4 位）"
            value={roomPassword}
            onChange={(e) => setRoomPassword(e.target.value)}
          />
          <button
            className="button primary full"
            onPointerEnter={prepareVoice} onFocus={prepareVoice}
            disabled={busy}
          >
            创建并进入
          </button>
        </form>

        <form onSubmit={handleJoin} className="panel home-form">
          <h2 className="font-semibold">加入房间</h2>
          <input
            aria-label="房间号" inputMode="numeric" pattern="[0-9]{6}" maxLength={6}
            placeholder="6 位房间号"
            value={joinNumber}
            onChange={(e) => setJoinNumber(e.target.value)}
            required
          />
          <input
            aria-label="加入房间密码" autoComplete="new-password" name="join-room-password"
            type="password"
            placeholder="房间密码（如无密码可留空）"
            value={joinPassword}
            onChange={(e) => setJoinPassword(e.target.value)}
          />
          <button
            className="button secondary full"
            onPointerEnter={prepareVoice} onFocus={prepareVoice}
            disabled={busy}
          >
            加入房间
          </button>
        </form>
      </div>

      <p className="home-footnote">
        单个房间最多 10 人同时在线。
      </p>
    </div>
  )
}
