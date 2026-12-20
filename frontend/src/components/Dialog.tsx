import { useEffect, useRef, type ReactNode } from 'react'
export default function Dialog({ title, close, children }: { title: string; close: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => { const dialog = ref.current; dialog?.showModal(); return () => dialog?.close() }, [])
  return <dialog ref={ref} className="app-dialog" aria-label={title} onCancel={(e) => { e.preventDefault(); close() }}><div className="dialog-title"><h2>{title}</h2><button type="button" className="icon-button" aria-label="关闭弹窗" onClick={close}>×</button></div>{children}</dialog>
}
