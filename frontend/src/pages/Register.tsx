import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import type { User } from '../types'
import ThemeSelect from '../components/ThemeSelect'

export default function Register() {
  const { login } = useAuth()
  const navigate = useNavigate()
  const [inviteCode, setInviteCode] = useState('')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [nickname, setNickname] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    setLoading(true)
    try {
      const res = await api<{ token: string; refresh_token: string; user: User }>('/auth/register', {
        method: 'POST',
        body: JSON.stringify({ invite_code: inviteCode, username, password, nickname }),
      })
      login(res.token, res.refresh_token, res.user)
      navigate('/', { replace: true })
    } catch (err) {
      setError(err instanceof Error ? err.message : '注册失败')
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="auth-shell">
      <div className="auth-theme"><ThemeSelect /></div>
      <form onSubmit={submit} className="auth-card">
        <span className="eyebrow">SPEAKWHAT / 邀请制</span>
        <h1>创建账号</h1>
        {error && <p className="notice danger" role="alert">{error}</p>}
        <label className="field">邀请码
        <input
          autoComplete="off"
          placeholder="邀请码"
          value={inviteCode}
          onChange={(e) => setInviteCode(e.target.value)}
          required
        />
        </label><label className="field">用户名
        <input
          autoComplete="username" minLength={3}
          placeholder="用户名（至少 3 位）"
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          required
        />
        </label><label className="field">密码
        <input
          autoComplete="new-password" minLength={8}
          type="password"
          placeholder="密码（至少 8 位）"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          required
        />
        </label><label className="field">昵称
        <input
          autoComplete="nickname"
          placeholder="昵称"
          value={nickname}
          onChange={(e) => setNickname(e.target.value)}
          required
        />
        </label>
        <button
          className="button primary full"
          disabled={loading}
        >
          {loading ? '注册中…' : '注册并登录'}
        </button>
        <p className="auth-footer">
          已有账号？<Link to="/login">直接登录</Link>
        </p>
      </form>
    </div>
  )
}
