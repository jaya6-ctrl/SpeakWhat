import { lazy, Suspense } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import Protected from './components/Protected'
import Home from './pages/Discover'
import Login from './pages/Login'
import Register from './pages/Register'
import AppShell from './components/AppShell'
const Friends = lazy(() => import('./pages/Friends'))
const Profile = lazy(() => import('./pages/Profile'))

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route path="/register" element={<Register />} />
      <Route element={<Protected><AppShell /></Protected>}>
        <Route path="/" element={<Home key="discover" />} />
        <Route path="/favorites" element={<Home key="favorites" scope="favorites" />} />
        <Route path="/mine" element={<Home key="mine" scope="mine" />} />
        <Route path="/room" element={null} />
        <Route path="/profile" element={<Suspense fallback={<p className="page-loading">加载资料…</p>}><Profile /></Suspense>} />
        <Route path="/profile/:id" element={<Suspense fallback={<p className="page-loading">加载资料…</p>}><Profile /></Suspense>} />
        <Route path="/friends" element={<Suspense fallback={<p className="page-loading">加载好友…</p>}><Friends /></Suspense>} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
