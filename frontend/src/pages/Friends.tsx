import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api } from '../api/client'
import { Avatar, useSocial, type Profile, type Contact } from '../social/SocialContext'
import { mergeMessages as merge, hasHistoryGap, type DirectMessage as Message } from '../lib/dmHistory'
type History = { messages: Message[]; has_more: boolean }
export default function Friends() {
  const { me, contacts, connected, error: connectionError, refresh, messageVersion, epoch } = useSocial()
  const [params, setParams] = useSearchParams(), selected = params.get('user') || ''
  const [tab, setTab] = useState('friends'), [query, setQuery] = useState(''), [results, setResults] = useState<Profile[]>([])
  const [error, setError] = useState(''), [busy, setBusy] = useState(false), [searching, setSearching] = useState(false)
  const [messages, setMessages] = useState<Message[]>([]), [more, setMore] = useState(false), [loading, setLoading] = useState(false), [draft, setDraft] = useState('')
  const current = contacts.find((c) => c.id === selected)
  const list = contacts.filter((c) => tab === 'requests' ? c.status === 'pending' : tab === 'blocked' ? c.blocked : tab === 'messages' ? !!c.last_message : c.status === 'accepted' && !c.blocked)
  const requestCount = contacts.filter((c) => c.status === 'pending' && c.requested_by !== me?.id).length
  const generation = useRef(0), lastRead = useRef('0'), scroller = useRef<HTMLDivElement>(null), stickBottom = useRef(true)
  const pending = useRef<{ peer: string; content: string; id: string } | null>(null)
  const activePeer = useRef(selected), historyRef = useRef<Message[]>([]), initialized = useRef(false)
  activePeer.current = selected
  historyRef.current = messages
  useEffect(() => {
    let active = true; setResults([]); setSearching(false)
    if (query.trim().length < 2) return
    setSearching(true)
    const controller = new AbortController()
    const timer = setTimeout(() => { void api<Profile[]>(`/users?q=${encodeURIComponent(query.trim())}`, { signal: controller.signal }).then((v) => { if (active) setResults(v) }).catch((e) => { if (active) setError(e.message) }).finally(() => { if (active) setSearching(false) }) }, 400)
    return () => { active = false; clearTimeout(timer); controller.abort() }
  }, [query])
  useEffect(() => { setDraft(''); pending.current = null }, [selected])
  useEffect(() => { generation.current++; initialized.current = false; historyRef.current = []; setMessages([]); setMore(false); setError(''); lastRead.current = '0'; stickBottom.current = true }, [selected, epoch])
  useEffect(() => {
    if (!selected) return
    let active = true; setLoading(true)
    void api<History>(`/messages/${selected}`).then((data) => {
      if (active) {
        const gap = hasHistoryGap(historyRef.current, data.messages, data.has_more)
        setMessages((old) => gap ? data.messages : merge(old, data.messages))
        if (!initialized.current || gap) setMore(data.has_more)
        initialized.current = true
      }
    }).catch((e) => { if (active) setError(e.message) }).finally(() => { if (active) setLoading(false) })
    return () => { active = false }
  }, [selected, epoch, messageVersion])
  useEffect(() => {
    let stopped = false, retry: ReturnType<typeof setTimeout>
    if (stickBottom.current && scroller.current) scroller.current.scrollTop = scroller.current.scrollHeight
    const mark = () => {
      if (!selected || document.visibilityState !== 'visible') return
      const incoming = messages.filter((m) => m.receiver_id === me?.id)
      const id = incoming[incoming.length - 1]?.id
      if (!id || BigInt(id) <= BigInt(lastRead.current)) return
      lastRead.current = id
      void api(`/messages/${selected}/read`, { method: 'POST', body: JSON.stringify({ last_read_id: id }) }).catch(() => { if (!stopped) { lastRead.current = '0'; retry = setTimeout(mark, 5000) } })
    }
    mark(); document.addEventListener('visibilitychange', mark)
    return () => { stopped = true; clearTimeout(retry); document.removeEventListener('visibilitychange', mark) }
  }, [messages, selected, me?.id])
  const action = async (id: string, verb: string) => {
    if ((verb === 'remove' || verb === 'block') && !window.confirm(verb === 'remove' ? '确定删除好友？已有聊天记录会保留。' : '屏蔽后将解除好友关系，并阻止彼此申请好友和发送消息。继续吗？')) return
    setBusy(true); setError('')
    try { await api(`/friends/${id}/${verb}`, { method: 'POST' }); await refresh() } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }
  const send = async (e: FormEvent) => {
    e.preventDefault(); const content = draft.trim(); if (!content || busy || !selected) return
    const peer = selected
    if (!pending.current || pending.current.peer !== selected || pending.current.content !== content) pending.current = { peer: selected, content, id: crypto.randomUUID() }
    setBusy(true); setError('')
    try {
      const msg = await api<Message>(`/messages/${selected}`, { method: 'POST', body: JSON.stringify({ content, client_id: pending.current.id }) })
      pending.current = null
      if (peer === activePeer.current) { stickBottom.current = true; setMessages((old) => merge(old, [msg])); setDraft((old) => old.trim() === content ? '' : old) }
      await refresh()
    } catch (e) { if (peer === activePeer.current) setError(`${(e as Error).message}，文字已保留，可重试。`) } finally { setBusy(false) }
  }
  const older = async () => {
    if (!messages.length) return; setLoading(true); const version = generation.current
    const height = scroller.current?.scrollHeight || 0
    try {
      const data = await api<History>(`/messages/${selected}?before=${messages[0].id}`)
      if (version !== generation.current) return
      stickBottom.current = false; setMessages((old) => merge(data.messages, old)); setMore(data.has_more)
      requestAnimationFrame(() => { if (scroller.current && version === generation.current) scroller.current.scrollTop += scroller.current.scrollHeight - height })
    } catch (e) { setError((e as Error).message) } finally { setLoading(false) }
  }
  const controls = (c: Contact) => c.blocked ? <button className="text-button" disabled={busy} onClick={() => void action(c.id, 'unblock')}>取消屏蔽</button> : c.status === 'pending' ? c.requested_by === me?.id ? <button className="text-button" disabled={busy} onClick={() => void action(c.id, 'reject')}>撤回申请</button> : <div className="contact-actions"><button className="button primary" disabled={busy} onClick={() => void action(c.id, 'accept')}>接受</button><button className="text-button" disabled={busy} onClick={() => void action(c.id, 'reject')}>拒绝</button></div> : null
  return <main className={`friends-page ${selected ? 'conversation-open' : ''}`}>
    <header className="page-heading"><div><h1>好友</h1><p className="muted">聊两句，或者约个房间。</p></div></header>
    {(error || connectionError) && <p className="notice danger" role="alert">{error || connectionError}</p>}
    {!connected && <p className="inline-hint" role="status">正在恢复消息连接，聊天记录已保留。</p>}
    <div className="friends-layout panel"><section className="contacts-pane" aria-label="联系人">
      <label className="search-box"><span aria-hidden="true">⌕</span><input aria-label="搜索用户" maxLength={80} value={query} onChange={(e) => setQuery(e.target.value)} placeholder="搜索昵称或完整账号" /></label>
      <div className="contact-tabs" role="group" aria-label="联系人分类">{[['friends', '好友'], ['requests', `申请${requestCount ? ` ${requestCount}` : ''}`], ['messages', '会话'], ['blocked', '屏蔽']].map(([value, label]) => <button key={value} aria-pressed={tab === value} className={tab === value ? 'active' : ''} onClick={() => { setTab(value); setQuery('') }}>{label}</button>)}</div>
      <div className="contacts-list">{query ? <>{query.trim().length < 2 ? <p className="empty-state">输入至少 2 个字符</p> : searching ? <p className="empty-state">正在搜索…</p> : !results.length ? <p className="empty-state">没有找到用户</p> : results.map((p) => {
        const c = contacts.find((item) => item.id === p.id)
        return <div className="contact-item" key={p.id}><Link className="contact-person" to={`/profile/${p.id}`}><Avatar person={p} /><span><strong>{p.nickname}</strong><small>@{p.username}</small></span></Link>{c?.status === 'accepted' ? <button className="text-button" onClick={() => { setParams({ user: p.id }); setQuery('') }}>聊天</button> : c ? controls(c) || <button className="text-button" disabled={busy} onClick={() => void action(p.id, 'request')}>添加</button> : <button className="text-button" disabled={busy} onClick={() => void action(p.id, 'request')}>添加</button>}</div>
      })}</> : !list.length ? <p className="empty-state">{tab === 'friends' ? '还没有好友，搜索名字添加一位吧。' : '这里暂时没有记录。'}</p> : list.map((c) => <div className={`contact-item ${selected === c.id ? 'selected' : ''}`} key={c.id}>
        <button className="contact-person" onClick={() => setParams({ user: c.id })}><Avatar person={c} /><span><strong>{c.nickname}</strong><small>{c.status === 'pending' ? c.requested_by === me?.id ? '等待对方接受' : '请求添加你为好友' : c.blocked ? '已屏蔽' : c.status === 'accepted' ? <><span className={`status-dot ${connected && c.online ? 'online' : ''}`} /> {connected && c.online ? '在线' : '离线'}</> : '已不是好友'}</small></span>{c.unread > 0 && <b className="badge">{c.unread > 99 ? '99+' : c.unread}</b>}</button>{controls(c)}
      </div>)}</div>
    </section>
    <section className="dm-pane" aria-label="私聊">
      {!selected ? <div className="empty-state dm-empty"><span className="empty-symbol" aria-hidden="true">✉</span><h2>从一句问候开始</h2><p>选择好友发消息，对方离线也能收到。</p></div> : <>
        <header className="dm-heading"><button className="text-button mobile-back" onClick={() => setParams({})}>返回</button><Link to={`/profile/${selected}`}>{current?.nickname || '用户资料'}</Link><div className="header-actions">{current?.status === 'accepted' && <button className="text-button" disabled={busy} onClick={() => void action(selected, 'remove')}>删除好友</button>}{current?.blocked ? <button className="text-button" disabled={busy} onClick={() => void action(selected, 'unblock')}>取消屏蔽</button> : <button className="text-button" disabled={busy} onClick={() => void action(selected, 'block')}>屏蔽</button>}</div></header>
        <div className="dm-messages" ref={scroller} onScroll={() => { const el = scroller.current; if (el) stickBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80 }}>
          {more && <button className="text-button load-more" disabled={loading} onClick={() => void older()}>查看更早消息</button>}
          {!messages.length && <p className="empty-state">{loading ? '正在加载消息…' : '还没有消息，打个招呼吧。'}</p>}
          {messages.map((m) => <article className={`dm-message ${m.sender_id === me?.id ? 'own' : ''}`} key={m.id}><p>{m.content}</p><time dateTime={m.created_at}>{new Date(m.created_at).toLocaleString('zh-CN', { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })}</time></article>)}
        </div>
        {current?.status !== 'accepted' || current.blocked ? <div className="dm-disabled">成为好友后可以发送消息，历史记录会保留。</div> : <form className="dm-composer" onSubmit={send}><textarea aria-label="私聊消息" placeholder="发送消息…（Enter 发送，Shift+Enter 换行）" value={draft} maxLength={2000} rows={2} disabled={busy} onChange={(e) => setDraft(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); e.currentTarget.form?.requestSubmit() } }} /><div><small className="muted">{draft.length}/2000</small><button className="button primary" disabled={busy || !draft.trim()}>{busy ? '发送中…' : '发送'}</button></div></form>}
      </>}
    </section></div>
  </main>
}
