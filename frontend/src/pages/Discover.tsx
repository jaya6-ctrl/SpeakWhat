import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { useRoomSession } from '../room/RoomSession'
import Dialog from '../components/Dialog'
import type { CreateRoomResult, JoinResult } from '../types'
type Card = { id: string; room_number: string; name: string; description: string; host_user_id: string; host_name: string; created_by_user_id: string; max_participants: number; status: string; has_password: boolean; favorite: boolean; online: number }
type Directory = { rooms: Card[]; has_more: boolean; created_count: number }
export default function Discover({ scope = '' }: { scope?: string }) {
  const { user } = useAuth(), session = useRoomSession(), navigate = useNavigate()
  const [query, setQuery] = useState(''), [rooms, setRooms] = useState<Card[]>([]), [more, setMore] = useState(false)
  const [count, setCount] = useState(0), [loading, setLoading] = useState(true), [error, setError] = useState(''), [busy, setBusy] = useState(false)
  const [revision, setRevision] = useState(0), [modal, setModal] = useState<'create' | 'edit' | 'join' | 'delete' | null>(null), [target, setTarget] = useState<Card | null>(null)
  const [name, setName] = useState(''), [description, setDescription] = useState(''), [password, setPassword] = useState(''), [locked, setLocked] = useState(false), [changePassword, setChangePassword] = useState(false)
  const seq = useRef(0)
  const endpoint = (offset = 0) => `/rooms?scope=${scope}&q=${encodeURIComponent(query.trim())}&offset=${offset}`
  useEffect(() => {
    const version = ++seq.current
    setLoading(true); setError(''); setRooms([])
    const abort = new AbortController()
    const timer = setTimeout(() => {
      api<Directory>(endpoint(), { signal: abort.signal }).then((data) => {
        if (seq.current !== version) return
        setRooms(data.rooms); setMore(data.has_more); setCount(data.created_count)
      }).catch((e) => { if (!abort.signal.aborted) setError(e.message) }).finally(() => { if (seq.current === version) setLoading(false) })
    }, 200)
    return () => { clearTimeout(timer); abort.abort() }
  }, [scope, query, revision])
  const close = () => { if (!busy) { setModal(null); setPassword(''); setError('') } }
  const openCreate = () => { setName(''); setDescription(''); setPassword(''); setLocked(false); setError(''); setTarget(null); setModal('create') }
  const enter = async (number: string, secret = '') => {
    if (session.join?.room.room_number === number) { navigate('/room'); setModal(null); return }
    if (session.join && !window.confirm('加入新房间会离开当前语音房间，是否继续？')) return
    setBusy(true); setError('')
    try {
      const data = await api<JoinResult>('/rooms/join', { method: 'POST', body: JSON.stringify({ room_number: number, password: secret }) })
      session.enter(data); setModal(null); navigate('/room')
    } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }
  const choose = (r: Card) => {
    if (r.status !== 'active') { setError('房间不存在'); return }
    if (r.has_password && r.host_user_id !== user?.id && session.join?.room.id !== r.id) { setTarget(r); setPassword(''); setError(''); setModal('join') }
    else void enter(r.room_number)
  }
  const save = async (e: FormEvent) => {
    e.preventDefault(); setBusy(true); setError('')
    try {
      const data: Record<string, unknown> = { name: name.trim(), description: description.trim() }
      if (modal === 'create' || changePassword) data.password = locked ? password : ''
      if (modal === 'create') {
        const created = await api<CreateRoomResult>('/rooms', { method: 'POST', body: JSON.stringify(data) })
        setModal(null); setRevision((n) => n + 1); await enter(created.room_number, locked ? password : '')
      } else { await api(`/rooms/${target?.id}`, { method: 'PATCH', body: JSON.stringify(data) }); setModal(null); setRevision((n) => n + 1) }
    } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }
  const favorite = async (r: Card) => { if (busy) return; setBusy(true); try { await api(`/rooms/${r.id}/favorite`, { method: r.favorite ? 'DELETE' : 'PUT' }); setRooms((prev) => prev.map((p) => p.id === r.id ? { ...p, favorite: !p.favorite } : p)); if (scope === 'favorites') setRevision((n) => n + 1) } catch (e) { setError((e as Error).message) } finally { setBusy(false) } }
  const dissolve = async () => { if (!target) return; setBusy(true); try { await api(`/rooms/${target.id}`, { method: 'DELETE' }); if (session.join?.room.id === target.id) session.leave(); setModal(null); setRevision((n) => n + 1) } catch (e) { setError((e as Error).message) } finally { setBusy(false) } }
  const loadMore = async () => { setBusy(true); const version = seq.current; try { const data = await api<Directory>(endpoint(rooms.length)); if (version === seq.current) { setRooms((prev) => [...prev, ...data.rooms]); setMore(data.has_more) } } catch (e) { setError((e as Error).message) } finally { setBusy(false) } }
  const heading = scope === 'favorites' ? '收藏的房间' : scope === 'mine' ? '我的房间' : '组队大厅'
  return <main className="directory-page gaming-directory">
    <header className="page-heading"><div><h1>{heading}</h1><p className="muted">{scope === 'mine' ? `自建房间 ${count}/3 · 空房间会一直保留` : scope === 'favorites' ? '常去的房间，随时回来。' : '找到一个房间，和朋友一起聊聊。'}</p></div><button className="button primary" disabled={count >= 3 || busy || loading} onClick={openCreate}>＋ 创建房间{count >= 3 ? '（3/3）' : ''}</button></header>
    {!scope && <section className="squad-banner"><div><h2>集合，今晚一起玩。</h2><p>找个房间碰头。开麦交流，文字补位。</p><div className="squad-shortcuts"><Link to="/favorites">收藏的房间</Link><Link to="/mine">我的房间 <span>{count}/3</span></Link>{session.join && <Link to="/room">返回正在通话的房间</Link>}</div></div><svg className="squad-art" viewBox="0 0 260 140" fill="none" aria-hidden="true"><path d="M45 100V64a85 85 0 0 1 170 0v36M45 62v42h28V62H45Zm142 0v42h28V62h-28ZM202 106c0 20-30 24-61 24" stroke="currentColor" strokeWidth="10"/><rect x="118" y="121" width="35" height="15" rx="7" fill="currentColor"/><path d="M98 65v25m20-42v58m22-48v38m21-29v19" stroke="currentColor" strokeWidth="5"/></svg></section>}
    <div className="directory-toolbar"><label className="search-box"><span aria-hidden="true">⌕</span><input aria-label="搜索房间" value={query} onChange={(e) => setQuery(e.target.value)} placeholder="搜索房间名或 6 位房间号" maxLength={80} /></label><button className="button secondary" disabled={loading} onClick={() => setRevision((n) => n + 1)}>刷新房间</button></div>
    <div className="directory-section-heading"><h2>{query ? '搜索结果' : scope ? '房间列表' : '全部房间'}</h2><span className="muted">{loading ? '读取中' : `已显示 ${rooms.length} 个房间${more ? '，还有更多' : ''}`}</span></div>
    {count >= 3 && scope !== 'mine' && <p className="inline-hint">创建名额已满，可在 <Link to="/mine">我的房间</Link> 中管理。</p>}
    {error && !modal && <p className="notice danger" role="alert">{error}</p>}
    {loading ? <div className="room-grid" role="status" aria-label="正在加载房间">{[0, 1, 2].map((n) => <div key={n} className="room-skeleton" aria-hidden="true"><div /><span /><span /></div>)}</div> : <>
      <div className="room-grid">{rooms.map((r) => <article className={`directory-card ${r.status !== 'active' ? 'closed-card' : ''}`} key={r.id}>
        <div className="card-top"><span className="room-monogram" aria-hidden="true">{r.name.slice(0, 1)}</span><span className="card-live-label">{r.status !== 'active' ? '房间已关闭' : r.online ? '队友已就位' : '等待集合'}</span><button className="favorite-button" aria-label={`${r.favorite ? '取消收藏' : '收藏'} ${r.name}`} aria-pressed={r.favorite} disabled={busy} onClick={() => void favorite(r)}>{r.favorite ? '★' : '☆'}</button></div>
        <div className="card-content"><div className="card-title-row"><h2>{r.name}</h2><span className="room-tag">{r.status !== 'active' ? '已解散' : r.has_password ? '密码房' : '公开房'}</span></div>
          <p className="card-description">{r.description || '这个房间还没有简介'}</p><div className="card-owner"><Link to={`/profile/${r.host_user_id}`}>{r.host_name}</Link><span>#{r.room_number}</span></div>
          <div className="card-bottom"><span className="muted"><span className={`status-dot ${r.online ? 'online' : ''}`} /> {r.online}/{r.max_participants} 人</span><button className="button secondary" disabled={busy || r.status !== 'active'} onClick={() => choose(r)}>{session.join?.room.id === r.id ? '返回房间' : '进入房间'}</button></div>
          {r.host_user_id === user?.id && r.status === 'active' && <div className="card-management"><button className="text-button" onClick={() => { setTarget(r); setName(r.name); setDescription(r.description); setLocked(r.has_password); setPassword(''); setChangePassword(false); setError(''); setModal('edit') }}>编辑设置</button><button className="text-button" onClick={() => { setTarget(r); setError(''); setModal('delete') }}>解散房间</button></div>}
          {scope === 'mine' && r.created_by_user_id === user?.id && r.host_user_id !== user.id && <p className="control-hint">你创建的房间，已转交房主，仍计入创建名额。</p>}
        </div></article>)}</div>
      {!rooms.length && <div className="empty-state"><span className="empty-symbol" aria-hidden="true">◈</span><h2>{query ? '未找到房间' : scope === 'favorites' ? '还没有收藏房间' : '这里还没有房间'}</h2><p>{query ? '已解散的房间无法进入，请检查房间号。' : '去发现页看看，或创建自己的房间。'}</p></div>}
      {more && <button className="button secondary load-more" disabled={busy} onClick={() => void loadMore()}>加载更多房间</button>}
    </>}
    {modal && <Dialog title={modal === 'create' ? `创建房间 · ${count}/3` : modal === 'edit' ? '编辑房间' : modal === 'delete' ? '解散房间' : '进入密码房'} close={close}>
      {error && <p className="notice danger" role="alert">{error}</p>}
      {(modal === 'create' || modal === 'edit') && <form className="stack-form" onSubmit={save}>
        <label className="field">房间名称<input autoFocus required value={name} onChange={(e) => setName(e.target.value)} maxLength={60} placeholder="给房间起个名字" /></label>
        <label className="field">房间简介<textarea value={description} onChange={(e) => setDescription(e.target.value)} maxLength={240} rows={3} placeholder="聊什么、欢迎谁来…（可选）" /></label>
        {modal === 'edit' && <label className="check-field"><input type="checkbox" checked={changePassword} onChange={(e) => setChangePassword(e.target.checked)} />修改进入方式或密码</label>}
        {(modal === 'create' || changePassword) && <><label className="field">进入方式<select value={locked ? 'locked' : 'public'} onChange={(e) => setLocked(e.target.value === 'locked')}><option value="public">公开房 · 直接进入</option><option value="locked">密码房 · 输入密码进入</option></select></label>{locked && <label className="field">房间密码<input type="password" autoComplete="new-password" minLength={4} maxLength={72} required value={password} onChange={(e) => setPassword(e.target.value)} /></label>}</>}
        <p className="control-hint">无人时房间仍会保留，只有房主主动解散才会消失。</p><button className="button primary" disabled={busy}>{busy ? '正在保存…' : modal === 'create' ? '创建并进入' : '保存设置'}</button>
      </form>}
      {modal === 'join' && <form className="stack-form" onSubmit={(e) => { e.preventDefault(); if (target) void enter(target.room_number, password) }}><p>{target?.name} · #{target?.room_number}</p><label className="field">房间密码<input autoFocus type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} required maxLength={72} /></label><button className="button primary" disabled={busy}>{busy ? '正在进入…' : '进入房间'}</button></form>}
      {modal === 'delete' && <div className="stack-form"><p>确定解散「{target?.name}」？所有成员会被移出，旧房间号和收藏将无法再次进入。</p><p className="muted">退出房间不会解散，暂时不用可以直接离开。</p><button className="button danger-button" disabled={busy} onClick={() => void dissolve()}>{busy ? '正在解散…' : '确认解散'}</button></div>}
    </Dialog>}
  </main>
}
