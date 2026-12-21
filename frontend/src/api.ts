export type AuthResponse = {
  token: string
  tipo: string
  exp: string
}

export type Cuenta = {
  id: string
  titular: string
  saldo: number
  created_at: string
}

export type Movimiento = {
  id: string
  cuenta_id: string
  tipo: string
  monto: number
  saldo_anterior: number
  saldo_nuevo: number
  created_at: string
}

type RequestOptions = {
  method?: string
  body?: unknown
  idempotent?: boolean
}

export class ApiError extends Error {
  readonly status: number

  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

export async function apiRequest<T>(
  path: string,
  token: string,
  options: RequestOptions = {},
): Promise<T> {
  const headers = new Headers({ Accept: 'application/json' })

  if (token) {
    headers.set('Authorization', `Bearer ${token}`)
  }

  if (options.body !== undefined) {
    headers.set('Content-Type', 'application/json')
  }

  if (options.idempotent) {
    headers.set('X-Idempotency-Key', crypto.randomUUID())
  }

  const response = await fetch(`/api/v1${path}`, {
    method: options.method ?? 'GET',
    headers,
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
  })

  const data = await response.json().catch(() => null)

  if (!response.ok) {
    const message =
      data && typeof data.error === 'string'
        ? data.error
        : `La solicitud terminó con estado ${response.status}`
    throw new ApiError(message, response.status)
  }

  return data as T
}
