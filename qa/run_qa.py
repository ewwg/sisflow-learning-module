#!/usr/bin/env python3
"""SisFlow QA runner: API + DB + course configs + Go tests + UI smoke -> HTML report.

Usage:
  python qa/run_qa.py --db-url "postgres://postgres:...@127.0.0.1:5432/sisflow?sslmode=disable"
  python qa/run_qa.py --skip-ui --skip-go

Exit code: 0 if all checks pass (skips are allowed), 1 otherwise.
"""
import argparse
import datetime
import html
import json
import os
import subprocess
import sys
import time

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PSQL = os.environ.get('PSQL_BIN', r'C:\Program Files\PostgreSQL\18\bin\psql.exe')


def run(cmd, timeout=600, cwd=None, env=None):
    started = time.time()
    try:
        p = subprocess.run(cmd, capture_output=True, timeout=timeout, cwd=cwd or ROOT,
                           env=env or os.environ.copy(), shell=isinstance(cmd, str))
        out = (p.stdout or b'').decode('utf-8', 'replace')
        err = (p.stderr or b'').decode('utf-8', 'replace')
        return p.returncode, out, err, time.time() - started
    except subprocess.TimeoutExpired:
        return 124, '', 'timeout after %ss' % timeout, time.time() - started
    except FileNotFoundError as e:
        return 127, '', str(e), time.time() - started


class Result:
    def __init__(self, name, status, message='', detail='', seconds=0.0):
        self.name, self.status, self.message, self.detail, self.seconds = name, status, message, detail, seconds


def http_get(url, timeout=10):
    import urllib.request
    req = urllib.request.Request(url, headers={'Accept': 'application/json'})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return r.status, r.read().decode('utf-8', 'replace')


def check_api(api):
    results = []
    try:
        status, body = http_get(api.rstrip('/') + '/api/v1/health')
        ok = status == 200
        results.append(Result('API health', 'pass' if ok else 'fail', 'HTTP %s' % status, body[:600]))
    except Exception as e:
        results.append(Result('API health', 'fail', 'недоступен', str(e)[:400]))
        return results
    try:
        status, body = http_get(api.rstrip('/') + '/api/v1/trainers')
        data = json.loads(body)
        n = len(data) if isinstance(data, list) else len(data.get('trainers', []))
        results.append(Result('API trainers', 'pass' if status == 200 and n else 'fail',
                              'HTTP %s, тренеров: %s' % (status, n), body[:600]))
    except Exception as e:
        results.append(Result('API trainers', 'fail', 'ошибка', str(e)[:400]))
    return results


DB_CHECKS = [
    ('Модули, темы, связи', """
SELECT (SELECT count(*) FROM modules) AS modules,
       (SELECT count(*) FROM module_topics) AS topics,
       (SELECT count(*) FROM skills) AS skills,
       (SELECT count(*) FROM operations) AS operations,
       (SELECT count(*) FROM module_skill_operations) AS links;"""),
    ('Темы без навыков', """
SELECT count(*) FROM module_topics mt
LEFT JOIN module_skill_operations mso ON mso.topic_id = mt.id
WHERE mso.id IS NULL;"""),
    ('Дубли связей', """
SELECT count(*) FROM (
  SELECT topic_id, skill_id, operation_id FROM module_skill_operations
  GROUP BY 1,2,3 HAVING count(*) > 1) d;"""),
    ('Битые ссылки', """
SELECT count(*) FROM module_skill_operations mso
LEFT JOIN module_topics mt ON mt.id = mso.topic_id
LEFT JOIN skills s ON s.id = mso.skill_id
LEFT JOIN operations o ON o.id = mso.operation_id
WHERE mt.id IS NULL OR s.id IS NULL OR o.id IS NULL;"""),
    ('Навыки без описания в связях', """
SELECT count(DISTINCT s.id) FROM skills s
JOIN module_skill_operations mso ON mso.skill_id = s.id
WHERE NULLIF(btrim(coalesce(s.description,'')), '') IS NULL;"""),
    ('Конфликты sort_order тем', """
SELECT count(*) FROM (
  SELECT module_id, sort_order FROM module_topics
  GROUP BY 1,2 HAVING count(*) > 1) d;"""),
]


def check_db(dsn):
    results = []
    if not dsn:
        return [Result('База данных', 'skip', 'DSN не задан', '--db-url или SISFLOW_DB_URL')]
    if not os.path.exists(PSQL):
        return [Result('База данных', 'skip', 'psql не найден', PSQL)]
    env = os.environ.copy()
    env['PGCLIENTENCODING'] = 'UTF8'
    for name, sql in DB_CHECKS:
        rc, out, err, sec = run([PSQL, dsn, '-w', '-v', 'ON_ERROR_STOP=1', '--csv', '-c', sql], env=env)
        if rc != 0:
            results.append(Result('БД: ' + name, 'fail', 'psql rc=%s' % rc, err[:600], sec))
            continue
        lines = [l for l in out.strip().splitlines() if l]
        value = lines[1].strip() if len(lines) > 1 else ''
        if name.startswith('Модули'):
            results.append(Result('БД: ' + name, 'pass', value, out, sec))
        else:
            ok = value in ('0', '0,0')
            results.append(Result('БД: ' + name, 'pass' if ok else 'fail', 'нарушений: %s' % value, out, sec))
    return results


