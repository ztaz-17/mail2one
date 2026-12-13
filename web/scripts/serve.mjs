import http from 'node:http'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

// Статический сервер собранного фронтенда. Отдаёт dist/ под /mail2one/,
// ставит CSP и заголовки безопасности. Без зависимостей, только node:http.

const here = path.dirname(fileURLToPath(import.meta.url))
const dist = path.join(here, '..', 'dist')
const base = process.env.MAIL2ONE_BASE_PATH || '/mail2one'
const host = process.env.MAIL2ONE_WEB_HOST || '127.0.0.1'
const port = Number(process.env.MAIL2ONE_WEB_PORT || 5174)

const CSP = [
  "default-src 'self'",
  "script-src 'self'",
  "style-src 'self' 'unsafe-inline'",
  "img-src 'self' data: https:",
  "font-src 'self'",
  "connect-src 'self'",
  "object-src 'none'",
  "base-uri 'none'",
  "form-action 'self'",
  "frame-ancestors 'none'"
].join('; ')

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.gif': 'image/gif',
  '.webp': 'image/webp',
  '.ico': 'image/x-icon',
  '.woff2': 'font/woff2',
  '.txt': 'text/plain; charset=utf-8'
}

function send(res, status, body, headers = {}) {
  res.writeHead(status, {
    'X-Content-Type-Options': 'nosniff',
    'Referrer-Policy': 'no-referrer',
    'X-Frame-Options': 'DENY',
    'Permissions-Policy': 'camera=(), microphone=(), geolocation=()',
    'Content-Security-Policy': CSP,
    ...headers
  })
  res.end(body)
}

const server = http.createServer((req, res) => {
  if (req.method !== 'GET' && req.method !== 'HEAD') {
    send(res, 405, 'method not allowed')
    return
  }
  const rawPath = decodeURIComponent(new URL(req.url, 'http://local').pathname)
  if (rawPath !== base && !rawPath.startsWith(base + '/')) {
    send(res, 404, 'not found')
    return
  }
  let relative = rawPath.slice(base.length)
  if (relative === '' || relative === '/') relative = '/index.html'

  const normalized = path.normalize(relative).replace(/^(\.\.[/\\])+/, '')
  const filePath = path.join(dist, normalized)
  if (!filePath.startsWith(dist + path.sep) && filePath !== path.join(dist, 'index.html')) {
    send(res, 403, 'forbidden')
    return
  }

  fs.stat(filePath, (err, stat) => {
    if (err || !stat.isFile()) {
      // Для адресов без расширения отдаём приложение: маршруты живут в React.
      if (!path.extname(relative)) {
        const index = path.join(dist, 'index.html')
        fs.readFile(index, (readErr, data) => {
          if (readErr) {
            send(res, 500, 'index.html not found')
            return
          }
          send(res, 200, data, {
            'Content-Type': 'text/html; charset=utf-8',
            'Cache-Control': 'no-cache'
          })
        })
        return
      }
      send(res, 404, 'not found')
      return
    }
    const ext = path.extname(filePath).toLowerCase()
    const cache = relative.startsWith('/assets/')
      ? 'public, max-age=31536000, immutable'
      : 'no-cache'
    fs.readFile(filePath, (readErr, data) => {
      if (readErr) {
        send(res, 500, 'read error')
        return
      }
      send(res, 200, data, {
        'Content-Type': MIME[ext] || 'application/octet-stream',
        'Cache-Control': cache
      })
    })
  })
})

server.listen(port, host, () => {
  console.log(`mail2one web: http://${host}:${port}${base}/ (dist: ${dist})`)
})
