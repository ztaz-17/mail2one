// Тонкий HTTP-клиент. Пока только health и version, дальше здесь появятся
// команды и события, но без прямой работы с базой.
const API_BASE = import.meta.env.BASE_URL + 'api/v1'

export interface Health {
  status: string
  mode: string
}

export interface Version {
  name: string
  version: string
  go: string
}

async function getJSON<T>(path: string): Promise<T> {
  const response = await fetch(API_BASE + path, {
    credentials: 'same-origin',
    headers: { Accept: 'application/json' }
  })
  if (!response.ok) {
    throw new Error('HTTP ' + response.status)
  }
  return (await response.json()) as T
}

export const api = {
  health: () => getJSON<Health>('/health'),
  version: () => getJSON<Version>('/version')
}
