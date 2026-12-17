import { Download, LayoutGrid, LogOut, Radar, Rss, Shapes } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { BrowserRouter, Link, Navigate, NavLink, Route, Routes } from 'react-router'
import { cn } from 'cn'
import { Button } from '@/components/ui/button'
import { Toaster } from '@/components/ui/sonner'
import { act, Failure, Loading } from '@/components/common'
import { configureSession, request, type Session } from '@/lib/api'
import { FeedPage } from '@/pages/feed'
import { FeedsPage } from '@/pages/feeds'
import { GamePage } from '@/pages/game'
import { HomePage, ProfileRedirect } from '@/pages/home'
import { Login } from '@/pages/login'
import { ProfilesPage } from '@/pages/profiles'
import { TorrentsPage } from '@/pages/torrents'

// The home page lists the games of each profile.
const sections = [
  { to: '/', label: 'Fichas', icon: LayoutGrid },
  { to: '/feeds', label: 'Feeds', icon: Rss },
  { to: '/perfis', label: 'Perfis', icon: Shapes },
  { to: '/torrents', label: 'Torrents', icon: Download },
]

function Navigation({ className, item }: { className: string; item: string }) {
  return (
    <nav className={className} aria-label="Principal">
      {sections.map(({ to, label, icon: Icon }) => (
        <NavLink
          key={to}
          to={to}
          end={to === '/'}
          className={({ isActive }) => cn(item, isActive ? 'bg-primary/10 text-primary' : 'text-muted-foreground hover:text-foreground')}
        >
          <Icon className="size-4" aria-hidden />
          {label}
        </NavLink>
      ))}
    </nav>
  )
}

export default function App() {
  const [session, setSession] = useState<Session>()
  const [error, setError] = useState('')

  // Counts session changes, so a slow session read cannot undo a newer login.
  const version = useRef(0)

  const signedIn = useCallback((next: Session) => {
    version.current++
    configureSession(next.csrf, () => setSession((current) => current && { ...current, authenticated: false }))
    setSession(next)
  }, [])

  const load = useCallback(() => {
    setError('')
    const mine = ++version.current
    request<Session>('GET', '/api/auth/session').then(
      (next) => mine === version.current && signedIn(next),
      (failure: Error) => mine === version.current && setError(failure.message),
    )
  }, [signedIn])
  useEffect(load, [load])

  // Signing out leaves the current page: the next sign-in starts at the home.
  const signedOut = useCallback(() => {
    history.replaceState(null, '', '/')
    load()
  }, [load])

  if (error) {
    return (
      <main className="mx-auto max-w-md p-4">
        <Failure title="Scout indisponível" message={error} retry={load} />
      </main>
    )
  }
  if (!session) {
    return (
      <main className="mx-auto max-w-md p-4">
        <Loading />
      </main>
    )
  }
  if (!session.authenticated) return <Login mode={session.mode} onSignedIn={signedIn} />

  return (
    <BrowserRouter>
      <div className="min-h-svh pb-20 md:pb-0">
        <header className="sticky top-0 z-30 border-b bg-background/95 backdrop-blur">
          <div className="mx-auto flex h-14 max-w-6xl items-center gap-6 px-4">
            <Link to="/" className="flex items-center gap-2 text-lg font-semibold">
              <Radar className="size-5 text-primary" aria-hidden />
              Scout
            </Link>
            <Navigation className="hidden gap-1 md:flex" item="flex items-center gap-2 rounded-lg px-3 py-1.5 text-sm font-medium" />
            <Button
              variant="ghost"
              size="sm"
              className="ml-auto"
              onClick={() => act(() => request('POST', '/api/auth/logout')).then((ok) => ok && signedOut())}
            >
              <LogOut aria-hidden />
              Sair
            </Button>
          </div>
        </header>
        <main className="mx-auto max-w-6xl px-4 py-6">
          <Routes>
            <Route path="/" element={<HomePage />} />
            <Route path="/feeds" element={<FeedsPage />} />
            <Route path="/feeds/:id" element={<FeedPage />} />
            <Route path="/perfis" element={<ProfilesPage />} />
            <Route path="/perfis/:id" element={<ProfileRedirect />} />
            <Route path="/jogos/:id" element={<GamePage />} />
            <Route path="/torrents" element={<TorrentsPage />} />
            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        </main>
        <Navigation
          className="fixed inset-x-0 bottom-0 z-30 grid grid-cols-4 gap-1 border-t bg-background p-2 md:hidden"
          item="flex flex-col items-center gap-1 rounded-lg py-1.5 text-xs font-medium"
        />
      </div>
      <Toaster position="top-center" />
    </BrowserRouter>
  )
}
