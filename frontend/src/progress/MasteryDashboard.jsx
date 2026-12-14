import React, { useCallback, useMemo } from "react";
import { apiFetch } from "../lib/api";
import { useFetch } from "../lib/useFetch";
import { startActivitySession } from "../lib/telemetry";

const MAX_LEVEL = 5;
const statusLabels = {
    not_assessed: "Не оценён",
    introduced: "Уровень ещё не подтверждён",
    developing: "Развивается",
    proficient: "Уверенный",
    assessed: "Оценён",
    mastered: "Освоен",
    verified: "Подтверждено",
    unverified: "Не подтверждено",
    open: "Не завершён",
    closed: "Завершён",
};

const formatDate = (value) => value ? new Date(value).toLocaleString("ru-RU", {
    day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit",
}) : "—";

async function readHistory(sessionId, signal) {
    const all = [];
    let after = 0;
    while (true) {
        const page = await apiFetch(`/api/v1/learning-state/history?after_sequence=${after}&limit=500`, {
            signal,
            headers: { "X-Session-Id": sessionId },
        });
        const events = Array.isArray(page?.events) ? page.events : [];
        all.push(...events);
        if (events.length < 500) break;
        const last = Number(events[events.length - 1]?.sequence);
        if (!Number.isFinite(last) || last <= after) break;
        after = last;
    }
    return all;
}

async function loadMastery(signal) {
    const sessionId = await startActivitySession();
    const headers = { "X-Session-Id": sessionId };
    const [skillResponse, history, timelineResponse, progressResponse] = await Promise.all([
        apiFetch("/api/v1/learning-state/skills", { signal, headers }),
        readHistory(sessionId, signal),
        apiFetch("/api/v1/learning-state/skills/timeline", { signal, headers }),
        apiFetch("/api/v1/progress/overview", { signal }),
    ]);
    const projectedSkills = Array.isArray(skillResponse?.skills) ? skillResponse.skills : [];
    const projectedById = new Map(projectedSkills.map((skill) => [String(skill.skill_id), skill]));
    const canonicalSkills = Array.isArray(progressResponse?.skill_catalog) ? progressResponse.skill_catalog : [];
    const levelByCanonicalStatus = { not_assessed: 0, introduced: 1, developing: 2, proficient: 4, mastered: 5 };
    const skills = canonicalSkills.length
        ? canonicalSkills.map((canonical) => {
            const projected = projectedById.get(String(canonical.skill_id));
            if (projected) {
                return {
                    ...projected,
                    title: canonical.name || projected.title,
                    description: canonical.description || projected.description,
                    operations: canonical.operations || [],
                };
            }
            return {
                skill_id: canonical.skill_id,
                skill_code: canonical.skill_code,
                title: canonical.name,
                description: canonical.description,
                level: levelByCanonicalStatus[canonical.level] ?? 0,
                status: canonical.level === "mastered" ? "mastered"
                    : canonical.level === "proficient" ? "proficient"
                        : canonical.level === "developing" ? "developing"
                            : canonical.level === "introduced" ? "introduced"
                                : (canonical.status || "not_assessed"),
                concept_ids: [],
                assessed_concepts: 0,
                total_concepts: 0,
                operations: canonical.operations || [],
            };
        })
        : projectedSkills;
    const conceptIds = [...new Set(skills.flatMap((skill) => skill.concept_ids || []))];
    const conceptResults = await Promise.all(conceptIds.map(async (conceptId) => {
        try {
            const result = await apiFetch(`/api/v1/learning-state/concepts/${encodeURIComponent(conceptId)}`, {
                signal, headers,
            });
            return [conceptId, {
                ...(result?.state && typeof result.state === "object" ? result.state : {}),
                title: result?.title || conceptId,
                definition: result?.definition || null,
            }];
        } catch (error) {
            if (error?.status === 404) return [conceptId, null];
            throw error;
        }
    }));
    return {
        sessionId,
        skills,
        concepts: Object.fromEntries(conceptResults),
        history: history.sort((a, b) => Number(a.sequence) - Number(b.sequence)),
        timeline: Array.isArray(timelineResponse?.timeline) ? timelineResponse.timeline : [],
    };
}

function LevelBar({ level = 0, label }) {
    const value = Math.max(0, Math.min(MAX_LEVEL, Number(level) || 0));
    return (
        <div className="mastery-level" aria-label={`${label}: ${value} из ${MAX_LEVEL}`}>
            <div className="mastery-level__track"><div className="mastery-level__fill" style={{ width: `${value / MAX_LEVEL * 100}%` }} /></div>
            <strong>{value}/{MAX_LEVEL}</strong>
        </div>
    );
}

