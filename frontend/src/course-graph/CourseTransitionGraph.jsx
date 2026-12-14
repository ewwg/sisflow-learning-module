import React, { useMemo, useRef, useState } from "react";
import { Upload, Network, AlertCircle, CheckCircle2, FileJson } from "lucide-react";
import "./course-transition-graph.css";

const DEMO_GRAPH = {
    version: 1,
    entry: "start",
    nodes: [
        { id: "start", kind: "unit", unit_ref: "welcome" },
        { id: "practice", kind: "unit", unit_ref: "silhouette-practice" },
        { id: "retry", kind: "unit", unit_ref: "additional-task" },
        { id: "finish", kind: "terminal", terminal_state: "finished" },
    ],
    transitions: [
        { id: "t-start", from: "start", action: "continue", condition: { type: "always" }, to: "practice" },
        { id: "t-correct", from: "practice", action: "submit", condition: { type: "evaluation", outcome: "correct" }, to: "finish" },
        { id: "t-incorrect", from: "practice", action: "submit", condition: { type: "evaluation", outcome: "incorrect" }, to: "retry" },
        { id: "t-retry", from: "retry", action: "complete", condition: { type: "always" }, to: "finish" },
    ],
};

function validateGraph(graph) {
    const errors = [];
    if (!graph || typeof graph !== "object" || Array.isArray(graph)) return ["Корень JSON должен быть объектом."];
    if (graph.version !== 1) errors.push("Поддерживается только Transition Graph version = 1.");
    if (typeof graph.entry !== "string") errors.push("Поле entry должно содержать ID начального узла.");
    if (!Array.isArray(graph.nodes) || !Array.isArray(graph.transitions)) return [...errors, "Поля nodes и transitions должны быть массивами."];

    const nodeIDs = new Set();
    graph.nodes.forEach((node, index) => {
        if (!node || typeof node.id !== "string" || !node.id.trim()) errors.push(`nodes[${index}]: отсутствует id.`);
        else if (nodeIDs.has(node.id)) errors.push(`Повторяется ID узла: ${node.id}.`);
        else nodeIDs.add(node.id);
        if (node?.kind === "unit" && !node.unit_ref) errors.push(`Узел ${node.id}: отсутствует unit_ref.`);
        if (node?.kind === "terminal" && node.terminal_state !== "finished") errors.push(`Узел ${node.id}: неизвестное terminal_state.`);
        if (node?.kind !== "unit" && node?.kind !== "terminal") errors.push(`Узел ${node?.id ?? index}: неизвестный kind.`);
    });
    if (!nodeIDs.has(graph.entry)) errors.push(`Начальный узел ${graph.entry ?? "(не задан)"} отсутствует в nodes.`);

    const transitionIDs = new Set();
    graph.transitions.forEach((edge, index) => {
        if (!edge || typeof edge.id !== "string" || !edge.id.trim()) errors.push(`transitions[${index}]: отсутствует id.`);
        else if (transitionIDs.has(edge.id)) errors.push(`Повторяется ID перехода: ${edge.id}.`);
        else transitionIDs.add(edge.id);
        if (!nodeIDs.has(edge?.from)) errors.push(`Переход ${edge?.id ?? index}: исходный узел ${edge?.from} не найден.`);
        if (!nodeIDs.has(edge?.to)) errors.push(`Переход ${edge?.id ?? index}: целевой узел ${edge?.to} не найден.`);
        if (!edge?.action) errors.push(`Переход ${edge?.id ?? index}: отсутствует action.`);
        const condition = edge?.condition;
        if (condition?.type !== "always" && !(condition?.type === "evaluation" && ["correct", "incorrect", "incomplete"].includes(condition.outcome))) {
            errors.push(`Переход ${edge?.id ?? index}: некорректное condition.`);
        }
    });
    return errors;
}

