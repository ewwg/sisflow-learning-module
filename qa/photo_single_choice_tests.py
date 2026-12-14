#!/usr/bin/env python3
"""PhotoSingleChoice E2E for dresses-topic-1-4: tests 1-4, 6, 10, 11 (+ SKIP 5, 7-9)."""
import argparse, csv, datetime, html, io, json, os, subprocess, sys, time
from playwright.sync_api import sync_playwright

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PSQL = r'C:\Program Files\PostgreSQL\18\bin\psql.exe'
COURSE = 'dresses-topic-1-4'
UNIT_URL = 'http://localhost:5173/learning/%s?unit=q-dress-category' % COURSE
SHOTS = os.path.join(ROOT, 'docs', 'qa', 'artifacts')
OUT = os.path.join(ROOT, 'docs', 'qa', 'photo-single-choice-%s.html' % datetime.datetime.now().strftime('%Y-%m-%d-%H%M'))
results, console_errors, posts, evals = [], [], [], []


def add(name, status, message, detail=''):
    results.append({'name': name, 'status': status, 'message': message, 'detail': detail})
    print('[%s] %s — %s' % (status, name, message))


def open_unit(pg):
    pg.goto(UNIT_URL, wait_until='domcontentloaded')
    pg.wait_for_selector('.learning-single-choice__option', timeout=15000)
    pg.wait_for_timeout(600)


def opts(pg):
    return pg.locator('.learning-single-choice__option')


