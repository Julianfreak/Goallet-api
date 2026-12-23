import { useCallback, useEffect, useMemo, useState } from 'react'
import type { FormEvent } from 'react'
import { ApiError, apiRequest } from './api'
import type { AuthResponse, Cuenta, Movimiento } from './api'
import { Icon } from './icons'
import './App.css'

type ModalMode = 'create' | 'deposit' | 'withdraw' | 'transfer' | 'edit' | 'delete' | null
type ActiveView = 'summary' | 'accounts' | 'activity' | 'settings'
type StatementPeriod = 'month' | 'year' | 'custom'

const TOKEN_KEY = 'goallet_token'
const LAST_ACTIVITY_KEY = 'goallet_last_activity'
const SESSION_HEARTBEAT_INTERVAL_MS = 30_000
const IDLE_TIMEOUT_MS = 5 * 60 * 1000
const HIDE_BALANCES_KEY = 'goallet_hide_balances'
const DARK_MODE_KEY = 'goallet_dark_mode'
const CURRENT_YEAR = new Date().getFullYear()
const MOVEMENT_PAGE_SIZE = 500
const statementNumberFormatter = new Intl.NumberFormat('es-CO', {
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})
const statementDateFormatter = new Intl.DateTimeFormat('es-CO', {
  dateStyle: 'short',
  timeStyle: 'short',
})

function formatStatementAmount(value: number) {
  return `${statementNumberFormatter.format(value)} COP`
}

function dateBoundary(value: string, endOfDay = false) {
  const [year, month, day] = value.split('-').map(Number)
  return new Date(
    year,
    month - 1,
    day,
    endOfDay ? 23 : 0,
    endOfDay ? 59 : 0,
    endOfDay ? 59 : 0,
    endOfDay ? 999 : 0,
  ).toISOString()
}

function formatCurrency(value: number, hidden = false) {
  if (hidden) return '••••••'
  return new Intl.NumberFormat('es-CO', {
    style: 'currency',
    currency: 'COP',
    maximumFractionDigits: 0,
  }).format(value)
}

function formatDate(value: string) {
  return new Intl.DateTimeFormat('es-CO', {
    day: '2-digit',
    month: 'short',
    year: 'numeric',
  }).format(new Date(value))
}