function conditionLabel(condition) {
    if (condition?.type === "always") return "всегда";
    const labels = { correct: "верно", incorrect: "ошибка", incomplete: "не завершено" };
    return labels[condition?.outcome] ?? "условие?";
}
function SelectionInspector({ graph, selection, onClear }) {
    const node = selection?.type === "node"
        ? graph.nodes.find((item) => item.id === selection.id)
        : null;

    const transition = selection?.type === "transition"
        ? graph.transitions.find((item) => item.id === selection.id)
        : null;

    const incoming = node
        ? graph.transitions.filter((edge) => edge.to === node.id)
        : [];

    const outgoing = node
        ? graph.transitions.filter((edge) => edge.from === node.id)
        : [];

    return (
        <aside className="ctg-inspector">
            <div className="ctg-inspector-heading">
                <strong>Инспектор</strong>
                {selection && (
                    <button type="button" onClick={onClear}>
                        Сбросить выбор
                    </button>
                )}
            </div>

            {!node && !transition && (
                <p className="ctg-inspector-empty">
                    Выбери узел или переход на графе, чтобы посмотреть его свойства.
                </p>
            )}

            {node && (
                <>
                    <div className="ctg-inspector-type">
                        {node.kind === "terminal" ? "Терминальный узел" : "Учебный узел"}
                    </div>
                    <PropertyRow label="ID" value={node.id} />
                    <PropertyRow label="Kind" value={node.kind} />

                    {node.kind === "unit" && (
                        <PropertyRow label="Unit ref" value={node.unit_ref} />
                    )}

                    {node.kind === "terminal" && (
                        <PropertyRow label="Terminal state" value={node.terminal_state} />
                    )}

                    <PropertyRow
                        label="Начальный узел"
                        value={node.id === graph.entry ? "Да" : "Нет"}
                    />

                    <div className="ctg-inspector-section">
                        Входящие переходы ({incoming.length})
                    </div>
                    {incoming.length === 0
                        ? <p className="ctg-inspector-muted">Нет входящих переходов</p>
                        : incoming.map((edge) => (
                            <div className="ctg-inspector-item" key={edge.id}>
                                <strong>{edge.id}</strong>
                                <span>{edge.from} → {edge.to}</span>
                                <span>{edge.action} · {conditionLabel(edge.condition)}</span>
                            </div>
                        ))
                    }

                    <div className="ctg-inspector-section">
                        Исходящие переходы ({outgoing.length})
                    </div>
                    {outgoing.length === 0
                        ? <p className="ctg-inspector-muted">Нет исходящих переходов</p>
                        : outgoing.map((edge) => (
                            <div className="ctg-inspector-item" key={edge.id}>
                                <strong>{edge.id}</strong>
                                <span>{edge.from} → {edge.to}</span>
                                <span>{edge.action} · {conditionLabel(edge.condition)}</span>
                            </div>
                        ))
                    }
                </>
            )}

            {transition && (
                <>
                    <div className="ctg-inspector-type">Переход</div>
                    <PropertyRow label="ID" value={transition.id} />
                    <PropertyRow label="From" value={transition.from} />
                    <PropertyRow label="Action" value={transition.action} />
                    <PropertyRow label="Condition" value={conditionLabel(transition.condition)} />
                    {transition.condition?.type === "evaluation" && (
                        <PropertyRow
                            label="Outcome"
                            value={transition.condition.outcome}
                        />
                    )}
                    <PropertyRow label="To" value={transition.to} />
                </>
            )}
        </aside>
    );
}

function PropertyRow({ label, value }) {
    return (
        <div className="ctg-property-row">
            <span>{label}</span>
            <strong>{value ?? "—"}</strong>
        </div>
    );
}
function layoutGraph(graph) {
    const nodes = graph.nodes;
    const outgoing = new Map(nodes.map((node) => [node.id, []]));
    graph.transitions.forEach((edge) => outgoing.get(edge.from)?.push(edge.to));
    const depth = new Map([[graph.entry, 0]]);
    const queue = [graph.entry];
    while (queue.length) {
        const current = queue.shift();
        for (const next of outgoing.get(current) ?? []) {
            const candidate = depth.get(current) + 1;
            if (!depth.has(next) || candidate < depth.get(next)) {
                depth.set(next, candidate);
                queue.push(next);
            }
        }
    }
    const maxDepth = Math.max(0, ...depth.values());
    const columns = Array.from({ length: maxDepth + 1 }, () => []);
    nodes.forEach((node) => {
        const column = depth.has(node.id) ? depth.get(node.id) : maxDepth + 1;
        if (!columns[column]) columns[column] = [];
        columns[column].push(node);
    });
    const positions = new Map();
    columns.forEach((column, x) => column.forEach((node, y) => {
        positions.set(node.id, { x: 150 + x * 280, y: 100 + y * 150 });
    }));
    return {
        positions,
        width: Math.max(760, 300 + columns.length * 280),
        height: Math.max(300, ...columns.map((column) => 180 + column.length * 150)),
    };
}

