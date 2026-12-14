/**
 * FlashcardsQuiz.jsx — формат F6 «Флешкарты» (photo_flashcards).
 * Курс «Искусство быть леди», SISFLOW Learning Module V2.
 * Референс платформы: exercices/photo/SwipeReviewQuiz.jsx (решить на ревью —
 * расширять его или оставить отдельный компонент).
 *
 * Режим ОБУЧЕНИЯ перед тестом (level: 0, не оценивается): фото + название
 * на лицевой стороне, разбор (composition / where / tip) — на обороте.
 *
 * Схема упражнения (photo_trainer_spec.md, F6):
 * {
 *   id: 'lady-photo-f6-01',
 *   format: 'photo_flashcards',
 *   level: 0,
 *   cards: [{
 *     photo: { slot: 'p-fc-boho' },      // СЛОТ, не файл
 *     title: 'Бохо-кэжуал',
 *     composition: 'Платье-миди с цветочным принтом · соломенная шляпа · танкетки',
 *     where: 'Отпуск, террасы, прогулки',
 *     tip: 'Струящуюся ткань дисциплинирует тонкий пояс.',
 *   }, ...],
 * }
 *
 * Прогресс: отметка «Изучено» хранится ВНУТРИ компонента (Set id карточек),
 * наружу отдаются события:
 *   onStudiedChange(ids)  — после каждого изменения набора изученных;
 *   onComplete({ id, studied, total }) — когда изучены все карточки.
 * Чтобы отметки пережили перезагрузку, платформа передаёт:
 *   initialStudied — массив id из LearningContext,
 *   persistKey     — ключ localStorage (опционально, если стор не подключён).
 * Если ни то ни другое не задано — прогресс живёт до размонтирования.
 */

import React, { useEffect, useMemo, useState } from 'react';
import Image from "../../learning/elements/Image";
// ...

import { SlotPhoto } from './photoSlotContext.jsx';

function shuffleInPlace(arr) {
  const a = arr.slice();
  for (let i = a.length - 1; i > 0; i -= 1) {
    const j = Math.floor(Math.random() * (i + 1));
    [a[i], a[j]] = [a[j], a[i]];
  }
  return a;
}