function App() {
  const [token, setToken] = useState(() => localStorage.getItem(TOKEN_KEY) ?? '')
  const [accounts, setAccounts] = useState<Cuenta[]>([])
  const [movements, setMovements] = useState<Movimiento[]>([])
  const [selectedId, setSelectedId] = useState('')
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [toast, setToast] = useState('')
  const [modal, setModal] = useState<ModalMode>(null)
  const [mobileMenu, setMobileMenu] = useState(false)
  const [activeView, setActiveView] = useState<ActiveView>('summary')
  const [statementPeriod, setStatementPeriod] = useState<StatementPeriod>('month')
  const [statementMonth, setStatementMonth] = useState(() => {
    const now = new Date()
    return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}`
  })
  const [statementYear, setStatementYear] = useState(() => String(new Date().getFullYear()))
  const [statementStart, setStatementStart] = useState('')
  const [statementEnd, setStatementEnd] = useState('')
  const [statementLoading, setStatementLoading] = useState(false)
  const [hideBalances, setHideBalances] = useState(
    () => localStorage.getItem(HIDE_BALANCES_KEY) === 'true',
  )
  const [darkMode, setDarkMode] = useState(
    () => localStorage.getItem(DARK_MODE_KEY) === 'true',
  )

  const logout = useCallback(() => {
    const activeToken = localStorage.getItem(TOKEN_KEY)
    localStorage.removeItem(TOKEN_KEY)
    localStorage.removeItem(LAST_ACTIVITY_KEY)
    setToken('')
    setAccounts([])
    setMovements([])
    setSelectedId('')
    if (activeToken) {
      void apiRequest<null>('/auth/logout', activeToken, { method: 'POST' }).catch((requestError) => {
        if (requestError instanceof ApiError && requestError.status === 401) return
        if (!localStorage.getItem(TOKEN_KEY)) {
          setError('No se pudo confirmar el cierre de sesión en el servidor.')
        }
      })
    }
  }, [])

  function handleUnauthorized(requestError: unknown) {
    if (!(requestError instanceof ApiError) || requestError.status !== 401) return false
    logout()
    setError('La sesión expiró o fue revocada. Inicia sesión nuevamente.')
    return true
  }

  useEffect(() => {
    document.documentElement.dataset.theme = darkMode ? 'dark' : 'light'
    document.querySelector('meta[name="theme-color"]')?.setAttribute(
      'content',
      darkMode ? '#101916' : '#073f31',
    )
  }, [darkMode])

  useEffect(() => {
    if (window.location.pathname === '/auth/callback') {
      const params = new URLSearchParams(window.location.hash.slice(1))
      const callbackToken = params.get('token')
      if (callbackToken) {
        localStorage.setItem(TOKEN_KEY, callbackToken)
        setToken(callbackToken)
      } else {
        setError('No se recibió un token válido de Google.')
      }
      window.history.replaceState({}, '', '/')
    }
  }, [])

  useEffect(() => {
    if (!token) return

    let timeoutId = 0
    let lastActivityRecordedAt = 0
    const getLastActivity = () => {
      const storedActivity = localStorage.getItem(LAST_ACTIVITY_KEY)
      const timestamp = storedActivity === null ? Date.now() : Number(storedActivity)
      return Number.isFinite(timestamp) ? timestamp : Date.now()
    }
    const scheduleLogout = () => {
      window.clearTimeout(timeoutId)
      const remaining = IDLE_TIMEOUT_MS - (Date.now() - getLastActivity())
      if (remaining <= 0) {
        logout()
        setError('Tu sesión se cerró tras 5 minutos de inactividad. Inicia sesión para continuar.')
        return
      }
      timeoutId = window.setTimeout(scheduleLogout, remaining)
    }
    const recordActivity = () => {
      const now = Date.now()
      if (now - lastActivityRecordedAt < 1000) return
      lastActivityRecordedAt = now
      localStorage.setItem(LAST_ACTIVITY_KEY, String(now))
      scheduleLogout()
    }
    const handleStorage = (event: StorageEvent) => {
      if (event.key === LAST_ACTIVITY_KEY) {
        scheduleLogout()
      } else if (event.key === TOKEN_KEY && event.newValue === null) {
        logout()
        setError('La sesión se cerró en otra pestaña.')
      }
    }
    const sendHeartbeat = async () => {
      const lastActivity = Number(localStorage.getItem(LAST_ACTIVITY_KEY))
      if (!Number.isFinite(lastActivity) ||
        Date.now() - lastActivity > SESSION_HEARTBEAT_INTERVAL_MS + 5_000) return

      try {
        await apiRequest<null>('/auth/activity', token, { method: 'POST' })
      } catch (requestError) {
        if (requestError instanceof ApiError && requestError.status === 401) {
          logout()
          setError('La sesión expiró o fue revocada. Inicia sesión nuevamente.')
          return
        }
        setError(requestError instanceof Error ? requestError.message : 'No se pudo validar la sesión.')
      }
    }

    if (localStorage.getItem(LAST_ACTIVITY_KEY) === null) {
      localStorage.setItem(LAST_ACTIVITY_KEY, String(Date.now()))
    }
    scheduleLogout()
    const heartbeatInterval = window.setInterval(() => {
      void sendHeartbeat()
    }, SESSION_HEARTBEAT_INTERVAL_MS)
    window.addEventListener('pointerdown', recordActivity)
    window.addEventListener('pointermove', recordActivity, { passive: true })
    window.addEventListener('touchstart', recordActivity, { passive: true })
    window.addEventListener('keydown', recordActivity)
    window.addEventListener('scroll', recordActivity, { passive: true })
    window.addEventListener('storage', handleStorage)

    return () => {
      window.clearTimeout(timeoutId)
      window.clearInterval(heartbeatInterval)
      window.removeEventListener('pointerdown', recordActivity)
      window.removeEventListener('pointermove', recordActivity)
      window.removeEventListener('touchstart', recordActivity)
      window.removeEventListener('keydown', recordActivity)
      window.removeEventListener('scroll', recordActivity)
      window.removeEventListener('storage', handleStorage)
    }
  }, [token, logout])

  useEffect(() => {
    if (!token) return
    void loadAccounts()
  }, [token])

  useEffect(() => {
    if (!selectedId || !token) {
      setMovements([])
      return
    }
    void loadMovements(selectedId)
  }, [selectedId, token])

  useEffect(() => {
    if (!toast) return
    const timeout = window.setTimeout(() => setToast(''), 3500)
    return () => window.clearTimeout(timeout)
  }, [toast])

  const selectedAccount = useMemo(
    () => accounts.find((account) => account.id === selectedId),
    [accounts, selectedId],
  )

  const totalBalance = accounts.reduce((total, account) => total + account.saldo, 0)

  async function loadAccounts() {
    setLoading(true)
    setError('')
    try {
      const data = await apiRequest<Cuenta[]>('/cuentas', token)
      setAccounts(data)
      setSelectedId((current) => current || data[0]?.id || '')
    } catch (requestError) {
      const message = requestError instanceof Error ? requestError.message : 'No se pudieron cargar las cuentas.'
      if (!handleUnauthorized(requestError)) setError(message)
    } finally {
      setLoading(false)
    }
  }

  async function loadMovements(accountId: string) {
    try {
      const data = await apiRequest<{ data: Movimiento[] }>(
        `/cuentas/${accountId}/movimientos?limit=8`,
        token,
      )
      setMovements(data.data)
    } catch (requestError) {
      setMovements([])
      handleUnauthorized(requestError)
    }
  }

  async function downloadStatement() {
    if (!selectedId) return

    let startDate: string
    let endDate: string
    if (statementPeriod === 'month') {
      if (!/^\d{4}-\d{2}$/.test(statementMonth)) {
        setError('Selecciona un mes válido para el extracto.')
        return
      }
      const [year, month] = statementMonth.split('-').map(Number)
      if (year < 1900 || month < 1 || month > 12) {
        setError('Selecciona un mes válido para el extracto.')
        return
      }
      startDate = `${statementMonth}-01`
      endDate = new Date(Date.UTC(year, month, 0)).toISOString().slice(0, 10)
    } else if (statementPeriod === 'year') {
      const year = Number(statementYear)
      if (!/^\d{4}$/.test(statementYear) || year < 1900 || year > CURRENT_YEAR) {
        setError('Selecciona un año válido para el extracto.')
        return
      }
      startDate = `${statementYear}-01-01`
      endDate = `${statementYear}-12-31`
    } else {
      if (!statementStart || !statementEnd) {
        setError('Selecciona las fechas inicial y final del extracto.')
        return
      }
      if (statementStart > statementEnd) {
        setError('La fecha inicial no puede ser posterior a la fecha final.')
        return
      }
      if (Number(statementStart.slice(0, 4)) < 1900 || Number(statementEnd.slice(0, 4)) < 1900) {
        setError('El rango debe comenzar en el año 1900 o posterior.')
        return
      }
      startDate = statementStart
      endDate = statementEnd
    }

    const start = dateBoundary(startDate)
    const end = dateBoundary(endDate, true)
    setStatementLoading(true)
    setError('')
    try {
      const movementsInPeriod: Movimiento[] = []
      let page = 1
      while (true) {
        const query = new URLSearchParams({
          fecha_inicio: start,
          fecha_fin: end,
          limit: String(MOVEMENT_PAGE_SIZE),
          page: String(page),
        })
        const result = await apiRequest<{ data: Movimiento[] }>(
          `/cuentas/${selectedId}/movimientos?${query.toString()}`,
          token,
        )
        movementsInPeriod.push(...result.data)
        if (result.data.length < MOVEMENT_PAGE_SIZE) break
        page += 1
      }

      if (movementsInPeriod.length === 0) {
        setError('No hay movimientos para el período seleccionado.')
        return
      }

      movementsInPeriod.sort(
        (a, b) =>
          new Date(a.created_at).getTime() - new Date(b.created_at).getTime() ||
          a.id.localeCompare(b.id),
      )
      let incomeCents = 0
      let expenseCents = 0
      for (const movement of movementsInPeriod) {
        const amountCents = Math.round(movement.monto * 100)
        if (movement.tipo === 'DEPOSITO' || movement.tipo === 'TRANSFERENCIA_RECIBIDA') {
          incomeCents += amountCents
        } else {
          expenseCents += amountCents
        }
      }

      const openingBalance = movementsInPeriod[0].saldo_anterior
      const closingBalance = movementsInPeriod[movementsInPeriod.length - 1].saldo_nuevo
      const [{ jsPDF }, { default: autoTable }] = await Promise.all([
        import('jspdf'),
        import('jspdf-autotable'),
      ])
      const pdf = new jsPDF({ orientation: 'landscape', unit: 'mm', format: 'letter' })
      const pageWidth = pdf.internal.pageSize.getWidth()
      const pageHeight = pdf.internal.pageSize.getHeight()
      pdf.setProperties({
        title: `Extracto Goallet - ${selectedId}`,
        subject: `Movimientos del ${startDate} al ${endDate}`,
      })
      pdf.setFont('helvetica', 'bold')
      pdf.setFontSize(16)
      pdf.text('Extracto Goallet', 14, 18)
      pdf.setFont('helvetica', 'normal')
      pdf.setFontSize(9)
      pdf.text(`Cuenta: ${selectedAccount?.titular ?? selectedId} (${selectedId})`, 14, 27)
      pdf.text(`Período: ${startDate} - ${endDate}`, 14, 33)
      pdf.text(`Saldo inicial: ${formatStatementAmount(openingBalance)}`, 14, 41)
      pdf.text(`Saldo final: ${formatStatementAmount(closingBalance)}`, 105, 41)
      pdf.text(`Total ingresos: ${formatStatementAmount(incomeCents / 100)}`, 196, 41)
      pdf.text(`Total egresos: ${formatStatementAmount(expenseCents / 100)}`, 14, 48)
      autoTable(pdf, {
        startY: 54,
        margin: { left: 14, right: 14, bottom: 16 },
        head: [['Fecha', 'Tipo', 'Monto', 'Saldo anterior', 'Saldo nuevo']],
        body: movementsInPeriod.map((movement) => [
          statementDateFormatter.format(new Date(movement.created_at)),
          movement.tipo.replaceAll('_', ' '),
          formatStatementAmount(movement.monto),
          formatStatementAmount(movement.saldo_anterior),
          formatStatementAmount(movement.saldo_nuevo),
        ]),
        styles: { font: 'helvetica', fontSize: 8, cellPadding: 2 },
        headStyles: { fillColor: [7, 63, 49] },
        alternateRowStyles: { fillColor: [241, 246, 243] },
        columnStyles: {
          0: { cellWidth: 42 },
          1: { cellWidth: 48 },
          2: { cellWidth: 48, halign: 'right' },
          3: { cellWidth: 56, halign: 'right' },
          4: { cellWidth: 56, halign: 'right' },
        },
      })
      const pageCount = pdf.getNumberOfPages()
      for (let page = 1; page <= pageCount; page += 1) {
        pdf.setPage(page)
        pdf.setFontSize(8)
        pdf.text(`Página ${page} de ${pageCount}`, pageWidth - 14, pageHeight - 8, { align: 'right' })
      }
      pdf.save(`extracto-${selectedId}-${startDate}-a-${endDate}.pdf`)
      setToast('Extracto PDF descargado.')
    } catch (requestError) {
      if (!handleUnauthorized(requestError)) {
        setError(requestError instanceof Error ? requestError.message : 'No se pudo descargar el extracto.')
      }
    } finally {
      setStatementLoading(false)
    }
  }

  async function loginWithCredentials(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    setLoading(true)
    setError('')
    try {
      const response = await apiRequest<AuthResponse>('/auth/token', '', {
        method: 'POST',
        body: {
          usuario: String(form.get('usuario') ?? ''),
          password: String(form.get('password') ?? ''),
        },
      })
      localStorage.setItem(TOKEN_KEY, response.token)
      setToken(response.token)
    } catch (requestError) {
      setError(requestError instanceof Error ? requestError.message : 'No fue posible iniciar sesión.')
    } finally {
      setLoading(false)
    }
  }

  function loginWithGoogle() {
    window.location.assign('/api/v1/auth/google/login')
  }

  function navigateToView(view: ActiveView) {
    setActiveView(view)
    setMobileMenu(false)
  }

  async function submitOperation(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const holder = String(form.get('holder') ?? '').trim()
    const amount = Number(form.get('amount'))
    const destination = String(form.get('destination') ?? '').trim()
    setLoading(true)
    setError('')

    try {
      if (modal === 'create') {
        await apiRequest<Cuenta>('/cuentas', token, {
          method: 'POST',
          body: { titular: holder, saldo_inicial: amount || 0 },
        })
        setToast('Cuenta creada correctamente')
      } else if (modal === 'edit' && selectedAccount) {
        await apiRequest<Cuenta>(`/cuentas/${selectedAccount.id}`, token, {
          method: 'PUT',
          body: { nuevo_titular: holder },
        })
        setToast('Titular actualizado')
      } else if (modal === 'deposit' && selectedAccount) {
        await apiRequest(`/cuentas/${selectedAccount.id}/depositar`, token, {
          method: 'POST',
          body: { monto: amount },
          idempotent: true,
        })
        setToast('Depósito realizado')
      } else if (modal === 'withdraw' && selectedAccount) {
        await apiRequest(`/cuentas/${selectedAccount.id}/retirar`, token, {
          method: 'POST',
          body: { monto: amount },
          idempotent: true,
        })
        setToast('Retiro realizado')
      } else if (modal === 'transfer' && selectedAccount) {
        await apiRequest(`/cuentas/${selectedAccount.id}/transferir`, token, {
          method: 'POST',
          body: { cuenta_destino_id: destination, monto: amount },
          idempotent: true,
        })
        setToast('Transferencia completada')
      }
      setModal(null)
      await loadAccounts()
      if (selectedId) await loadMovements(selectedId)
    } catch (requestError) {
      if (!handleUnauthorized(requestError)) {
        setError(requestError instanceof Error ? requestError.message : 'No se pudo completar la operación.')
      }
    } finally {
      setLoading(false)
    }
  }

  async function deleteAccount() {
    if (!selectedAccount) return
    setLoading(true)
    setError('')
    try {
      await apiRequest(`/cuentas/${selectedAccount.id}`, token, { method: 'DELETE' })
      setToast('Cuenta eliminada')
      setModal(null)
      setSelectedId('')
      await loadAccounts()
    } catch (requestError) {
      if (!handleUnauthorized(requestError)) {
        setError(requestError instanceof Error ? requestError.message : 'No se pudo eliminar la cuenta.')
      }
    } finally {
      setLoading(false)
    }
  }

  if (!token) {
    return (
      <main className="login-page">
        <section className="login-brand">
          <div className="brand-mark"><Icon name="wallet" /></div>
          <p className="eyebrow">BILLETERA DIGITAL</p>
          <h1>Tu dinero,<br /><span>simple y seguro.</span></h1>
          <p className="login-copy">Gestiona cuentas, movimientos y transferencias desde una experiencia clara, rápida y pensada para todos tus dispositivos.</p>
          <div className="trust-row">
            <span><Icon name="check" /> Datos protegidos</span>
            <span><Icon name="check" /> Operaciones seguras</span>
          </div>
        </section>
        <section className="login-panel">
          <div className="login-card">
            <div className="mobile-brand"><div className="brand-mark"><Icon name="wallet" /></div><strong>Goallet</strong></div>
            <p className="eyebrow">BIENVENIDO</p>
            <h2>Inicia sesión</h2>
            <p>Accede a tu panel financiero para comenzar.</p>
            {error && <div className="alert">{error}</div>}
            <form onSubmit={loginWithCredentials}>
              <label>Usuario<input name="usuario" autoComplete="username" required placeholder="Ingresa tu usuario" /></label>
              <label>Contraseña<input name="password" type="password" autoComplete="current-password" required placeholder="Ingresa tu contraseña" /></label>
              <button className="primary-button login-submit" type="submit" disabled={loading}>
                {loading ? 'Ingresando...' : 'Entrar al panel'}
              </button>
            </form>
            <div className="divider"><span>o continúa con</span></div>
            <button className="google-button" type="button" onClick={loginWithGoogle}>
              <Icon name="google" /> Continuar con Google
            </button>
            <small>Las credenciales se configuran previamente en el entorno del servidor.</small>
          </div>
        </section>
      </main>
    )
  }

  return (
    <div className="app-shell">
      <aside className={mobileMenu ? 'sidebar open' : 'sidebar'}>
        <div className="brand"><div className="brand-mark"><Icon name="wallet" /></div><strong>Goallet</strong></div>
        <nav aria-label="Navegación principal">
          <button className={activeView === 'summary' ? 'nav-item active' : 'nav-item'} type="button" aria-current={activeView === 'summary' ? 'page' : undefined} onClick={() => navigateToView('summary')}><Icon name="dashboard" />Resumen</button>
          <button className={activeView === 'accounts' ? 'nav-item active' : 'nav-item'} type="button" aria-current={activeView === 'accounts' ? 'page' : undefined} onClick={() => navigateToView('accounts')}><Icon name="accounts" />Cuentas</button>
          <button className={activeView === 'activity' ? 'nav-item active' : 'nav-item'} type="button" aria-current={activeView === 'activity' ? 'page' : undefined} onClick={() => navigateToView('activity')}><Icon name="activity" />Actividad</button>
        </nav>
        <div className="sidebar-bottom">
          <button className={activeView === 'settings' ? 'nav-item active' : 'nav-item'} type="button" aria-current={activeView === 'settings' ? 'page' : undefined} onClick={() => navigateToView('settings')}><Icon name="settings" />Configuración</button>
          <button className="nav-item logout" type="button" onClick={logout}><Icon name="logout" />Cerrar sesión</button>
        </div>
      </aside>
      {mobileMenu && <button className="sidebar-backdrop" aria-label="Cerrar menú" onClick={() => setMobileMenu(false)} />}

      <main className="main-content">
        <header className="topbar">
          <button className="menu-button" type="button" aria-label="Abrir menú" onClick={() => setMobileMenu(true)}><Icon name="menu" /></button>
          <div>
            <p className="eyebrow">PANEL FINANCIERO</p>
            <h1>{activeView === 'settings' ? 'Configuración' : activeView === 'accounts' ? 'Cuentas' : activeView === 'activity' ? 'Actividad' : 'Hola, bienvenido de vuelta'}</h1>
          </div>
          <button className="avatar" type="button" aria-label="Perfil">GO</button>
        </header>

        {error && <div className="alert dashboard-alert">{error}<button type="button" onClick={() => setError('')}><Icon name="close" /></button></div>}

        {activeView === 'settings' ? (
          <section className="settings-page">
            <div className="section-heading">
              <div><p className="eyebrow">PREFERENCIAS</p><h2>Privacidad y seguridad</h2></div>
            </div>
            <article className="settings-card">
              <label className="settings-option">
                <span><strong>Ocultar saldos</strong><small>Oculta los importes de cuentas y movimientos en el panel.</small><small>La preferencia se guarda en este dispositivo.</small></span>
                <input
                  type="checkbox"
                  checked={hideBalances}
                  onChange={(event) => {
                    const checked = event.currentTarget.checked
                    setHideBalances(checked)
                    localStorage.setItem(HIDE_BALANCES_KEY, String(checked))
                  }}
                  aria-label="Ocultar saldos"
                />
              </label>
              <label className="settings-option">
                <span><strong>Modo oscuro</strong><small>Usa una apariencia oscura en toda la aplicación.</small><small>La preferencia se guarda en este dispositivo.</small></span>
                <input
                  type="checkbox"
                  checked={darkMode}
                  onChange={(event) => {
                    const checked = event.currentTarget.checked
                    setDarkMode(checked)
                    localStorage.setItem(DARK_MODE_KEY, String(checked))
                  }}
                  aria-label="Activar modo oscuro"
                />
              </label>
            </article>
            <article className="settings-card session-security-card">
              <div className="settings-option settings-readonly">
                <span><strong>Cierre automático por inactividad</strong><small>La sesión se cierra después de 5 minutos sin actividad.</small></span>
                <span className="session-timeout-badge">5 min</span>
              </div>
            </article>
          </section>
        ) : (
          <>
        {activeView === 'summary' && <section className="summary-grid">
          <article className="summary-card balance-card">
            <div className="summary-icon"><Icon name="wallet" /></div>
            <div><span>Balance total</span><strong>{formatCurrency(totalBalance, hideBalances)}</strong><small>Disponible en todas tus cuentas</small></div>
          </article>
          <article className="summary-card">
            <div className="summary-icon soft"><Icon name="accounts" /></div>
            <div><span>Cuentas activas</span><strong>{accounts.length}</strong><small>{accounts.length === 1 ? 'Cuenta registrada' : 'Cuentas registradas'}</small></div>
          </article>
          <article className="summary-card">
            <div className="summary-icon soft"><Icon name="activity" /></div>
            <div><span>Movimientos recientes</span><strong>{movements.length}</strong><small>Última actividad disponible</small></div>
          </article>
        </section>}

        {activeView === 'accounts' && <section className="accounts-section">
          <div className="section-heading">
            <div><p className="eyebrow">TUS CUENTAS</p><h2>Resumen de billeteras</h2></div>
            <button className="primary-button compact" type="button" onClick={() => setModal('create')}><Icon name="plus" />Nueva cuenta</button>
          </div>
          {loading && accounts.length === 0 ? (
            <div className="empty-state"><span className="spinner" />Cargando cuentas...</div>
          ) : accounts.length === 0 ? (
            <div className="empty-state"><div className="empty-icon"><Icon name="wallet" /></div><h3>Crea tu primera cuenta</h3><p>Empieza a gestionar tu dinero con una billetera nueva.</p><button className="primary-button compact" type="button" onClick={() => setModal('create')}><Icon name="plus" />Crear cuenta</button></div>
          ) : (
            <div className="account-grid">
              {accounts.map((account) => (
                <button className={selectedId === account.id ? 'account-card selected' : 'account-card'} type="button" key={account.id} onClick={() => setSelectedId(account.id)}>
                  <div className="account-card-top"><span className="account-icon"><Icon name="wallet" /></span><span className="account-status">ACTIVA</span></div>
                  <span className="account-name">{account.titular}</span>
                  <strong>{formatCurrency(account.saldo, hideBalances)}</strong>
                  <small>Creada {formatDate(account.created_at)}</small>
                  <span className="account-id">•••• {account.id.slice(-6)}</span>
                </button>
              ))}
            </div>
          )}
        </section>}

        {activeView === 'accounts' && selectedAccount && (
          <section className="account-detail">
            <article className="detail-card">
              <div className="detail-header">
                <div><p className="eyebrow">CUENTA SELECCIONADA</p><h2>{selectedAccount.titular}</h2></div>
                <button className="text-button" type="button" onClick={() => setModal('edit')}>Editar titular</button>
              </div>
              <div className="detail-balance"><span>Saldo disponible</span><strong>{formatCurrency(selectedAccount.saldo, hideBalances)}</strong></div>
              <div className="quick-actions">
                <button type="button" onClick={() => setModal('deposit')}><span><Icon name="arrow-down" /></span><strong>Depositar</strong><small>Añadir fondos</small></button>
                <button type="button" onClick={() => setModal('withdraw')}><span><Icon name="arrow-up" /></span><strong>Retirar</strong><small>Extraer fondos</small></button>
                <button type="button" onClick={() => setModal('transfer')}><span><Icon name="transfer" /></span><strong>Transferir</strong><small>Enviar dinero</small></button>
              </div>
              <button className="delete-link" type="button" onClick={() => setModal('delete')}>Eliminar cuenta</button>
            </article>
          </section>
        )}

        {activeView === 'activity' && (
          <section className="activity-section">
            <div className="section-heading">
              <div><p className="eyebrow">ACTIVIDAD DE LA CUENTA</p><h2>{selectedAccount?.titular ?? 'Movimientos recientes'}</h2></div>
              {selectedAccount && (
                <div className="statement-controls">
                  <label>
                    <span>Período</span>
                    <select
                      value={statementPeriod}
                      onChange={(event) => setStatementPeriod(event.target.value as StatementPeriod)}
                    >
                      <option value="month">Mes</option>
                      <option value="year">Año</option>
                      <option value="custom">Rango personalizado</option>
                    </select>
                  </label>
                  {statementPeriod === 'month' && (
                    <label>
                      <span>Mes</span>
                      <input type="month" min="1900-01" value={statementMonth} onChange={(event) => setStatementMonth(event.target.value)} />
                    </label>
                  )}
                  {statementPeriod === 'year' && (
                    <label>
                      <span>Año</span>
                      <input
                        type="number"
                        min="1900"
                        max={CURRENT_YEAR}
                        value={statementYear}
                        onChange={(event) => setStatementYear(event.target.value)}
                      />
                    </label>
                  )}
                  {statementPeriod === 'custom' && (
                    <>
                      <label>
                        <span>Desde</span>
                        <input type="date" min="1900-01-01" value={statementStart} onChange={(event) => setStatementStart(event.target.value)} />
                      </label>
                      <label>
                        <span>Hasta</span>
                        <input type="date" min="1900-01-01" value={statementEnd} onChange={(event) => setStatementEnd(event.target.value)} />
                      </label>
                    </>
                  )}
                  <button
                    className="primary-button compact"
                    type="button"
                    onClick={() => void downloadStatement()}
                    disabled={statementLoading}
                  >
                    {statementLoading ? 'Preparando...' : 'Descargar PDF'}
                  </button>
                </div>
              )}
            </div>
            {loading && accounts.length === 0 ? (
              <div className="empty-state"><span className="spinner" />Cargando actividad...</div>
            ) : !selectedAccount ? (
              <div className="empty-state"><div className="empty-icon"><Icon name="wallet" /></div><h3>No tienes cuentas todavía</h3><p>Crea una cuenta para consultar su actividad.</p><button className="primary-button compact" type="button" onClick={() => navigateToView('accounts')}><Icon name="accounts" />Ir a cuentas</button></div>
            ) : movements.length === 0 ? (
              <div className="activity-empty">No hay movimientos registrados todavía.</div>
            ) : (
              <div className="movement-list">
                {movements.map((movement) => (
                  <div className="movement" key={movement.id}>
                    <span className={movement.tipo.includes('RETIRO') || movement.tipo.includes('ENVIADA') ? 'movement-icon outgoing' : 'movement-icon'}>
                      <Icon name={movement.tipo.includes('RETIRO') || movement.tipo.includes('ENVIADA') ? 'arrow-up' : 'arrow-down'} />
                    </span>
                    <div><strong>{movement.tipo.replaceAll('_', ' ')}</strong><small>{formatDate(movement.created_at)}</small></div>
                    <div className="movement-amount"><strong>{movement.tipo.includes('RETIRO') || movement.tipo.includes('ENVIADA') ? '-' : '+'}{formatCurrency(movement.monto, hideBalances)}</strong><small>Saldo {formatCurrency(movement.saldo_nuevo, hideBalances)}</small></div>
                  </div>
                ))}
              </div>
            )}
          </section>
        )}
          </>
        )}
      </main>

      {modal && (
        <div className="modal-backdrop" role="presentation" onMouseDown={() => setModal(null)}>
          <section className="modal" role="dialog" aria-modal="true" onMouseDown={(event) => event.stopPropagation()}>
            <button className="modal-close" type="button" aria-label="Cerrar" onClick={() => setModal(null)}><Icon name="close" /></button>
            {modal === 'delete' ? (
              <>
                <div className="modal-icon danger"><Icon name="wallet" /></div>
                <h2>Eliminar cuenta</h2>
                <p>Esta acción eliminará la cuenta de {selectedAccount?.titular}. Solo puedes eliminar cuentas con saldo cero.</p>
                <div className="modal-actions"><button className="secondary-button" type="button" onClick={() => setModal(null)}>Cancelar</button><button className="danger-button" type="button" onClick={deleteAccount} disabled={loading}>{loading ? 'Eliminando...' : 'Eliminar cuenta'}</button></div>
              </>
            ) : (
              <form onSubmit={submitOperation}>
                <div className="modal-icon"><Icon name={modal === 'create' ? 'plus' : modal === 'transfer' ? 'transfer' : modal === 'withdraw' ? 'arrow-up' : modal === 'edit' ? 'settings' : 'arrow-down'} /></div>
                <h2>{modal === 'create' ? 'Crear nueva cuenta' : modal === 'edit' ? 'Editar titular' : modal === 'deposit' ? 'Depositar fondos' : modal === 'withdraw' ? 'Retirar fondos' : 'Transferir fondos'}</h2>
                <p>{modal === 'create' ? 'Registra una nueva billetera.' : modal === 'edit' ? 'Actualiza el nombre asociado a esta cuenta.' : 'Completa los datos de la operación.'}</p>
                {(modal === 'create' || modal === 'edit') && <label>Nombre del titular<input name="holder" required defaultValue={modal === 'edit' ? selectedAccount?.titular : ''} placeholder="Ej. María González" /></label>}
                {modal === 'create' && <label>Saldo inicial<input name="amount" type="number" min="0" step="0.01" defaultValue="0" /></label>}
                {(modal === 'deposit' || modal === 'withdraw' || modal === 'transfer') && <label>Monto<input name="amount" type="number" min="0.01" step="0.01" required placeholder="0" /></label>}
                {modal === 'transfer' && <label>ID de cuenta destino<input name="destination" required placeholder="UUID de la cuenta destino" /></label>}
                <div className="modal-actions"><button className="secondary-button" type="button" onClick={() => setModal(null)}>Cancelar</button><button className="primary-button" type="submit" disabled={loading}>{loading ? 'Procesando...' : 'Confirmar'}</button></div>
              </form>
            )}
          </section>
        </div>
      )}

      {toast && <div className="toast"><span><Icon name="check" /></span>{toast}</div>}
    </div>
  )
}

export default App
