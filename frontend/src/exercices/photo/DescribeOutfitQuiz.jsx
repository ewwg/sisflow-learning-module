/**
 * DescribeOutfitQuiz.jsx — формат F1 «Опиши образ» (photo_describe).
 * Курс «Искусство быть леди», SISFLOW Learning Module V2.
 *
 * Открытый ответ: учащийся описывает образ своими словами, проверка —
 * по словарю ключевых слов с весами (морфология через нормализацию:
 * нижний регистр, ё→е, отсечение ь/ъ и хвостовых окончаний).
 *
 * Схема упражнения (photo_trainer_spec.md, F1):
 * {
 *   id: 'lady-photo-f1-01',
 *   format: 'photo_describe',
 *   level: 3,
 *   prompt: 'Опишите образ: какая вещь главная, какой стиль, какая обувь?',
 *   hint: '...',                        // необязательно
 *   photo: { slot: 'p-dress-floral' },  // СЛОТ, не файл
 *   keywords: [{ re: 'миди', label: 'длина миди', weight: 1 }, ...],
 *   pass_threshold: 0.7,
 *   explanation: 'Эталонный разбор наставницы (>= 100 символов)...',
 * }
 *
 * Прогресс: компонент сам ничего не пишет в стор — по зачёту вызывается
 * onComplete({ id, passed, ratio, attempts }). Сохранение — задача платформы
 * (LearningContext.jsx). Ретраи не ограничены: наставница требует точности,
 * а не угадывания.
 *
 * Важно для авторов словарей: ключ пишите ОСНОВОЙ без окончаний и без
 * мягких знаков: 'сандали' (а не 'сандалии'), 'танкетк', 'плетен' (ё→е
 * нормализуется автоматически). Регулярка тестируется по всему тексту
 * и по усечённым основам слов.
 */

import React, { useMemo, useState } from 'react';
import { SlotPhoto } from './photoSlotContext.jsx';