export default function FlashcardsQuiz({
  exercise,
  onComplete,
  onStudiedChange,
  initialStudied,
  persistKey,
}) {
  const {
    id = 'lady-photo-f6',
    cards = [],
  } = exercise || {};

  const deck = useMemo(
    () => cards.map((c, i) => ({
      ...c,
      key: c.id || `${id}#${i}`,
    })),
    [cards, id],
  );

  const seedFrom = useMemo(
    () => (Array.isArray(initialStudied) ? initialStudied : []),
    [initialStudied],
  );

  const [studied, setStudied] = useState(() => new Set(seedFrom));
  const [order, setOrder] = useState(() => deck.map((_, i) => i));
  const [pos, setPos] = useState(0);
  const [flipped, setFlipped] = useState(false);

  // Восстановление прогресса и хранение в localStorage (если задан persistKey)
  useEffect(() => {
    if (!persistKey) return undefined;
    try {
      const raw = window.localStorage.getItem(persistKey);
      if (raw) {
        const arr = JSON.parse(raw);
        if (Array.isArray(arr)) {
          setStudied(new Set(arr));
          setOrder((o) => o); // порядок не трогаем
          setPos((p) => Math.min(p, Math.max(0, deck.length - 1)));
        }
      }
    } catch (err) { /* приватный режим и т.п. — тихо игнорируем */ }
    return undefined;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [persistKey]);

  useEffect(() => {
    if (!persistKey) return undefined;
    try {
      window.localStorage.setItem(persistKey, JSON.stringify(Array.from(studied)));
    } catch (err) { /* ignore */ }
    return undefined;
  }, [studied, persistKey]);

  const total = deck.length;
  const studiedCount = deck.filter((c) => studied.has(c.key)).length;
  const allDone = total > 0 && studiedCount === total;
  const safePos = Math.min(pos, Math.max(0, total - 1));
  const card = deck[order[safePos]];
  const isStudied = card ? studied.has(card.key) : false;

  const emitStudied = (nextSet) => {
    if (typeof onStudiedChange === 'function') onStudiedChange(Array.from(nextSet));
  };

  const markStudied = () => {
    if (!card) return;
    const next = new Set(studied);
    next.add(card.key);
    setStudied(next);
    emitStudied(next);
    setFlipped(false);
    // прыжок к первой неизученной карточке (кольцом)
    for (let step = 1; step <= total; step += 1) {
      const idx = (safePos + step) % total;
      if (!next.has(deck[order[idx]].key)) { setPos(idx); return; }
    }
    setPos((p) => (p + 1) % total);
  };

  const unmarkStudied = () => {
    if (!card) return;
    const next = new Set(studied);
    next.delete(card.key);
    setStudied(next);
    emitStudied(next);
  };

  const reshuffle = () => {
    setOrder(shuffleInPlace(order));
    setPos(0);
    setFlipped(false);
  };

  const go = (delta) => {
    setPos((p) => (p + delta + total) % total);
    setFlipped(false);
  };

  useEffect(() => {
    if (allDone && typeof onComplete === 'function') {
      onComplete({ id, studied: Array.from(studied), total });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [allDone]);

  if (!total) {
    return (
      <section className="lf-flashcards" data-format="F6" data-exercise-id={id}>
        <div className="lf-banner lf-banner--warn">В этом упражнении нет карточек.</div>
      </section>
    );
  }

  return (
    <section className="lf-flashcards" data-format="F6" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">F6 · Флешкарты</span>
        <span className="lf-level">
          Карточка {safePos + 1} из {total} · изучено {studiedCount}
        </span>
      </header>

      <div className="lf-fc-progress" role="progressbar" aria-valuemin={0} aria-valuemax={total} aria-valuenow={studiedCount}>
        <div className="lf-fc-progress__bar" style={{ width: `${Math.round((studiedCount / total) * 100)}%` }} />
      </div>

      <button
        type="button"
        className={`lf-fc-card ${flipped ? 'lf-fc-card--flipped' : ''} ${isStudied ? 'lf-fc-card--done' : ''}`}
        onClick={() => setFlipped((f) => !f)}
        aria-pressed={flipped}
        aria-label={`Карточка: ${card.title}. Нажмите, чтобы перевернуть.`}
      >
        <div className="lf-fc-inner">
          <div className="lf-fc-face lf-fc-face--front">
            <SlotPhoto slotRef={card.photo} className="lf-photo--card" />
            <div className="lf-fc-title">{card.title}</div>
            <div className="lf-fc-flipnote">Нажмите, чтобы увидеть разбор</div>
          </div>
          <div className="lf-fc-face lf-fc-face--back">
            {card.composition ? (
              <div className="lf-fc-row"><span className="lf-fc-k">Состав</span><span>{card.composition}</span></div>
            ) : null}
            {card.style ? (
              <div className="lf-fc-row"><span className="lf-fc-k">Стиль</span><span>{card.style}</span></div>
            ) : null}
            {card.where ? (
              <div className="lf-fc-row"><span className="lf-fc-k">Куда</span><span>{card.where}</span></div>
            ) : null}
            {card.tip ? <div className="lf-fc-tip">{card.tip}</div> : null}
            <div className="lf-fc-flipnote">Нажмите, чтобы вернуться к фото</div>
          </div>
        </div>
      </button>

      <div className="lf-fc-controls">
        <button type="button" className="lf-btn" onClick={() => go(-1)} aria-label="Предыдущая карточка">‹</button>
        {isStudied ? (
          <button type="button" className="lf-btn lf-btn--ghost" onClick={unmarkStudied}>Ещё раз</button>
        ) : (
          <button type="button" className="lf-btn lf-btn--primary" onClick={markStudied}>Изучено</button>
        )}
        <button type="button" className="lf-btn lf-btn--ghost" onClick={reshuffle}>Перемешать</button>
        <button type="button" className="lf-btn" onClick={() => go(1)} aria-label="Следующая карточка">›</button>
      </div>

      {allDone ? (
        <div className="lf-banner lf-banner--ok">
          Все карточки изучены — переходите к тренажёру урока. Наставница ждёт точных ответов.
        </div>
      ) : null}
    </section>
  );
}
