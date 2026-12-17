import { type FormEvent, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Failure, Field } from '@/components/common'
import { request, type Session } from '@/lib/api'

const reasons: Record<string, string> = {
  forbidden: 'Esta conta não é a do operador.',
  failed: 'O login não pôde ser concluído.',
  unavailable: 'O provedor de identidade está indisponível.',
}

export function Login({ mode, onSignedIn }: { mode: Session['mode']; onSignedIn: (session: Session) => void }) {
  const [password, setPassword] = useState('')
  const [error, setError] = useState(reasons[new URLSearchParams(location.search).get('login') ?? ''] ?? '')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      onSignedIn(await request<Session>('POST', '/api/auth/login', { password }))
    } catch (failure) {
      setError((failure as Error).message)
      setBusy(false)
    }
  }

  return (
    <main className="flex min-h-svh items-center justify-center p-4">
      <Card className="w-full max-w-sm">
        <CardHeader>
          <CardTitle className="text-2xl">Scout</CardTitle>
          <CardDescription>Acesso do operador</CardDescription>
        </CardHeader>
        <CardContent>
          {error && <Failure title="Não foi possível entrar" message={error} />}
          {mode === 'oidc' ? (
            <Button asChild className="w-full">
              <a href="/api/auth/oidc/start">Entrar com a conta do homelab</a>
            </Button>
          ) : (
            <form className="grid gap-4" onSubmit={submit}>
              <Field label="Senha" htmlFor="password">
                <Input id="password" type="password" autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} />
              </Field>
              <Button type="submit" disabled={busy}>
                Entrar
              </Button>
            </form>
          )}
        </CardContent>
      </Card>
    </main>
  )
}