/** Нормализация русского текста: нижний регистр, ё→е, ь/ъ прочь, только буквы/цифры. */
export function normalizeRu(text) {
  return String(text || '')
    .toLowerCase()
    .replace(/ё/g, 'е')
    .replace(/[ьъ]/g, '')
    .replace(/[^a-zа-я0-9\s-]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

/** Множество строк-кандидатов: весь текст + усечённые основы каждого слова. */
export function stemCandidates(normText) {
  const out = new Set([normText]);
  const words = normText.split(' ').filter((w) => w.length >= 4);
  for (const w of words) {
    out.add(w);
    for (let cut = 1; cut <= 3; cut += 1) {
      if (w.length - cut >= 4) out.add(w.slice(0, w.length - cut));
    }
  }
  return out;
}

/**
 * Чистая функция проверки описания — реэкспортируется для тестов платформы.
 * Ключевое слово может быть строкой ('миди') или объектом { re, label, weight }.
 */
export function evalDescribe(text, keywords = [], threshold = 0.7) {
  const norm = normalizeRu(text);
  const candidates = stemCandidates(norm);
  const found = [];
  const missing = [];
  let score = 0;
  let max = 0;
  for (const raw of keywords) {
    const kw = typeof raw === 'string' ? { re: raw, label: raw, weight: 1 } : raw;
    const weight = Number(kw.weight) || 1;
    max += weight;
    // Альтернативы нормализуем ПО ОТДЕЛЬНОСТИ: normalizeRu затирает '|' как
    // посторонний символ, и вся регулярка «цветоч|принт» превратилась бы
    // в буквальное «цветоч принт». Формат ключа: 'основа1|основа2' без
    // спецсимволов, кроме '|'.
    const pattern = String(kw.re || kw.label || '')
      .split('|')
      .map((alt) => normalizeRu(alt))
      .filter(Boolean)
      .join('|');
    let ok = false;
    if (pattern) {
      try {
        const re = new RegExp(pattern, 'u');
        ok = Array.from(candidates).some((c) => re.test(c));
      } catch (err) {
        ok = norm.includes(pattern); // невалидная регулярка — буквальное вхождение
      }
    }
    if (ok) { found.push(kw); score += weight; } else { missing.push(kw); }
  }
  const ratio = max > 0 ? score / max : 0;
  return { found, missing, score, max, ratio, passed: ratio >= threshold, normalized: norm };
}

const PRAISE = [
  'Зачёт. Вы читаете образ по схеме «вещь → фактура → обувь» — именно так и разбирается любой гардероб.',
  'Зачёт. Детали названы точно, ничего лишнего. Продолжайте в том же темпе.',
  'Зачёт. Такому описанию поверит и стилист, и наставница. Двигаемся дальше.',
];
const NEARLY = [
  'Неплохо, но образ разобран неполно. Названы не все существенные детали — смотрите чипы «не названо».',
  'Основа есть, но наставница требует точности: пропущены важные элементы. Дополните описание.',
];
const WEAK = [
  'Мало конкретики. Описание образа — это вещь, фактура, обувь и аксессуары, а не общие слова.',
  'Слишком размыто. Называйте конкретные вещи и детали, иначе зачёта не будет.',
];

function pick(list, seed) {
  return list[seed % list.length];
}

export default function DescribeOutfitQuiz({
  exercise,
  onComplete,
  minChars = 5,
}) {
  const {
    id = 'lady-photo-f1',
    prompt = 'Опишите образ.',
    hint,
    keywords = [],
    pass_threshold: threshold = 0.7,
    explanation = '',
  } = exercise || {};

  const [value, setValue] = useState('');
  const [result, setResult] = useState(null); // { ...evalDescribe, verdict, attempt }
  const [attempt, setAttempt] = useState(0);
  const [showRef, setShowRef] = useState(false);
  const [done, setDone] = useState(false);

  const canSubmit = value.trim().length >= minChars;

  const onSubmit = () => {
    const res = evalDescribe(value, keywords, threshold);
    let verdict;
    if (res.passed) verdict = pick(PRAISE, attempt);
    else if (res.ratio >= threshold - 0.25) verdict = pick(NEARLY, attempt);
    else verdict = pick(WEAK, attempt);
    const nextAttempt = attempt + 1;
    setAttempt(nextAttempt);
    setResult({ ...res, verdict, attempt: nextAttempt });
    if (res.passed && !done) {
      setDone(true);
      if (typeof onComplete === 'function') {
        onComplete({ id, passed: true, ratio: res.ratio, score: res.score, max: res.max, attempts: nextAttempt });
      }
    }
  };

  const onRetry = () => {
    setResult(null);
    setValue('');
    setShowRef(false);
  };

  const scoreLine = useMemo(() => {
    if (!result) return '';
    const pct = Math.round(result.ratio * 100);
    return `Набрано ${result.score} из ${result.max} (${pct}%) · порог зачёта ${Math.round(threshold * 100)}%`;
  }, [result, threshold]);

  return (
    <section className="lf-describe" data-format="F1" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">F1 · Опиши образ</span>
        {exercise?.level ? <span className="lf-level">Уровень {exercise.level}</span> : null}
      </header>

      <SlotPhoto slotRef={exercise?.photo} className="lf-photo--describe" />

      <h3 className="lf-prompt">{prompt}</h3>
      {hint ? <p className="lf-hint">{hint}</p> : null}

      <textarea
        className="lf-textarea"
        value={value}
        onChange={(e) => setValue(e.target.value)}
        disabled={Boolean(result)}
        rows={5}
        placeholder="Главная вещь → фактура → обувь → аксессуары → стиль…"
        aria-label="Ваше описание образа"
      />
      <div className="lf-textarea-foot">
        <small className={canSubmit ? 'lf-count' : 'lf-count lf-count--warn'}>
          {value.trim().length} симв.{minChars ? ` (минимум ${minChars})` : ''}
        </small>
        {!result ? (
          <button type="button" className="lf-btn lf-btn--primary" onClick={onSubmit} disabled={!canSubmit}>
            Проверить описание
          </button>
        ) : (
          <button type="button" className="lf-btn" onClick={onRetry}>
            Попробовать ещё раз
          </button>
        )}
      </div>

      {result ? (
        <div className="lf-result">
          <div className={`lf-banner ${result.passed ? 'lf-banner--ok' : (result.ratio >= threshold - 0.25 ? 'lf-banner--warn' : 'lf-banner--bad')}`}>
            {result.verdict}
          </div>
          <p className="lf-score">{scoreLine}</p>
          <div className="lf-chips" aria-label="Найденные и пропущенные детали">
            {result.found.map((kw) => (
              <span key={`f-${kw.label}`} className="lf-chip lf-chip--found">✓ {kw.label}</span>
            ))}
            {result.missing.map((kw) => (
              <span key={`m-${kw.label}`} className="lf-chip lf-chip--missing">✗ {kw.label}</span>
            ))}
          </div>
          {explanation ? (
            <div className="lf-ref">
              <button type="button" className="lf-link" onClick={() => setShowRef((s) => !s)}>
                {showRef ? 'Скрыть эталонный разбор' : 'Показать эталонный разбор наставницы'}
              </button>
              {showRef ? <p className="lf-explanation">{result.passed ? explanation : (exercise?.wrong_explanation || explanation)}</p> : null}
            </div>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
