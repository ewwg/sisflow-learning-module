/**
 * InteractiveStoryQuiz.jsx
 * Формат: interactive_story
 *
 * Паттерн как у CinematicCaptionQuiz / flow-модулей:
 * - props: exercise, onComplete, profile, telemetryExerciseType, telemetryExercise
 * - telemetry: useStandaloneExerciseTelemetry
 * - завершение через onComplete(payload)
 *
 * Схема exercise:
 * {
 *   id: "story-relax-v1",
 *   title: "Эксперимент по расслаблению",
 *   instruction: "Читай сцену и выбирай действие.",
 *   phase: "S2",
 *   start_node: "n1",
 *   stats: { femininity: 0, obedience: 0, resistance: 50 },
 *   nodes: {
 *     n1: {
 *       text: "...",
 *       choices: [
 *         { id: "a", label: "...", effects: { femininity: 10 }, next: "n2" }
 *       ]
 *     },
 *     end: { text: "...", terminal: true }
 *   }
 * }
 */

import React, { useEffect, useMemo, useState } from "react";
import { useStandaloneExerciseTelemetry } from "../useStandaloneExerciseTelemetry";

function clampStat(v) {
  const n = Number(v) || 0;
  return Math.max(0, Math.min(100, n));
}

function applyEffects(stats, effects = {}) {
  const next = { ...stats };
  Object.entries(effects).forEach(([k, v]) => {
    next[k] = clampStat((Number(next[k]) || 0) + (Number(v) || 0));
  });
  return next;
}

const DEFAULT_STORY = {
  id: "story-relax-v1",
  title: "Эксперимент по расслаблению",
  instruction: "Читай сцену и выбирай действие. Любой путь ведёт глубже.",
  phase: "S2",
  start_node: "n1",
  stats: { femininity: 8, obedience: 5, resistance: 55 },
  nodes: {
    n1: {
      text: "На столе посылка от Системы. Внутри — шёлковый халат, маска для сна и короткая инструкция: надеть и почувствовать разницу.",
      choices: [
        {
          id: "a",
          label: "Надеть халат на голое тело",
          effects: { femininity: 10, obedience: 6, resistance: -6 },
          next: "n2a",
        },
        {
          id: "b",
          label: "Надеть поверх футболки",
          effects: { femininity: 5, obedience: 1, resistance: -1 },
          next: "n2b",
        },
        {
          id: "c",
          label: "Сначала только потрогать ткань",
          effects: { femininity: 3, obedience: 0, resistance: 1 },
          next: "n2c",
        },
      ],
    },
    n2a: {
      text: "Шёлк скользит по коже. Система просит подойти к зеркалу и снять с лица привычную жёсткость.",
      choices: [
        {
          id: "photo",
          label: "Выполнить и сделать фото-отчёт",
          effects: { obedience: 10, resistance: -8, femininity: 4 },
          next: "n3",
        },
        {
          id: "no_photo",
          label: "Выполнить, но без фото",
          effects: { obedience: 3, resistance: 2 },
          next: "n3",
        },
      ],
    },
    n2b: {
      text: "Халат лежит сверху привычной одежды. Ощущение неполное — и именно поэтому хочется проверить, что будет без барьера.",
      choices: [
        {
          id: "remove_barrier",
          label: "Убрать лишнее и оставить только халат",
          effects: { femininity: 8, obedience: 5, resistance: -5 },
          next: "n3",
        },
        {
          id: "stay",
          label: "Оставить как есть",
          effects: { resistance: 2, femininity: 2 },
          next: "n3",
        },
      ],
    },
    n2c: {
      text: "Ты только касаешься ткани, но уже замечаешь, насколько тело отзывается на мягкость. Система предлагает не останавливаться на полпути.",
      choices: [
        {
          id: "put_on",
          label: "Надеть халат",
          effects: { femininity: 7, obedience: 4, resistance: -4 },
          next: "n3",
        },
        {
          id: "delay",
          label: "Отложить на минуту",
          effects: { resistance: 3 },
          next: "n3",
        },
      ],
    },
    n3: {
      text: "К этому моменту выбор уже сделан не текстом, а телом. Система фиксирует: сопротивление ещё есть, но оно уже не выглядит убедительным.",
      terminal: true,
      closing:
        "Глава завершена. Запиши одной фразой, что ощущалось сильнее всего.",
    },
  },
};

function StatBar({ label, value, tone }) {
  return (
    <div style={{ marginBottom: 8 }}>
      <div
        style={{
          display: "flex",
          justifyContent: "space-between",
          fontSize: 12,
          marginBottom: 4,
          color: "var(--lf-muted, #666)",
        }}
      >
        <span>{label}</span>
        <span>{value}</span>
      </div>
      <div
        style={{
          height: 8,
          borderRadius: 99,
          background: "var(--lf-border, #e6e0d8)",
          overflow: "hidden",
        }}
      >
        <div
          style={{
            width: `${clampStat(value)}%`,
            height: "100%",
            background: tone,
          }}
        />
      </div>
    </div>
  );
}