def check_courses():
    index_path = os.path.join(ROOT, 'learning', 'courses.index.json')
    if not os.path.exists(index_path):
        return [Result('Курсы', 'skip', 'нет courses.index.json', index_path)]
    try:
        index = json.load(open(index_path, encoding='utf-8'))['courses']
    except Exception as e:
        return [Result('Курсы', 'fail', 'не читается индекс', str(e))]
    results = []
    for cid, meta in index.items():
        cfg = os.path.join(ROOT, meta['path'], 'default.json')
        if not os.path.exists(cfg):
            results.append(Result('Курс ' + cid, 'fail', 'нет конфига', cfg))
            continue
        rc, out, err, sec = run(['go', 'run', './cmd/validate', cfg], timeout=300)
        ok = rc == 0 and 'OK:' in out
        results.append(Result('Курс ' + cid, 'pass' if ok else 'fail',
                              (out.strip().splitlines() or [''])[0], (out + err)[:800], sec))
    return results


def check_go_tests():
    rc, out, err, sec = run(['go', 'test', './internal/...', './learning/...'], timeout=900)
    tail = (out + err).strip().splitlines()[-15:]
    fails = [l for l in (out + err).splitlines() if l.startswith('FAIL') or '--- FAIL' in l]
    return [Result('go test ./internal/... ./learning/...', 'pass' if rc == 0 else 'fail',
                   'FAIL-строк: %d' % len(fails), '\n'.join(tail), sec)]


def check_ui(base, artifacts):
    try:
        from playwright.sync_api import sync_playwright
    except Exception as e:
        return [Result('UI smoke', 'skip', 'playwright не установлен', str(e))]
    os.makedirs(artifacts, exist_ok=True)
    shot = os.path.join(artifacts, 'ui-%s.png' % datetime.datetime.now().strftime('%H%M%S'))
    errors, visited = [], []
    try:
        with sync_playwright() as p:
            b = p.chromium.launch(channel='chrome', headless=True)
            pg = b.new_page(viewport={'width': 1400, 'height': 900})
            pg.on('console', lambda m: errors.append(m.text) if m.type == 'error' else None)
            pg.on('pageerror', lambda e: errors.append('pageerror: ' + str(e)))
            pg.goto(base, wait_until='domcontentloaded', timeout=30000)
            pg.wait_for_timeout(2000)
            visited.append(pg.url)
            for label in ['Lessons', 'Progress', 'Practice', 'Settings']:
                try:
                    pg.get_by_text(label, exact=True).first.click(timeout=4000)
                    pg.wait_for_timeout(1200)
                    visited.append(pg.url)
                except Exception:
                    pass
            pg.screenshot(path=shot, full_page=False)
            b.close()
    except Exception as e:
        return [Result('UI smoke', 'fail', 'не удалось открыть', str(e)[:600])]
    results = [
        Result('UI smoke: загрузка', 'pass', 'открыт %s' % base, '\n'.join(visited)),
        Result('UI smoke: консоль', 'pass' if not errors else 'fail',
               'ошибок: %d' % len(errors), '\n'.join(errors[:20])),
    ]
    return results


