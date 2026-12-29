import { ApiError, createApiError, resolveApiErrorMessage, type ApiErrorDetail } from '@gewuyou/gkit-ui/platform'

export { ApiError, resolveApiErrorMessage, type ApiErrorDetail }

export async function parseResponse<T>(res: Response): Promise<T> {
  if (!res.ok) {
    throw await createApiError(res)
  }
  const text = await res.text()
  if (!text) return null as T
  try {
    return JSON.parse(text) as T
  } catch {
    throw new SyntaxError('Unexpected non-JSON response')
  }
}
