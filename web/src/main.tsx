import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './app/App'
import { applyTheme, readThemeMode } from './theme'
import './styles/boot.css'
import './styles/files.css'
import './styles/composer.css'

// Тему применяем до первого рендера: не мигаем чужой палитрой.
applyTheme(readThemeMode())

const container = document.getElementById('root')
if (!container) throw new Error('Не найден #root')

createRoot(container).render(
  <StrictMode>
    <App />
  </StrictMode>
)
