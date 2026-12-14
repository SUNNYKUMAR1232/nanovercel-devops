import { PageLoader } from './components/shared/PageLoader'
import { marketingLabel } from './components/admin/AdminUsers'
import { animateBrand, animateAccess } from './pageMotion'
import { useEffect, useLayoutEffect, useState } from 'react'
import { Alert, Button, Checkbox, ConfigProvider, Divider, Form, Input, theme } from 'antd'
import { ArrowRightOutlined, CloseOutlined, ExclamationCircleOutlined, GithubOutlined, LockOutlined, MailOutlined, MoonOutlined, SunOutlined, UserOutlined } from '@ant-design/icons'
import App from './App'
import { githubAuthError } from './githubAuthError'
import './auth.css'

type Session = { user?: { userId: string; tenantId: string; role: string; email: string }; workspaceName?: string; authenticated: boolean; githubEnabled: boolean; registrationEnabled: boolean }
type Credentials = { marketingOptIn?: boolean; username?: string; email?: string; password: string; workspaceName?: string }

type Notice = { title: string; detail: string; attempts?: string; retryAt?: number }

function authNotice(status: number, detail: string, signup: boolean, retry: string | null): Notice {
  if (status === 429) {
    const seconds = Number(retry || detail.match(/Locked for (\d+)s/i)?.[1])
    return {
      title: 'Too many attempts',
      detail: 'Please wait before trying again.',
      retryAt: Number.isFinite(seconds) && seconds > 0 ? Date.now() + seconds * 1000 : undefined,
    }
  }
  if (!signup && status === 401) {
    const match = detail.match(/(\d+)\s*\/\s*(\d+) attempts/i)
    return {
      title: 'Sign-in failed',
      detail: 'Check your username or email and password, then try again.',
      attempts: match ? `Attempt ${match[1]} of ${match[2]}` : undefined,
    }
  }
  if (status >= 500) return { title: 'Service unavailable', detail: 'NanoVercel couldn’t process your request. Try again shortly.' }
  return { title: signup ? 'Couldn’t create account' : 'Sign-in failed', detail: detail || 'Check your details and try again.' }
}

function AccessNotice({ notice, dismiss }: { notice: Notice; dismiss: () => void }) {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    if (!notice.retryAt) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [notice.retryAt])
  const remaining = Math.max(0, Math.ceil(((notice.retryAt ?? 0) - now) / 1000))
  return <div className="access-notice" data-waiting={!!remaining}>
    <span className="access-notice-icon" aria-hidden="true">{remaining ? <LockOutlined /> : <ExclamationCircleOutlined />}</span>
    <div role="alert">
      <strong>{notice.title}</strong>
      <div>{notice.detail}</div>
      {notice.attempts && <span className="access-count">{notice.attempts}</span>}
      {remaining > 0 && <span className="access-count" role="timer" aria-live="off">Retry in {Math.floor(remaining / 60)}:{String(remaining % 60).padStart(2, '0')}</span>}
    </div>
    {!remaining && <button type="button" aria-label="Dismiss alert" onClick={dismiss}><CloseOutlined /></button>}
  </div>
}

