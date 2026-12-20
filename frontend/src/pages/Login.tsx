import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import type { User } from '../types'
import ThemeSelect from '../components/ThemeSelect'

export default function Login() {
  const { login } = useAuth()
  const navigate = useNavigate()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    setLoading(true)
    try {
      const res = await api<{ token: string; refresh_token: string; user: User }>('/auth/login', {
        method: 'POST',
        body: JSON.stringify({ username, password }),
      })
      login(res.token, res.refresh_token, res.user)
      navigate('/', { replace: true })
    } catch (err) {
      setError(err instanceof Error ? err.message : '登录失败')
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="auth-shell">
      <div className="auth-theme"><ThemeSelect /></div>
      <form onSubmit={submit} className="auth-card">
        <span className="eyebrow">SPEAKWHAT</span>
        <h1>登录</h1><p className="auth-caption">加入你的语音房间。</p>
        {error && <p className="notice danger" role="alert">{error}</p>}
        <label className="field">用户名
        <input
          autoComplete="username"
          placeholder="用户名"
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          required
        />
        </label><label className="field">密码
        <input
          autoComplete="current-password"
          type="password"
          placeholder="密码"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          required
        />
        </label>
        <button
          className="button primary full"
          disabled={loading}
        >
          {loading ? '登录中…' : '登录'}
        </button>
        <p className="auth-footer">
          没有账号？<Link to="/register">使用邀请码注册</Link>
        </p>
      </form>
    </div>
  )
}
