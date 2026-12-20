import { useEffect, useState } from 'react'
type Theme = 'system' | 'light' | 'dark'
export default function ThemeSelect() {
  const [theme, setTheme] = useState<Theme>(() => {
    try { const saved = localStorage.getItem('theme'); return saved === 'light' || saved === 'dark' ? saved : 'system' } catch { return 'system' }
  })
  useEffect(() => {
    document.documentElement.dataset.theme = theme
    try { localStorage.setItem('theme', theme) } catch { /* Storage may be disabled. */ }
  }, [theme])
  return <select className="theme-select" aria-label="外观" value={theme} onChange={(e) => setTheme(e.target.value as Theme)}>
    <option value="system">跟随系统</option><option value="light">浅色</option><option value="dark">深色</option>
  </select>
}
