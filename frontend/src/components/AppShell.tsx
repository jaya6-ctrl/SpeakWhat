import { lazy, Suspense } from 'react'
import { NavLink, Outlet, useLocation } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { RoomSessionProvider, useRoomSession } from '../room/RoomSession'
import { Avatar, SocialProvider, useSocial } from '../social/SocialContext'
import ThemeSelect from './ThemeSelect'
const Room = lazy(() => import('../pages/Room'))
function Shell() {
  const { pathname } = useLocation()
  const { logout } = useAuth()
  const { join } = useRoomSession()
  const { me, contacts, connected, update } = useSocial()
  const badge = contacts.reduce((n, c) => n + c.unread + Number(c.status === 'pending' && c.requested_by !== me?.id), 0)
  const roomPage = pathname === '/room'
  return <div className={`app-shell ${join ? 'has-call' : ''}`}>
    <aside className="app-sidebar">
      <NavLink to="/" className="brand app-logo" aria-label="SpeakWhat 首页"><span className="brand-mark" aria-hidden="true">s<span>·</span></span>SpeakWhat</NavLink>
      <nav className="main-nav" aria-label="主导航">
        <NavLink to="/" end><span aria-hidden="true">◈</span>发现</NavLink>
        <NavLink to="/favorites"><span aria-hidden="true">☆</span>收藏</NavLink>
        <NavLink to="/friends"><span aria-hidden="true">♧</span>好友{badge > 0 && <b className="badge">{badge > 99 ? '99+' : badge}</b>}</NavLink>
        <NavLink to="/mine"><span aria-hidden="true">▤</span>我的房间</NavLink>
      </nav>
      <div className="sidebar-bottom">
        {me && <><NavLink to="/profile" className="self-card" aria-label={`${me.nickname} 个人主页与资料`}><Avatar person={me} /><span><strong>{me.nickname}</strong><small>个人主页与资料</small></span></NavLink>
          <label className="presence-choice"><span className={`status-dot ${me.visibility === 'online' && connected ? 'online' : ''}`} /><select aria-label="在线状态" value={me.visibility} onChange={(e) => { void update({ visibility: e.target.value as 'online' | 'invisible' }).catch((err) => window.alert(err.message)) }}><option value="online">在线</option><option value="invisible">隐身</option></select></label></>}
        <div className="sidebar-settings"><ThemeSelect /><button className="text-button" onClick={logout}>退出</button></div>
      </div>
    </aside>
    <div className="app-main">
      {!roomPage && <Outlet />}
      {join ? <Suspense fallback={<p className="page-loading">正在准备语音…</p>}><Room key={join.room_token} compact={!roomPage} /></Suspense> : roomPage && <div className="page-loading">当前未加入房间。<NavLink to="/">去发现房间</NavLink></div>}
    </div>
  </div>
}
export default function AppShell() { return <SocialProvider><RoomSessionProvider><Shell /></RoomSessionProvider></SocialProvider> }