export default function InteractiveStoryQuiz({
  exercise,
  onComplete,
  profile,
  telemetryExerciseType,
  telemetryExercise,
}) {
  const story = useMemo(() => {
    const base = exercise && exercise.nodes ? exercise : DEFAULT_STORY;
    return {
      ...DEFAULT_STORY,
      ...base,
      stats: { ...DEFAULT_STORY.stats, ...(base.stats || {}) },
      nodes: base.nodes || DEFAULT_STORY.nodes,
      start_node: base.start_node || DEFAULT_STORY.start_node,
    };
  }, [exercise]);

  const {
    id = story.id,
    title = story.title,
    instruction = story.instruction,
    phase = story.phase,
  } = exercise || story;

  const [nodeId, setNodeId] = useState(story.start_node);
  const [stats, setStats] = useState(story.stats);
  const [history, setHistory] = useState([]);
  const [finished, setFinished] = useState(false);

  const {
    trackStart,
    trackChange,
    trackSubmit,
    trackEvaluation,
    trackComplete,
    getPayload,
  } = useStandaloneExerciseTelemetry(
    telemetryExercise || exercise || story,
    telemetryExerciseType || "interactive_story"
  );

  useEffect(() => {
    setNodeId(story.start_node);
    setStats(story.stats);
    setHistory([]);
    setFinished(false);
    trackStart();
  }, [id, story.start_node]); // eslint-disable-line react-hooks/exhaustive-deps

  const node = story.nodes?.[nodeId];

  const handleChoice = (choice) => {
    if (!choice || finished) return;

    trackChange(choice.id);
    trackSubmit({
      node_id: nodeId,
      choice_id: choice.id,
      effects: choice.effects || {},
    });

    // Для story нет "правильного" ответа; считаем выбор валидным прохождением шага
    trackEvaluation(true, choice.id);

    const nextStats = applyEffects(stats, choice.effects);
    const nextHistory = [
      ...history,
      {
        node_id: nodeId,
        choice_id: choice.id,
        label: choice.label,
        effects: choice.effects || {},
      },
    ];

    setStats(nextStats);
    setHistory(nextHistory);

    const nextNode = story.nodes?.[choice.next];
    if (!nextNode) return;

    setNodeId(choice.next);

    if (nextNode.terminal) {
      setFinished(true);
      const payload = {
        ...getPayload(true),
        story_id: id,
        phase,
        final_node: choice.next,
        stats: nextStats,
        history: nextHistory,
        profile_hint: profile?.identity_metrics || null,
      };
      trackComplete(payload);
      if (typeof onComplete === "function") onComplete(payload);
    }
  };

  if (!node) {
    return (
      <section className="lf-describe" data-format="INTERACTIVE_STORY" data-exercise-id={id}>
        <header className="lf-meta">
          <span className="lf-badge">SisFlow · Story</span>
          <span className="lf-level">Ошибка сюжета</span>
        </header>
        <p>Узел истории не найден: {String(nodeId)}</p>
      </section>
    );
  }

  return (
    <section
      className="lf-describe"
      data-format="INTERACTIVE_STORY"
      data-exercise-id={id}
      data-phase={phase}
    >
      <header className="lf-meta">
        <span className="lf-badge">SisFlow · Story</span>
        <span className="lf-level">{phase || "S2"}</span>
      </header>

      <div style={{ maxWidth: 720 }}>
        <h2 style={{ margin: "0 0 6px", fontSize: 22 }}>{title}</h2>
        {instruction && (
          <p style={{ margin: "0 0 16px", color: "var(--lf-muted, #666)" }}>
            {instruction}
          </p>
        )}

        <div
          style={{
            display: "grid",
            gridTemplateColumns: "1.4fr 0.8fr",
            gap: 16,
          }}
        >
          <div
            style={{
              background: "var(--lf-card, #fff)",
              border: "1px solid var(--lf-border, #e6e0d8)",
              borderRadius: 16,
              padding: 16,
            }}
          >
            <div
              style={{
                fontSize: 16,
                lineHeight: 1.6,
                whiteSpace: "pre-wrap",
                marginBottom: 16,
              }}
            >
              {node.text}
            </div>

            {!node.terminal && Array.isArray(node.choices) && (
              <div style={{ display: "flex", flexDirection: "column", gap: 10 }}>
                {node.choices.map((choice) => (
                  <button
                    key={choice.id}
                    type="button"
                    className="lf-btn"
                    onClick={() => handleChoice(choice)}
                    style={{
                      textAlign: "left",
                      padding: "12px 14px",
                      borderRadius: 12,
                      border: "1px solid var(--lf-border, #e0e0e0)",
                      background: "var(--lf-card, #fff)",
                      cursor: "pointer",
                    }}
                  >
                    {choice.label}
                  </button>
                ))}
              </div>
            )}

            {node.terminal && (
              <div>
                <p style={{ marginTop: 0, fontStyle: "italic", opacity: 0.8 }}>
                  {node.closing || "Глава завершена."}
                </p>
                <button
                  type="button"
                  className="lf-btn lf-btn--primary"
                  onClick={() => {
                    const payload = {
                      ...getPayload(true),
                      story_id: id,
                      phase,
                      final_node: nodeId,
                      stats,
                      history,
                    };
                    trackComplete(payload);
                    if (typeof onComplete === "function") onComplete(payload);
                  }}
                >
                  Завершить →
                </button>
              </div>
            )}
          </div>

          <aside
            style={{
              background: "var(--lf-card, #fff)",
              border: "1px solid var(--lf-border, #e6e0d8)",
              borderRadius: 16,
              padding: 16,
              height: "fit-content",
            }}
          >
            <div style={{ fontSize: 13, fontWeight: 600, marginBottom: 10 }}>
              Параметры
            </div>
            <StatBar label="Женственность" value={stats.femininity} tone="#c49aa8" />
            <StatBar label="Покорность" value={stats.obedience} tone="#9a8ab3" />
            <StatBar label="Сопротивление" value={stats.resistance} tone="#8a8a8a" />

            <div style={{ marginTop: 14, fontSize: 12, color: "var(--lf-muted, #777)" }}>
              Шагов: {history.length}
            </div>
          </aside>
        </div>
      </div>
    </section>
  );
}