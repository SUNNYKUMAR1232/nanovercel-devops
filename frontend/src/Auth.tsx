import { PageLoader } from './components/PageLoader'
import { marketingLabel } from './components/AdminUsers'
import { animateBrand, animateAccess } from './pageMotion'
import { useEffect, useLayoutEffect, useState } from 'react'
import { Alert, Button, Checkbox, ConfigProvider, Divider, Form, Input, theme } from 'antd'
import { ArrowRightOutlined, GithubOutlined, LockOutlined, MailOutlined, MoonOutlined, SunOutlined, UserOutlined } from '@ant-design/icons'
import App from './App'
import './auth.css'

type Session = { user?: { userId: string; tenantId: string; role: string; email: string }; workspaceName?: string; authenticated: boolean; githubEnabled: boolean; registrationEnabled: boolean }
type Credentials = { marketingOptIn?: boolean; username?: string; email?: string; password: string; workspaceName?: string }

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
  const [error, setError] = useState(new URLSearchParams(location.search).get('login') === 'failed'
    ? 'GitHub sign-in failed. Check your account and try again.' : '')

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
    if (busy) return
    setBusy(true)
    setError('')
    try {
      const response = await fetch(signup ? '/api/auth/register' : '/api/auth/login', {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(values),
      })
      const data = await response.json()
      if (response.ok && data.ok) {
        history.replaceState(null, '', '/' + location.hash)
        location.reload()
      } else setError(data.error || 'Please check your details and try again.')
    } catch {
      setError('Unable to reach NanoVercel. Please try again.')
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
          {error && <Alert role="alert" type="error" showIcon title={error} />}
          {signup && !session.registrationEnabled ?
              <Alert type="info" showIcon title="Sign-up is closed" description="Contact your server administrator to request access." />
            : (
            <div key={signup ? 'register' : 'login'} ref={animateAccess}>
              <Form<Credentials> layout="vertical" size="large"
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
                <Button className="access-submit" type="primary" htmlType="submit" block loading={busy}>
                  {signup ? 'Create account' : 'Sign in'} <ArrowRightOutlined />
                </Button>
                <Divider plain>or</Divider>
                <Button block className="access-github" icon={<GithubOutlined />} htmlType="button"
                  href={session.githubEnabled ? '/api/auth/github' : undefined}
                  onClick={session.githubEnabled ? undefined : () => setGithubHelp(true)}>
                  {signup ? 'Sign up with GitHub' : 'Sign in with GitHub'}
                </Button>
                {session.githubEnabled && <div className="access-help">
                  GitHub will request read and write access to public and private repositories, including webhooks.
                  Already use a password? Sign in first and link GitHub in Settings.
                </div>}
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
              onClick={() => { setSignup(!signup); setError(''); setGithubHelp(false) }}>
              {signup ? 'Sign in' : 'Sign up'}
            </button>
          </div>}
        </section>
      </main>
    </ConfigProvider>
  )
}
