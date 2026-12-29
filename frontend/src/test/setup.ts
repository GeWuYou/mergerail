import '@testing-library/jest-dom/vitest'
import '@gewuyou/gkit-ui/tokens.css'
import '@/styles/tokens.css'
import { registerLocaleMessages } from '@/locales'
import { en } from '@/locales/en'
import { zhCN } from '@/locales/zh-CN'

registerLocaleMessages('en', en)
registerLocaleMessages('zh-CN', zhCN)