function EvidenceTimeline({ events }) {
    const observations = events
        .filter((event) => event?.event_type === "evidence_observation_recorded" && event.observation)
        .map((event) => ({ ...event.observation, sequence: event.sequence }))
        .sort((a, b) => String(a.created_at).localeCompare(String(b.created_at)));

    if (!observations.length) {
        return <p className="mastery-muted">Пока нет записанных EvidenceObservation.</p>;
    }

    // Keep a real plotting height and a readable point interval. The SVG is
    // intentionally wider than its viewport when there are many observations.
    const width = Math.max(1200, 180 + observations.length * 22);
    const height = 420;
    const left = 54;
    const right = 24;
    const top = 28;
    const bottom = 58;
    const x = (index) => observations.length === 1
        ? (left + width - right) / 2
        : left + index * (width - left - right) / (observations.length - 1);
    const y = (level) => top + (MAX_LEVEL - Math.max(0, Math.min(MAX_LEVEL, Number(level) || 0))) * (height - top - bottom) / MAX_LEVEL;

    return (
        <div className="mastery-timeline-scroll" role="region" aria-label="Хронология Evidence; прокручивайте по горизонтали для просмотра всех наблюдений" tabIndex="0">
            <svg className="mastery-timeline" viewBox={`0 0 ${width} ${height}`} style={{ width: `${width}px`, height: `${height}px` }} preserveAspectRatio="xMidYMid meet" role="img" aria-label="Хронология наблюдений Evidence по уровню от 0 до 5">
                {[0, 1, 2, 3, 4, 5].map((level) => (
                    <g key={level}>
                        <line x1={left} x2={width - right} y1={y(level)} y2={y(level)} className="mastery-timeline__grid" />
                        <text x={left - 12} y={y(level) + 4} textAnchor="end" className="mastery-timeline__axis">{level}</text>
                    </g>
                ))}
                {observations.map((observation, index) => {
                    const level = Number(observation.observed_level) || 0;
                    const success = observation.success === true;
                    const label = observation.variant_id || observation.evidence_id || `#${index + 1}`;
                    return (
                        <g key={observation.id || `${observation.sequence}-${index}`}>
                            <circle cx={x(index)} cy={y(level)} r="5.5" className={success ? "mastery-timeline__point mastery-timeline__point--success" : "mastery-timeline__point mastery-timeline__point--failure"}>
                                <title>{`${label}: ${success ? "успех" : "ошибка"}, уровень ${level}, ${formatDate(observation.created_at)}`}</title>
                            </circle>
                        </g>
                    );
                })}
                {Array.from({ length: Math.min(8, observations.length) }, (_, tick) => {
                    const index = observations.length === 1
                        ? 0
                        : Math.round(tick * (observations.length - 1) / (Math.min(8, observations.length) - 1));
                    return (
                        <text key={`date-${index}`} x={x(index)} y={height - 24} textAnchor="middle" className="mastery-timeline__label">
                            {formatDate(observations[index].created_at)}
                        </text>
                    );
                })}
            </svg>
        </div>
    );
}