function GraphCanvas({
    graph,
    reachableNodeIDs,
    selection,
    onSelect,
}) {

    const { positions, width, height } = useMemo(() => layoutGraph(graph), [graph]);
    const edgePaths = graph.transitions.map((edge) => {
        const from = positions.get(edge.from);
        const to = positions.get(edge.to);
        if (!from || !to) return null;
        const startX = from.x + 95;
        const endX = to.x - 95;
        const midX = (startX + endX) / 2;
        const path = `M ${startX} ${from.y} C ${midX} ${from.y}, ${midX} ${to.y}, ${endX} ${to.y}`;
        return { edge, path, labelX: midX, labelY: (from.y + to.y) / 2 - 9 };
    }).filter(Boolean);

    return (
        <div className="ctg-canvas-scroll">
            <svg className="ctg-canvas" width={width} height={height} viewBox={`0 0 ${width} ${height}`} role="img" aria-label="Граф переходов курса">
                <defs>
                    <marker id="ctg-arrow" markerWidth="10" markerHeight="10" refX="8" refY="3" orient="auto" markerUnits="strokeWidth">
                        <path d="M0,0 L0,6 L9,3 z" fill="#92758e" />
                    </marker>
                </defs>
                {edgePaths.map(({ edge, path, labelX, labelY }) => (
                    <g
                        key={edge.id}
                        className={[
                            "ctg-edge",
                            selection?.type === "transition" && selection.id === edge.id
                                ? "ctg-edge--selected"
                                : "",
                        ].filter(Boolean).join(" ")}
                        role="button"
                        tabIndex={0}
                        aria-label={`Переход ${edge.id}: ${edge.from} → ${edge.to}`}
                        aria-pressed={selection?.type === "transition" && selection.id === edge.id}
                        onClick={() => onSelect({ type: "transition", id: edge.id })}
                        onKeyDown={(event) => {
                            if (event.key === "Enter" || event.key === " ") {
                                event.preventDefault();
                                onSelect({ type: "transition", id: edge.id });
                            }
                        }}
                    >
                        <path d={path} markerEnd="url(#ctg-arrow)" />
                        <g transform={`translate(${labelX}, ${labelY})`}>
                            <rect x="-77" y="-22" width="154" height="42" rx="9" />
                            <text y="-5" textAnchor="middle" className="ctg-edge-action">{edge.action}</text>
                            <text y="10" textAnchor="middle" className="ctg-edge-condition">{conditionLabel(edge.condition)}</text>
                        </g>
                    </g>
                ))}
                {graph.nodes.map((node) => {
                    const point = positions.get(node.id);
                    if (!point) return null;
                    const terminal = node.kind === "terminal";
                    const unreachable = !reachableNodeIDs.has(node.id);
                    const selected = selection?.type === "node" && selection.id === node.id;

                    const nodeClasses = [
                        "ctg-node",
                        terminal ? "ctg-node--terminal" : "",
                        unreachable ? "ctg-node--unreachable" : "",
                        selected ? "ctg-node--selected" : "",
                    ].filter(Boolean).join(" ");

                    return (
                        <g
                            key={node.id}
                            transform={`translate(${point.x}, ${point.y})`}
                            className={nodeClasses}
                            role="button"
                            tabIndex={0}
                            aria-label={`Узел ${node.id}, ${node.kind}`}
                            aria-pressed={selected}
                            onClick={() => onSelect({ type: "node", id: node.id })}
                            onKeyDown={(event) => {
                                if (event.key === "Enter" || event.key === " ") {
                                    event.preventDefault();
                                    onSelect({ type: "node", id: node.id });
                                }
                            }}
                        >
                            {terminal ? <rect x="-86" y="-35" width="172" height="70" rx="35" /> : <rect x="-105" y="-43" width="210" height="86" rx="15" />}
                            <text y="-7" textAnchor="middle" className="ctg-node-id">{node.id}</text>
                            <text y="15" textAnchor="middle" className="ctg-node-ref">{terminal ? "ЗАВЕРШЕНИЕ КУРСА" : node.unit_ref}</text>
                            {node.id === graph.entry && <text y="-55" textAnchor="middle" className="ctg-entry-label">СТАРТ</text>}
                        </g>
                    );
                })}
            </svg>
        </div>
    );
}

