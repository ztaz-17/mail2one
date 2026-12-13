import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './app/App'
import { applyTheme, readThemeMode } from './theme'
import { applyDensity, readDensity } from './lib/preferences'
import './theme/fonts.css'
import './theme/tokens.css'
import './theme/light.css'
import './theme/dark.css'
import './styles/base.css'

// Тему применяем до первого рендера: не мигаем чужой палитрой.
applyTheme(readThemeMode())
applyDensity(readDensity())

const container = document.getElementById('root')
if (!container) throw new Error('Не найден #root')

createRoot(container).render(
  <StrictMode>
    <App />
  </StrictMode>
)