function SkillTimeline({ timeline, skillNames = {} }) {
    const skills = [...new Map(timeline.flatMap((point) => (point.skills || []).map((skill) => [skill.skill_id, skill]))).values()];
    if (!timeline.length || !skills.length) {
        return <p className="mastery-muted">Пока недостаточно Evidence-событий для динамики SkillLevel.</p>;
    }

    const width = Math.max(1200, 180 + timeline.length * 22);
    const height = 300;
    const left = 44;
    const right = 18;
    const top = 18;
    const bottom = 48;
    const x = (index) => timeline.length === 1
        ? (left + width - right) / 2
        : left + index * (width - left - right) / (timeline.length - 1);
    const y = (level) => top + (MAX_LEVEL - Math.max(0, Math.min(MAX_LEVEL, Number(level) || 0))) * (height - top - bottom) / MAX_LEVEL;

    return (
        <>
            <div className="mastery-skill-trend__legend">
                {skills.map((skill, index) => <span key={skill.skill_id}><i className={`mastery-skill-trend__swatch mastery-skill-trend__swatch--${index % 5 + 1}`} />{skillNames[skill.skill_id] || skill.skill_code || skill.skill_id}</span>)}
            </div>
            <div className="mastery-timeline-scroll" role="region" aria-label="Динамика SkillLevel; прокручивайте по горизонтали для просмотра всей истории" tabIndex="0">
                <svg className="mastery-skill-trend" viewBox={`0 0 ${width} ${height}`} style={{ width: `${width}px`, height: `${height}px` }} preserveAspectRatio="xMidYMid meet" role="img" aria-label="Динамика уровней освоения навыков по истории Evidence">
                    {[0, 1, 2, 3, 4, 5].map((level) => (
                        <g key={level}>
                            <line x1={left} x2={width - right} y1={y(level)} y2={y(level)} className="mastery-timeline__grid" />
                            <text x={left - 12} y={y(level) + 4} textAnchor="end" className="mastery-timeline__axis">{level}</text>
                        </g>
                    ))}
                    {skills.map((skill, skillIndex) => {
                        const values = timeline.map((point) => (point.skills || []).find((item) => item.skill_id === skill.skill_id));
                        const points = values.map((value, index) => `${x(index)},${y(value?.level ?? 0)}`).join(" ");
                        return (
                            <g key={skill.skill_id}>
                                <polyline points={points} className={`mastery-skill-trend__line mastery-skill-trend__line--${skillIndex % 5 + 1}`} />
                                {values.map((value, index) => value && (
                                    <circle key={`${skill.skill_id}-${timeline[index].sequence}`} cx={x(index)} cy={y(value.level)} r="4" className={`mastery-skill-trend__point mastery-skill-trend__point--${skillIndex % 5 + 1}`}>
                                        <title>{`${skill.skill_code || skill.skill_id}: ${value.level}/${MAX_LEVEL}, ${formatDate(timeline[index].occurred_at)}`}</title>
                                    </circle>
                                ))}
                            </g>
                        );
                    })}
                    {Array.from({ length: Math.min(8, timeline.length) }, (_, tick) => {
                        const index = timeline.length === 1
                            ? 0
                            : Math.round(tick * (timeline.length - 1) / (Math.min(8, timeline.length) - 1));
                        return (
                            <text key={`date-${timeline[index].sequence}`} x={x(index)} y={height - 16} textAnchor="middle" className="mastery-timeline__label">
                                {formatDate(timeline[index].occurred_at)}
                            </text>
                        );
                    })}
                </svg>
            </div>
        </>
    );
}

