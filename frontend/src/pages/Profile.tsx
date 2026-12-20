import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api } from '../api/client'
import { Avatar, useSocial, type Profile as UserProfile } from '../social/SocialContext'

export default function Profile() {
  const { id } = useParams(), { me, contacts, update, refresh } = useSocial()
  const own = !id || id === me?.id
  const [person, setPerson] = useState<UserProfile | null>(null), [nickname, setNickname] = useState(''), [bio, setBio] = useState(''), [avatar, setAvatar] = useState('')
  const [busy, setBusy] = useState(false), [error, setError] = useState(''), [saved, setSaved] = useState(false)
  const dirty = useRef(false)
  const changed = () => { dirty.current = true; setSaved(false) }
  useEffect(() => { dirty.current = false; setSaved(false) }, [id])
  useEffect(() => {
    let active = true; setError('')
    if (own) { setPerson(me); if (!dirty.current) { setNickname(me?.nickname || ''); setBio(me?.bio || ''); setAvatar(me?.avatar || '') } }
    else void api<UserProfile>(`/users/${id}`).then((p) => { if (active) setPerson(p) }).catch((e) => { if (active) setError(e.message) })
    return () => { active = false }
  }, [id, own, me])
  const save = async (e: FormEvent) => {
    e.preventDefault(); if (!me) return; setBusy(true); setError(''); setSaved(false)
    try { await update({ nickname: nickname.trim(), bio: bio.trim(), avatar }); dirty.current = false; setSaved(true) } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }
  const upload = async (file?: File) => {
    if (!file) return; setError(''); setSaved(false)
    if (!['image/png', 'image/jpeg'].includes(file.type) || file.size > 5 * 1024 * 1024) { setError('请选择 5 MB 以内的 JPG 或 PNG 图片'); return }
    setBusy(true)
    const url = URL.createObjectURL(file)
    try {
      const img = new Image(); img.src = url; await img.decode()
      const canvas = document.createElement('canvas'); canvas.width = canvas.height = 128
      const ctx = canvas.getContext('2d'); if (!ctx) throw new Error('浏览器无法处理图片')
      const side = Math.min(img.width, img.height)
      ctx.drawImage(img, (img.width - side) / 2, (img.height - side) / 2, side, side, 0, 0, 128, 128)
      setAvatar(canvas.toDataURL('image/png')); changed()
    } catch { setError('图片无法读取，请换一张图片') } finally { URL.revokeObjectURL(url); setBusy(false) }
  }
  const action = async (action: string) => {
    if (!person) return; setBusy(true); setError('')
    try { await api(`/friends/${person.id}/${action}`, { method: 'POST' }); await refresh() } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }
  const contact = contacts.find((c) => c.id === person?.id)
  return <main className="profile-page"><header className="page-heading"><div><h1>{own ? '个人主页' : '用户主页'}</h1><p className="muted">{own ? '让朋友更容易认识你。' : '在这里认识新朋友。'}</p></div></header>
    {error && <p className="notice danger" role="alert">{error}</p>}
    {!person ? <p className="empty-state">{error ? '暂时无法显示资料' : '正在加载…'}</p> : <section className="profile-panel panel">
      <div className="profile-identity"><Avatar person={own ? { nickname: nickname || person.nickname, avatar } : person} size="large" /><div><h2>{person.nickname}</h2><p className="muted">@{person.username}</p></div></div>
      {own ? <form className="stack-form" onSubmit={save}>
        <div className="avatar-actions"><label className="button secondary upload-button">更换头像<input type="file" accept="image/png,image/jpeg" disabled={busy} onChange={(e) => { void upload(e.target.files?.[0]); e.target.value = '' }} /></label>{avatar && <button type="button" className="text-button" disabled={busy} onClick={() => { setAvatar(''); changed() }}>移除头像</button>}<span className="muted">JPG / PNG，最大 5 MB</span></div>
        <label className="field">显示名称<input required disabled={busy} maxLength={32} value={nickname} onChange={(e) => { setNickname(e.target.value); changed() }} /></label>
        <label className="field">个人简介<textarea rows={4} disabled={busy} maxLength={160} value={bio} onChange={(e) => { setBio(e.target.value); changed() }} placeholder="简单介绍一下自己…" /><small className="muted">{bio.length}/160 · 名称、头像和简介对其他用户公开</small></label>
        <div className="form-actions"><button className="button primary" disabled={busy || !nickname.trim()}>{busy ? '正在保存…' : '保存资料'}</button>{saved && <span role="status" className="muted">资料已保存</span>}</div>
      </form> : <><p className="profile-bio">{person.bio || '这个人还没有填写简介。'}</p><div className="form-actions">
        {contact?.blocked ? <button className="button secondary" disabled={busy} onClick={() => void action('unblock')}>取消屏蔽</button> : contact?.status === 'accepted' ? <Link className="button primary" to={`/friends?user=${person.id}`}>发消息</Link> : contact?.status === 'pending' ? contact.requested_by === me?.id ? <span className="muted">好友申请已发送</span> : <><button className="button primary" disabled={busy} onClick={() => void action('accept')}>接受好友申请</button><button className="button secondary" disabled={busy} onClick={() => void action('reject')}>拒绝</button></> : <button className="button primary" disabled={busy} onClick={() => void action('request')}>添加好友</button>}
      </div></>}
    </section>}
  </main>
}