export default function CourseTransitionGraph() {
    const [source, setSource] = useState(JSON.stringify(DEMO_GRAPH, null, 2));
    const [graph, setGraph] = useState(DEMO_GRAPH);
    const [errors, setErrors] = useState([]);
    const [fileName, setFileName] = useState("Демонстрационный граф");
    const fileInput = useRef(null);
    const [selection, setSelection] = useState(null);

    const reachableNodeIDs = useMemo(() => {
        const outgoing = new Map(
            graph.nodes.map((node) => [node.id, []])
        );

        graph.transitions.forEach((edge) => {
            outgoing.get(edge.from)?.push(edge.to);
        });

        const visited = new Set();
        const queue = [graph.entry];

        while (queue.length > 0) {
            const current = queue.shift();

            if (visited.has(current)) continue;
            visited.add(current);

            for (const next of outgoing.get(current) ?? []) {
                if (!visited.has(next)) queue.push(next);
            }
        }

        return visited;
    }, [graph]);

    function applySource(nextSource = source) {
        try {
            const parsed = JSON.parse(nextSource);
            const validationErrors = validateGraph(parsed);
            setErrors(validationErrors);
            if (validationErrors.length === 0) {
                setGraph(parsed);
                setSelection(null);
            }
        } catch (error) {
            setErrors([`Некорректный JSON: ${error.message}`]);
        }
    }

    function loadFile(file) {
        if (!file) return;
        const reader = new FileReader();
        reader.onload = () => {
            const nextSource = String(reader.result ?? "");
            setSource(nextSource);
            setFileName(file.name);
            applySource(nextSource);
        };
        reader.onerror = () => setErrors(["Не удалось прочитать файл."]);
        reader.readAsText(file);
    }

    const nodeCount = graph.nodes.length;
    const transitionCount = graph.transitions.length;

    return (
        <section className="ctg-page">
            <header className="ctg-header">
                <div>
                    <div className="ctg-eyebrow"><Network size={15} /> COURSE AUTHORING / NAVIGATION</div>
                    <h1>Граф переходов курса</h1>
                    <p>Read-only представление Course Transition Graph v1. Граф управляет навигацией, но не заменяет оценку Evidence и mastery.</p>
                </div>
                <div className="ctg-version">CTG <strong>v1</strong></div>
            </header>

            <div className="ctg-workspace">
                <section className="ctg-panel ctg-source-panel">
                    <div className="ctg-panel-heading">
                        <div><FileJson size={17} /><strong>Источник графа</strong></div>
                        <span title={fileName}>{fileName}</span>
                    </div>
                    <textarea aria-label="JSON Transition Graph" spellCheck="false" value={source} onChange={(event) => setSource(event.target.value)} />
                    <div className="ctg-source-actions">
                        <button type="button" className="ctg-primary-button" onClick={() => applySource()}>Показать граф</button>
                        <button type="button" className="ctg-secondary-button" onClick={() => fileInput.current?.click()}><Upload size={15} /> Загрузить JSON</button>
                        <input ref={fileInput} type="file" accept=".json,application/json" hidden onChange={(event) => loadFile(event.target.files?.[0])} />
                    </div>
                    {errors.length > 0 && (
                        <div className="ctg-errors" role="alert">
                            <div><AlertCircle size={16} /><strong>Граф не обновлён — обнаружены ошибки</strong></div>
                            <ul>{errors.map((error, index) => <li key={`${index}-${error}`}>{error}</li>)}</ul>
                        </div>
                    )}
                    {errors.length === 0 && (
                        <div className="ctg-valid"><CheckCircle2 size={15} /> JSON разобран, базовые ссылки и условия корректны</div>
                    )}
                </section>

                <section className="ctg-visual-panel">
                    <div className="ctg-graph-toolbar">
                        <div><strong>Визуализация</strong><span>Направление переходов: слева направо</span></div>
                        <div className="ctg-stats"><span><b>{nodeCount}</b> узлов</span><span><b>{transitionCount}</b> переходов</span><span><b>{graph.nodes.length - reachableNodeIDs.size}</b> недостижимых</span></div>
                    </div>
                    <div className="ctg-inspection-layout">
                        <div className="ctg-graph-area">
                            <GraphCanvas
                                graph={graph}
                                reachableNodeIDs={reachableNodeIDs}
                                selection={selection}
                                onSelect={setSelection}
                            />
                            <div className="ctg-legend">
                                <span><i className="ctg-legend-unit" /> Учебный узел</span>
                                <span><i className="ctg-legend-terminal" /> Терминальное состояние</span>
                                <span><i className="ctg-legend-edge" /> Переход: действие + условие</span>
                                <span><i className="ctg-legend-unreachable" /> Недостижимый узел</span>
                            </div>
                        </div>

                        <SelectionInspector
                            graph={graph}
                            selection={selection}
                            onClear={() => setSelection(null)}
                        />
                    </div>
                </section>
            </div>
            <footer className="ctg-footnote">Текущий этап — только просмотр. Изменения в визуальной схеме не записываются в курс и не влияют на Course Runtime.</footer>
        </section>
    );
}