export default function MasteryDashboard() {
    const fetcher = useCallback((signal) => loadMastery(signal), []);
    const { data, loading, error, refetch } = useFetch(fetcher);

    const concepts = data?.concepts || {};
    const events = data?.history || [];
    const skillTimeline = data?.timeline || [];
    const observations = useMemo(() => events.filter((event) => event?.event_type === "evidence_observation_recorded"), [events]);
    const assessedConcepts = Object.values(concepts).filter(Boolean);
    const masteredSkills = (data?.skills || []).filter((skill) => skill.status === "mastered").length;
    const activeSkills = (data?.skills || []).filter((skill) => ["developing", "introduced", "in_progress"].includes(skill.status)).length;
    const skillNames = Object.fromEntries((data?.skills || []).map((skill) => [skill.skill_id, skill.title || skill.skill_code || skill.skill_id]));

    return (
        <section className="mastery-dashboard" aria-labelledby="mastery-dashboard-title">
            <div className="mastery-dashboard__header">
                <div>
                    <h2 id="mastery-dashboard-title">Освоение навыков</h2>
                    <p>Главный показатель — уровень Skill. Concepts и Evidence объясняют, откуда он складывается.</p>
                </div>
                <button type="button" className="mastery-refresh" onClick={refetch} disabled={loading}>
                    {loading ? "Обновление…" : "Обновить"}
                </button>
            </div>

            {loading && <p className="mastery-muted">Загружаю состояние освоения…</p>}
            {error && (
                <div className="mastery-error" role="alert">
                    <strong>Не удалось загрузить данные освоения.</strong>
                    <span>{error.message}</span>
                    <small>Проверяется текущая activity-сессия и доступность learning-state API.</small>
                </div>
            )}

            {!loading && !error && data && (
                <>
                    <div className="mastery-summary">
                        <article><strong>{data.skills.length}</strong><span>навыков в каталоге</span></article>
                        <article><strong>{masteredSkills}</strong><span>освоено</span></article>
                        <article><strong>{activeSkills}</strong><span>развивается</span></article>
                        <article><strong>{observations.length}</strong><span>наблюдений Evidence</span></article>
                    </div>

                    <div className="mastery-panel">
                        <div className="mastery-panel__heading">
                            <h3>Текущий уровень навыков</h3>
                            <span>Шкала 0–5</span>
                        </div>
                        {data.skills.length === 0 ? <p className="mastery-muted">В каноническом каталоге пока нет навыков.</p> : (
                            <div className="mastery-skill-list">
                                {data.skills.map((skill) => (
                                    <article className="mastery-skill" key={skill.skill_id}>
                                        <div className="mastery-skill__top">
                                            <div><strong>{skill.title || skill.skill_code || skill.skill_id}</strong><small>{statusLabels[skill.status] || skill.status}</small></div>
                                            <LevelBar level={skill.level} label={skill.title || skill.skill_code || skill.skill_id} />
                                        </div>
                                        {skill.description && <p className="mastery-skill__description">{skill.description}</p>}
                                        <div className="mastery-skill__meta">{skill.concept_ids?.length ? `Состав навыка: ${skill.assessed_concepts}/${skill.total_concepts} Concepts оценено` : "Связанные Concepts пока не настроены"}</div>
                                    </article>
                                ))}
                            </div>
                        )}
                    </div>

                    <div className="mastery-panel">
                        <div className="mastery-panel__heading">
                            <h3>Динамика освоения навыков</h3>
                            <span>Пересчёт SkillLevel после каждого Evidence-события · все сессии</span>
                        </div>
                        <SkillTimeline timeline={skillTimeline} skillNames={skillNames} />
                    </div>

                    <div className="mastery-panel">
                        <div className="mastery-panel__heading">
                            <h3>Состав навыков: Concept → Evidence</h3>
                            <span>{assessedConcepts.length} Concepts с данными</span>
                        </div>
                        {data.skills.flatMap((skill) => (skill.concept_ids || []).map((conceptId) => ({ skill, conceptId }))).filter(({ conceptId }) => concepts[conceptId]).map(({ skill, conceptId }) => {
                            const concept = concepts[conceptId];
                            const storedEvidence = concept.evidence_states || [];
                            const evidenceDefinitions = concept.definition?.evidence || [];
                            const evidence = evidenceDefinitions.length
                                ? evidenceDefinitions.map((definition) => ({
                                    evidence_id: definition.id,
                                    status: storedEvidence.find((item) => item.evidence_id === definition.id)?.status || "unverified",
                                    observations: storedEvidence.find((item) => item.evidence_id === definition.id)?.observations || [],
                                    archived_observations: storedEvidence.find((item) => item.evidence_id === definition.id)?.archived_observations || [],
                                    title: definition.title,
                                    description: definition.description,
                                }))
                                : storedEvidence;
                            const verified = evidence.filter((item) => item.status === "verified").length;
                            return (
                                <article className="mastery-concept" key={`${skill.skill_id}:${conceptId}`}>
                                    <div className="mastery-concept__top">
                                        <div><strong>{concept.title || conceptId}</strong><small>{skill.title || skill.skill_code}</small></div>
                                        <LevelBar level={concept.level} label={concept.title || conceptId} />
                                    </div>
                                    <div className="mastery-concept__meta">{concept.definition?.description || ""}</div>
                                    <div className="mastery-concept__meta">{statusLabels[concept.closure_status] || concept.closure_status || "Ещё не оценён"} · Evidence подтверждено: {verified}/{evidence.length}</div>
                                    {evidence.map((item) => {
                                        const definition = (concept.definition?.evidence || []).find((entry) => entry.id === item.evidence_id);
                                        const attempts = (item.observations?.length || 0) + (item.archived_observations?.length || 0);
                                        return (
                                            <div className="mastery-evidence" key={item.evidence_id}>
                                                <span className={`mastery-evidence__dot ${item.status === "verified" ? "is-verified" : "is-open"}`} />
                                                <span className="mastery-evidence__name-wrap">
                                                    <span className="mastery-evidence__name">{definition?.title || item.title || item.evidence_id}</span>
                                                    {(definition?.description || item.description) && <small className="mastery-evidence__description">{definition?.description || item.description}</small>}
                                                </span>
                                                <span className="mastery-evidence__state">{statusLabels[item.status] || item.status}</span>
                                                <span className="mastery-evidence__count">{attempts} попыт.</span>
                                            </div>
                                        );
                                    })}
                                </article>
                            );
                        })}
                        {assessedConcepts.length === 0 && <p className="mastery-muted">Пока нет сохранённых ConceptState.</p>}
                    </div>

                    <div className="mastery-panel">
                        <div className="mastery-panel__heading">
                            <h3>Хронология Evidence</h3>
                            <span>Уровень результата каждой попытки</span>
                        </div>
                        <div className="mastery-legend"><span><i className="is-success" /> Успешная</span><span><i className="is-failure" /> Неуспешная</span></div>
                        <EvidenceTimeline events={events} />
                    </div>

                    <p className="mastery-footnote">Текущие уровни и историческая динамика загружаются из пользовательской History и объединяют Evidence-события между activity-сессиями.</p>
                </>
            )}
        </section>
    );
}
