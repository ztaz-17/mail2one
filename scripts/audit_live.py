#!/usr/bin/env python3
"""Проверка целостности рабочих данных mail2one (только чтение).

Запуск: scripts/audit_live.py [путь к mail2one.db]
Код возврата 1, если есть жёсткие нарушения; осиротевшие черновики и
несоответствия счётчиков показываются как предупреждения.
"""
import sqlite3
import sys
import time
from pathlib import Path

db = Path(sys.argv[1] if len(sys.argv) > 1 else Path(__file__).resolve().parent.parent / 'data' / 'mail2one.db')
con = sqlite3.connect(f'file:{db}?mode=ro', uri=True, timeout=5)
con.row_factory = sqlite3.Row
hard = []
warn = []

def rows(sql, args=()):
    return con.execute(sql, args).fetchall()

def check(ok, message, hard_fail=True):
    if not ok:
        (hard if hard_fail else warn).append(message)

check(rows('PRAGMA integrity_check')[0][0] == 'ok', 'SQLite integrity_check не ok')
check(not rows('PRAGMA foreign_key_check'), 'нарушены внешние ключи')
check(not rows("SELECT d.message_id FROM drafts d JOIN messages m ON m.message_id=d.message_id AND m.account_id<>d.account_id"), 'один Message-ID у черновиков разных ящиков')
check(not rows("SELECT m.id FROM messages m JOIN folders f ON f.id=m.folder_id WHERE f.role='drafts' AND m.seen=0"), 'есть непрочитанные черновики')
check(not rows("SELECT m.id FROM messages m JOIN folders f ON f.id=m.folder_id WHERE f.role='drafts' AND NOT EXISTS (SELECT 1 FROM drafts d WHERE d.message_id=m.message_id AND d.account_id=m.account_id)"), 'копия в Черновиках без записи drafts (перенесённое письмо допустимо до открытия)', hard_fail=False)
check(not rows("SELECT o.message_id FROM outbox o LEFT JOIN drafts d ON d.message_id=o.message_id WHERE d.message_id IS NULL OR d.account_id<>o.account_id"), 'outbox без черновика или с чужим ящиком')
check(not rows("SELECT m.id FROM messages m JOIN folders f ON f.id=m.folder_id JOIN message_labels ml ON ml.message_id=m.id JOIN labels l ON l.id=ml.label_id WHERE f.role='drafts' AND l.system_key IN ('pending','error')"), 'на черновике висит pending/error')
check(not rows("SELECT m.id FROM messages m JOIN folders f ON f.id=m.folder_id JOIN message_labels ml ON ml.message_id=m.id JOIN labels l ON l.id=ml.label_id WHERE f.role='drafts' AND l.system_key='pending' AND NOT EXISTS (SELECT 1 FROM drafts d WHERE d.message_id=m.message_id) AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.message_id=m.message_id)"), 'осиротевшая метка В ожидании в Черновиках')
check(not rows("SELECT id FROM files WHERE retention_days NOT IN (0,30,90,180,360)"), 'недопустимый срок хранения файла')
check(not rows("SELECT fl.token FROM file_links fl LEFT JOIN files f ON f.id=fl.file_id WHERE f.id IS NULL OR (f.deleted_at IS NOT NULL AND f.deleted_at<>0)"), 'ссылка на отсутствующий или удалённый файл')

orphans = rows("""
SELECT d.message_id, d.account_id, d.subject
FROM drafts d
WHERE d.updated_at < ?
  AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.message_id = d.message_id)
  AND NOT EXISTS (SELECT 1 FROM action_queue a WHERE json_extract(a.payload, '$.message_id') = d.message_id)
  AND NOT EXISTS (SELECT 1 FROM messages m JOIN folders f ON f.id=m.folder_id WHERE f.role='drafts' AND m.message_id=d.message_id AND m.account_id=d.account_id)
  AND EXISTS (SELECT 1 FROM folders f WHERE f.account_id=d.account_id AND f.role='drafts')
""", (int(time.time()) - 3600,))
if orphans:
    warn.append('осиротевшие записи drafts старше часа: ' + ', '.join(f"{r['message_id']} ({r['subject']})" for r in orphans))

for r in rows("SELECT f.id,f.account_id,f.name,f.role,f.total_cnt,f.unread_cnt FROM folders f WHERE f.role IN ('drafts','trash') ORDER BY f.account_id,f.id"):
    local = rows("SELECT COUNT(*) c, COALESCE(SUM(CASE WHEN seen=0 THEN 1 ELSE 0 END),0) u FROM messages WHERE folder_id=?", (r['id'],))[0]
    if r['role'] == 'trash':
        check(local['c'] == 0 or r['total_cnt'] == local['c'], f"Корзина {r['name']} ({r['account_id']}): total={r['total_cnt']} локально={local['c']}", hard_fail=False)
    else:
        check(r['unread_cnt'] == 0, f"Черновики {r['name']} ({r['account_id']}): unread={r['unread_cnt']}")

print(f"drafts: {len(rows('SELECT 1 FROM drafts'))}, files: {len(rows('SELECT 1 FROM files'))} (trash {len(rows('SELECT 1 FROM files WHERE deleted_at IS NOT NULL AND deleted_at<>0'))}), outbox: {len(rows('SELECT 1 FROM outbox'))}, actions: {len(rows('SELECT 1 FROM action_queue'))}")
for w in warn:
    print('WARN:', w)
for h in hard:
    print('FAIL:', h)
if hard:
    raise SystemExit(1)
print('OK')