export default function Auth() {
  const [isDark, setIsDark] = useState(() => localStorage.getItem('nv-theme') !== 'light')
  const toggleTheme = () => setIsDark(current => !current)
  const themeLabel = isDark ? 'Switch to light mode' : 'Switch to dark mode'

  useLayoutEffect(() => {
    const mode = isDark ? 'dark' : 'light'
    const background = isDark ? '#0a0a0f' : '#f8fafc'
    document.documentElement.dataset.theme = mode
    document.body.style.backgroundColor = background
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', background)
    localStorage.setItem('nv-theme', mode)
  }, [isDark])

  const [session, setSession] = useState<Session | null>()
  const [signup, setSignup] = useState(false)
  const [githubHelp, setGithubHelp] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<Notice | null>(() => {
    const detail = githubAuthError(new URLSearchParams(location.search))
    return detail ? { title: 'GitHub sign-in', detail } : null
  })
  const retryAt = error?.retryAt
  useEffect(() => {
    if (!retryAt) return
    const timer = window.setTimeout(() => setError(null), Math.max(0, retryAt - Date.now()))
    return () => window.clearTimeout(timer)
  }, [retryAt])

  useEffect(() => {
    const controller = new AbortController()
    fetch('/api/auth/me', { signal: controller.signal, cache: 'no-store' })
      .then(response => {
        if (!response.ok) throw new Error()
        return response.json()
      })
      .then(data => {
        if (typeof data?.authenticated !== 'boolean') throw new Error()
        if (!controller.signal.aborted) setSession(data)
      })
      .catch(() => {
        if (!controller.signal.aborted) setSession(null)
      })
    return () => controller.abort()
  }, [])

  async function submit(values: Credentials) {
    if (busy || retryAt) return
    setBusy(true)
    setError(null)
    try {
      const response = await fetch(signup ? '/api/auth/register' : '/api/auth/login', {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(values),
      })
      const data = await response.json().catch(() => null)
      if (response.ok && data?.ok) {
        history.replaceState(null, '', '/' + location.hash)
        location.reload()
      } else setError(authNotice(response.status, typeof data?.error === 'string' ? data.error : '', signup, response.headers.get('Retry-After')))
    } catch {
      setError({ title: 'Connection interrupted', detail: 'Check your internet connection and try again.' })
    } finally {
      setBusy(false)
    }
  }

  if (!session) {
    return <ConfigProvider theme={{ algorithm: isDark ? theme.darkAlgorithm : theme.defaultAlgorithm }}>
      <main style={{ display: 'grid', placeItems: 'center', minHeight: '100dvh' }}>
        {session === undefined
          ? <PageLoader size="screen" label="Checking session" />
          : <Alert type="error" title="Unable to check your session."
              action={<Button onClick={() => location.reload()}>Retry</Button>} />}
      </main>
    </ConfigProvider>
  }
  if (session.authenticated) {
    const u = session.user
    const admin = u?.userId === 'admin' && u.tenantId === 'default' && u.role === 'owner'
    return <App account={u?.userId || 'local'} isDark={isDark} toggleTheme={toggleTheme} admin={admin}
      email={u?.email} role={u?.role} workspace={session.workspaceName}
      emailPreferences={!!u?.email?.includes('@') && u.role !== 'demo'} />
  }
  return (
    <ConfigProvider theme={{ algorithm: isDark ? theme.darkAlgorithm : theme.defaultAlgorithm, token: {
      colorPrimary: isDark ? '#998fff' : '#5946dc',
      colorBgContainer: isDark ? '#181a24' : '#ffffff',
      colorBorder: isDark ? '#393c50' : '#cfd4e1',
      borderRadius: 10, controlHeightLG: 46, fontSizeLG: 15,
    } }}>
      <main className="access">
        <section aria-labelledby="access-title">
          <div className="access-header">
            <div className="access-brand">
              <img ref={animateBrand} src="/favicon.svg" width="34" height="34" alt="" />
              NanoVercel
            </div>
            <Button aria-label={themeLabel} title={themeLabel} onClick={toggleTheme}
              icon={isDark ? <SunOutlined /> : <MoonOutlined />} />
          </div>
          <h1 id="access-title">{signup ? 'Create your account' : 'Welcome back'}</h1>
          <p>{signup ? 'Start with a new workspace for your projects.' : 'Sign in to your NanoVercel workspace.'}</p>
          {error && <AccessNotice notice={error} dismiss={() => setError(null)} />}
          {signup && !session.registrationEnabled ?
              <Alert type="info" showIcon title="Sign-up is closed" description="Contact your server administrator to request access." />
            : (
            <div key={signup ? 'register' : 'login'} ref={animateAccess}>
              <Form<Credentials> layout="vertical" size="large"
                onValuesChange={() => { if (error && !retryAt) setError(null) }}
                onFinish={submit} requiredMark={false} disabled={busy}>
                {signup ? <>
                  <Form.Item label="Email address" name="email" rules={[{ required: true, type: 'email', message: 'Enter a valid email address.' }]}>
                    <Input autoComplete="email" type="email" prefix={<MailOutlined />} placeholder="you@example.com" />
                  </Form.Item>
                  <Form.Item label="Workspace name (optional)" name="workspaceName">
                    <Input autoComplete="organization" maxLength={80} placeholder="My workspace" />
                  </Form.Item>
                </> :
                  <Form.Item label="Username or email" name="username" rules={[{ required: true, whitespace: true, message: 'Enter your username or email.' }]}>
                    <Input autoComplete="username" prefix={<UserOutlined />} placeholder="Username or email" />
                  </Form.Item>}
                <Form.Item label="Password" name="password" rules={[
                  { required: true, message: 'Enter your password.' },
                  ...(signup ? [{ min: 12, message: 'Use at least 12 characters.' }] : []),
                ]}>
                  <Input.Password autoComplete={signup ? 'new-password' : 'current-password'} prefix={<LockOutlined />}
                    placeholder={signup ? 'At least 12 characters' : 'Enter your password'} />
                </Form.Item>
                {signup && <Form.Item name="marketingOptIn" valuePropName="checked">
                  <Checkbox>{marketingLabel}</Checkbox>
                </Form.Item>}
                <Button className="access-submit" type="primary" htmlType="submit" block loading={busy} disabled={!!retryAt}>
                  {signup ? 'Create account' : 'Sign in'} <ArrowRightOutlined />
                </Button>
                <Divider plain>or</Divider>
                <Button block className="access-github" icon={<GithubOutlined />} htmlType="button"
                  href={session.githubEnabled ? '/api/auth/github' : undefined}
                  onClick={session.githubEnabled ? undefined : () => setGithubHelp(true)}>
                  {signup ? 'Sign up with GitHub' : 'Sign in with GitHub'}
                </Button>
                {githubHelp && <div className="access-help" role="status">
                  GitHub sign-in needs OAuth setup by the server administrator.
                  {signup ? ' Use email to create your workspace.' : ' Use your password to sign in.'}
                </div>}
              </Form>
            </div>
          )}
          {session && <div className="access-switch">
            {signup ? 'Already have an account?' : 'New to NanoVercel?'}{' '}
            <button type="button" disabled={busy}
              onClick={() => { setSignup(!signup); setError(null); setGithubHelp(false) }}>
              {signup ? 'Sign in' : 'Sign up'}
            </button>
          </div>}
        </section>
      </main>
    </ConfigProvider>
  )
}
