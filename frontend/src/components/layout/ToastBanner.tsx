import { AppToastBanner, type ToastMessage } from '@gewuyou/gkit-ui'

interface ToastBannerProps {
  toast: ToastMessage | null
  onDismiss: () => void
}

export function ToastBanner({ toast, onDismiss }: ToastBannerProps) {
  return <AppToastBanner toast={toast} onDismiss={onDismiss} />
}