def build_report(results, path, meta):
    total = len(results)
    passed = sum(1 for r in results if r.status == 'pass')
    failed = sum(1 for r in results if r.status == 'fail')
    skipped = sum(1 for r in results if r.status == 'skip')
    color = '#5F7A5C' if failed == 0 else '#A05E5E'
    rows = []
    for r in results:
        cls = {'pass': 'ok', 'fail': 'bad', 'skip': 'skip'}[r.status]
        rows.append(
            '<tr class="%s"><td>%s</td><td class="st">%s</td><td>%s</td><td class="sec">%.2f</td></tr>'
            '<tr class="detail %s"><td colspan="4"><pre>%s</pre></td></tr>' % (
                cls, html.escape(r.name), {'pass': 'PASS', 'fail': 'FAIL', 'skip': 'SKIP'}[r.status],
                html.escape(r.message), r.seconds, cls, html.escape(r.detail[:4000])))
    body = ''.join(rows)
    html_doc = """<!DOCTYPE html><html lang="ru"><head><meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>SisFlow QA — __TS__</title>
<style>
:root{--cream:#FBF8F5;--surface:#FFF;--powder:#F3E3E0;--rose:#B77A86;--plum:#5C3B46;--text:#2E292B;--muted:#7A7175;--border:#EADFDC;}
*{box-sizing:border-box}
body{margin:0;background:var(--cream);color:var(--text);font:15px/1.5 "Manrope","Segoe UI",system-ui,sans-serif}
header{background:var(--surface);border-bottom:1px solid var(--border);padding:24px 34px}
.kicker{color:var(--rose);font-size:11.5px;letter-spacing:1.6px;text-transform:uppercase;font-weight:700}
h1{font-family:Georgia,serif;font-weight:400;color:var(--plum);font-size:28px;margin:8px 0 4px}
header p{margin:0;color:var(--muted);font-size:13px}
main{max-width:1100px;margin:0 auto;padding:24px 34px 70px}
.cards{display:grid;grid-template-columns:repeat(4,1fr);gap:12px;margin-bottom:22px}
.card{background:var(--surface);border:1px solid var(--border);border-radius:14px;padding:14px 16px}
.card .n{font-family:Georgia,serif;font-size:26px;color:__COLOR__}
.card .l{color:var(--muted);font-size:12px}
table{width:100%;border-collapse:collapse;background:var(--surface);border:1px solid var(--border);border-radius:12px;overflow:hidden;font-size:13px}
th{background:var(--powder);color:var(--plum);text-align:left;padding:9px 12px}
td{padding:8px 12px;border-bottom:1px solid #F2EAE7;vertical-align:top}
tr.detail td{padding:0 12px 10px;border-bottom:1px solid #F2EAE7}
tr.detail pre{margin:0;background:var(--cream);border-radius:8px;padding:8px 10px;font-size:11.5px;white-space:pre-wrap;color:#4A3F43;max-height:260px;overflow:auto}
tr.ok td.st{color:#5F7A5C;font-weight:700}
tr.bad td.st{color:#A05E5E;font-weight:700}
tr.skip td.st{color:#8A6C3F;font-weight:700}
td.sec{color:var(--muted);text-align:right;white-space:nowrap}
tr.bad{background:#FDF3F3}
@media(max-width:820px){.cards{grid-template-columns:repeat(2,1fr)}header,main{padding:16px}}
</style></head><body>
<header><div class="kicker">QA run · __TS__</div><h1>SisFlow: автотестирование</h1>
<p>API · база · конфиги курсов · Go-тесты · UI. Отчёт генерируется командой <code>python qa/run_qa.py</code>.</p></header>
<main>
<div class="cards">
<div class="card"><div class="n">__TOTAL__</div><div class="l">проверок</div></div>
<div class="card"><div class="n" style="color:#5F7A5C">__PASS__</div><div class="l">успешно</div></div>
<div class="card"><div class="n" style="color:#A05E5E">__FAIL__</div><div class="l">провалено</div></div>
<div class="card"><div class="n" style="color:#8A6C3F">__SKIP__</div><div class="l">пропущено</div></div>
</div>
<table><thead><tr><th>Проверка</th><th>Статус</th><th>Результат</th><th>Сек</th></tr></thead><tbody>__ROWS__</tbody></table>
</main></body></html>"""
    html_doc = (html_doc.replace('__TS__', meta['ts']).replace('__TOTAL__', str(total))
                .replace('__PASS__', str(passed)).replace('__FAIL__', str(failed))
                .replace('__SKIP__', str(skipped)).replace('__ROWS__', body)
                .replace('__COLOR__', color))
    os.makedirs(os.path.dirname(path), exist_ok=True)
    open(path, 'w', encoding='utf-8').write(html_doc)
    return total, passed, failed, skipped


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--api', default=os.environ.get('SISFLOW_API', 'http://localhost:8080'))
    ap.add_argument('--ui', default=os.environ.get('SISFLOW_UI', 'http://localhost:5173'))
    ap.add_argument('--db-url', default=os.environ.get('SISFLOW_DB_URL', ''))
    ap.add_argument('--skip-ui', action='store_true')
    ap.add_argument('--skip-go', action='store_true')
    ap.add_argument('--skip-courses', action='store_true')
    ap.add_argument('--out', default=os.path.join(ROOT, 'docs', 'qa',
                                                  'qa-report-%s.html' % datetime.datetime.now().strftime('%Y-%m-%d-%H%M')))
    a = ap.parse_args()

    results = []
    results += check_api(a.api)
    results += check_db(a.db_url)
    if not a.skip_courses:
        results += check_courses()
    if not a.skip_go:
        results += check_go_tests()
    if not a.skip_ui:
        results += check_ui(a.ui, os.path.join(ROOT, 'docs', 'qa', 'artifacts'))

    total, passed, failed, skipped = build_report(results, a.out, {'ts': datetime.datetime.now().strftime('%Y-%m-%d %H:%M')})
    print('report: %s' % a.out)
    print('total=%d pass=%d fail=%d skip=%d' % (total, passed, failed, skipped))
    for r in results:
        if r.status == 'fail':
            print('FAIL: %s — %s' % (r.name, r.message))
    sys.exit(0 if failed == 0 else 1)


if __name__ == '__main__':
    main()