def count_submit(bodies, start=0):
    return len([b for b in bodies[start:] if b and '"submit"' in b])


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--db-url', default=os.environ.get('SISFLOW_DB_URL', ''))
    a = ap.parse_args()
    os.makedirs(SHOTS, exist_ok=True)

    with sync_playwright() as p:
        b = p.chromium.launch(channel='chrome', headless=True)
        ctx = b.new_context(viewport={'width': 1440, 'height': 1000})
        pg = ctx.new_page()
        pg.on('console', lambda m: console_errors.append(m.text) if m.type == 'error' else None)
        pg.on('pageerror', lambda e: console_errors.append('pageerror: ' + str(e)))
        pg.on('request', lambda r: posts.append(r.post_data) if r.method == 'POST' and '/api/v1/learning' in r.url else None)
        pg.on('response', lambda r: evals.append(r) if r.request.method == 'POST' and '/api/v1/learning' in r.url and '"submit"' in (r.request.post_data or '') and r.status == 200 else None)

        # T1
        try:
            pg.goto('http://localhost:5173/learning/' + COURSE, wait_until='domcontentloaded')
            pg.wait_for_selector('text=Далее', timeout=15000)
            for _ in range(4):
                pg.get_by_text('Далее', exact=True).first.click()
                pg.wait_for_timeout(1300)
            pg.wait_for_selector('.learning-single-choice__option', timeout=10000)
            imgs = pg.evaluate("Array.from(document.querySelectorAll('img')).map(i=>({src:i.src,w:i.naturalWidth}))")
            loaded = [i for i in imgs if i['w'] > 0]
            n_opt = opts(pg).count()
            pg.screenshot(path=os.path.join(SHOTS, 'psc-t1.png'))
            ok = bool(loaded) and n_opt == 3 and not console_errors
            add('1. Загрузка упражнения', 'PASS' if ok else 'FAIL',
                'фото: %d, вариантов: %d, ошибок JS: %d' % (len(loaded), n_opt, len(console_errors)),
                json.dumps({'images': imgs, 'errors': console_errors[:5]}, ensure_ascii=False))
        except Exception as e:
            add('1. Загрузка упражнения', 'FAIL', 'не удалось открыть', str(e)[:300])

        # T2
        try:
            open_unit(pg)
            start = len(posts)
            opts(pg).first.click()
            pg.wait_for_timeout(2200)
            payload = json.loads(posts[-1]) if len(posts) > start else {}
            ev = {}
            for r in reversed(evals):
                try:
                    ev = r.json().get('evaluation', {})
                    break
                except Exception:
                    continue
            correct_marks = pg.locator('.learning-single-choice__option.is-correct').count()
            text_ok = 'Правильно' in pg.inner_text('body')
            ok = payload.get('optionId') == 'a' and bool(ev.get('attemptId')) and correct_marks == 1 and text_ok
            add('2. Выбор варианта', 'PASS' if ok else 'FAIL',
                'optionId=%s, attemptId=%s, is-correct=%d, «Правильно»=%s'
                % (payload.get('optionId'), ev.get('attemptId'), correct_marks, text_ok),
                json.dumps({'payload': payload, 'evaluation': ev}, ensure_ascii=False))
        except Exception as e:
            add('2. Выбор варианта', 'FAIL', 'ошибка сценария', str(e)[:300])

        # T3
        try:
            open_unit(pg)
            start = len(posts)
            gate = {'delay': True}

            def handler(route):
                if gate['delay']:
                    time.sleep(1.5)
                route.continue_()
            pg.route('**/api/v1/learning/**', handler)
            opts(pg).first.click()
            pg.wait_for_timeout(250)
            try:
                opts(pg).nth(1).click(timeout=1200)
            except Exception:
                pass
            pg.wait_for_timeout(3500)
            pg.unroute('**/api/v1/learning/**')
            n = count_submit(posts, start)
            add('3. Защита от двойной отправки', 'PASS' if n == 1 else 'FAIL',
                'submit-запросов: %d' % n, 'Ожидался 1 при повторном клике во время запроса')
            pg.screenshot(path=os.path.join(SHOTS, 'psc-t3.png'))
        except Exception as e:
            add('3. Защита от двойной отправки', 'FAIL', 'ошибка сценария', str(e)[:300])

        # T4
        try:
            open_unit(pg)
            start_ok = len(evals)
            ctx.set_offline(True)
            opts(pg).first.click()
            pg.wait_for_timeout(2500)
            offline_success = len(evals) > start_ok
            no_false_success = 'Правильно' not in pg.inner_text('body')
            crashed = 'Application error' in pg.inner_text('body')
            ctx.set_offline(False)
            pg.wait_for_timeout(400)
            try:
                opts(pg).first.click(timeout=3000)
            except Exception:
                pg.reload(wait_until='domcontentloaded')
                pg.wait_for_selector('.learning-single-choice__option', timeout=10000)
                opts(pg).first.click()
            pg.wait_for_timeout(2500)
            recovered = len(evals) > start_ok and 'Правильно' in pg.inner_text('body')
            ok = (not offline_success) and no_false_success and not crashed and recovered
            add('4. Ошибка сети и повторная отправка', 'PASS' if ok else 'FAIL',
                'успех офлайн: %s, ложный успех: %s, краш: %s, восстановление: %s'
                % (offline_success, not no_false_success, crashed, recovered))
        except Exception as e:
            add('4. Ошибка сети и повторная отправка', 'FAIL', 'ошибка сценария', str(e)[:300])

        # T5
        add('5. Использование подсказок', 'SKIP', 'в сборке нет кнопки подсказки',
            'В DOM отсутствует контрол hint; behavior.allowHint не выводится в интерфейс')

        # T6
        try:
            open_unit(pg)
            start = len(posts)
            opts(pg).nth(1).click()
            pg.wait_for_timeout(2000)
            wrong_shown = 'Неверно' in pg.inner_text('body')
            pg.get_by_text('Попробовать снова', exact=True).first.click(timeout=4000)
            pg.wait_for_timeout(2000)
            retry_posts = [s for s in posts[start:] if s and '"retry"' in s]
            reset = pg.locator('.learning-single-choice__option.is-wrong').count() == 0
            ok = wrong_shown and bool(retry_posts) and reset
            add('6. Повторная попытка', 'PASS' if ok else 'FAIL',
                'ошибка показана: %s, retry-запросов: %d, выбор сброшен: %s'
                % (wrong_shown, len(retry_posts), reset),
                json.dumps(retry_posts[:2], ensure_ascii=False))
        except Exception as e:
            add('6. Повторная попытка', 'FAIL', 'ошибка сценария', str(e)[:300])

        # T10
        if a.db_url:
            try:
                env = dict(os.environ, PGCLIENTENCODING='UTF8')
                sql = ("SELECT event_type, payload::text FROM telemetry_events "
                       "WHERE event_type IN ('learning_attempt_started','learning_answer_submitted',"
                       "'learning_answer_evaluated','learning_attempt_completed') "
                       "ORDER BY created_at DESC LIMIT 8;")
                pr = subprocess.run([PSQL, a.db_url, '-w', '--csv', '-c', sql], capture_output=True, env=env)
                rows = list(csv.reader(io.StringIO(pr.stdout.decode('utf-8', 'replace'))))
                keys, empties = set(), set()
                for r in rows[1:]:
                    if len(r) > 1:
                        try:
                            d = json.loads(r[1])
                        except Exception:
                            continue
                        keys |= set(d.keys())
                        empties |= {k for k, v in d.items() if v in ('', None)}
                need = ['first_response_time_ms', 'decision_time_ms', 'attempt_duration_ms', 'answer_changes',
                        'selection_sequence', 'focus_change_count', 'hint_usage_count', 'clientAttemptId',
                        'serverAttemptId', 'correctness']
                present = [k for k in need if k in keys]
                add('10. Корректность телеметрии', 'PASS' if len(present) == len(need) else 'FAIL',
                    'метрик найдено %d из %d' % (len(present), len(need)),
                    'есть: %s\nнет: %s\nпустые: %s' % (', '.join(present) or '—',
                                                      ', '.join(k for k in need if k not in keys) or '—',
                                                      ', '.join(sorted(empties & set(need))) or '—'))
            except Exception as e:
                add('10. Корректность телеметрии', 'FAIL', 'ошибка запроса', str(e)[:300])
        else:
            add('10. Корректность телеметрии', 'SKIP', 'DSN не задан', '--db-url')

        # T11
        try:
            open_unit(pg)
            opts(pg).first.click()
            pg.wait_for_timeout(2000)
            pg.reload(wait_until='domcontentloaded')
            pg.wait_for_timeout(3000)
            restored = pg.locator('.learning-single-choice__option').count() == 3
            body = pg.inner_text('body')
            history = ('Попытка' in body) or ('верно' in body.lower())
            add('11. Сохранение после перезагрузки', 'PASS' if restored and history else 'FAIL',
                'упражнение восстановлено: %s, история видна: %s' % (restored, history))
        except Exception as e:
            add('11. Сохранение после перезагрузки', 'FAIL', 'ошибка', str(e)[:300])

        b.close()

    add('7. Изменение количества вариантов', 'SKIP', 'нет API обновления конфигурации на лету',
        'Варианты приходят из course config при открытии юнита; нужен rebuild bundle или отдельный стенд')
    add('8. Изменение behavior на лету', 'SKIP', 'нет канала доставки behavior',
        'behavior читается из конфига курса, runtime не принимает patch')
    add('9. Замена изображения и вариантов', 'SKIP', 'см. п.7', 'Изображение резолвится из photo slot при открытии юнита')

    passed = sum(1 for r in results if r['status'] == 'PASS')
    failed = sum(1 for r in results if r['status'] == 'FAIL')
    skipped = sum(1 for r in results if r['status'] == 'SKIP')
    rows = ''.join(
        '<tr class="%s"><td>%s</td><td class="st">%s</td><td>%s</td></tr><tr class="d"><td colspan="3"><pre>%s</pre></td></tr>'
        % (r['status'].lower(), html.escape(r['name']), r['status'], html.escape(r['message']), html.escape(r['detail'][:2500]))
        for r in results)
    doc = """<!DOCTYPE html><html lang="ru"><head><meta charset="UTF-8"><title>PhotoSingleChoice E2E</title>
<style>
:root{--cream:#FBF8F5;--surface:#FFF;--powder:#F3E3E0;--plum:#5C3B46;--muted:#7A7175;--border:#EADFDC;}
body{margin:0;background:var(--cream);font:15px/1.5 "Segoe UI",sans-serif;color:#2E292B}
header{background:var(--surface);border-bottom:1px solid var(--border);padding:22px 32px}
h1{font-family:Georgia,serif;font-weight:400;color:var(--plum);margin:0 0 6px}
p{margin:0;color:var(--muted);font-size:13px}
main{max-width:1000px;margin:0 auto;padding:22px 32px 60px}
.cards{display:grid;grid-template-columns:repeat(3,1fr);gap:12px;margin-bottom:18px}
.card{background:var(--surface);border:1px solid var(--border);border-radius:12px;padding:14px}
.card b{font-size:24px;color:#B77A86;font-family:Georgia,serif}
table{width:100%;border-collapse:collapse;background:var(--surface);border:1px solid var(--border);border-radius:12px;overflow:hidden;font-size:13px}
th{background:var(--powder);color:var(--plum);text-align:left;padding:9px 12px}
td{padding:8px 12px;border-bottom:1px solid #F2EAE7;vertical-align:top}
tr.pass td.st{color:#5F7A5C;font-weight:700}
tr.fail td.st{color:#A05E5E;font-weight:700}
tr.skip td.st{color:#8A6C3F;font-weight:700}
tr.d td{padding:0 12px 8px}
tr.d pre{margin:0;background:var(--cream);border-radius:8px;padding:8px;font-size:11px;white-space:pre-wrap;max-height:220px;overflow:auto}
</style></head><body>
<header><h1>PhotoSingleChoice — прогон</h1><p>__TS__ · курс __COURSE__ · узел q-dress-category</p></header>
<main>
<div class="cards">
<div class="card"><b>__PASS__</b><div>PASS</div></div>
<div class="card"><b>__FAIL__</b><div>FAIL</div></div>
<div class="card"><b>__SKIP__</b><div>SKIP</div></div>
</div>
<table><thead><tr><th>Тест</th><th>Статус</th><th>Результат</th></tr></thead><tbody>__ROWS__</tbody></table>
</main></body></html>"""
    doc = (doc.replace('__TS__', datetime.datetime.now().strftime('%Y-%m-%d %H:%M'))
              .replace('__COURSE__', COURSE).replace('__PASS__', str(passed))
              .replace('__FAIL__', str(failed)).replace('__SKIP__', str(skipped)).replace('__ROWS__', rows))
    open(OUT, 'w', encoding='utf-8').write(doc)
    print('report', OUT)
    print('pass=%d fail=%d skip=%d' % (passed, failed, skipped))
    sys.exit(0 if failed == 0 else 1)


if __name__ == '__main__':
    main()
