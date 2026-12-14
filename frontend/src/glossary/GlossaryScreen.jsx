
import React, { useCallback, useEffect, useMemo, useState } from "react";

import { apiFetch } from "../lib/api";
import { useFetch } from "../lib/useFetch";
import LoadingState from "../components/LoadingState";
import ErrorState from "../components/ErrorState";

import "./glossary.css";

export default function GlossaryScreen() {
    const [query, setQuery] = useState("");
    const [activeCategory, setActiveCategory] = useState("all");
    const [openedTerm, setOpenedTerm] = useState(null);

    const loadGlossary = useCallback(
        (signal) => apiFetch("/api/v1/glossary", { signal }),
        []
    );

    const {
        data,
        loading,
        error,
        refetch,
    } = useFetch(loadGlossary);

    const filtered = useMemo(() => {
        if (!data?.terms) return [];

        const q = query.trim().toLowerCase();

        return data.terms.filter((t) => {
            if (activeCategory !== "all" && t.category !== activeCategory) {
                return false;
            }

            if (!q) return true;

            const haystack = [
                t.label_ru,
                t.label_en,
                t.definition_ru,
                t.definition_en,
                ...(t.synonyms_ru || []),
            ].join(" ").toLowerCase();

            return haystack.includes(q);
        });
    }, [data, query, activeCategory]);

    if (loading) {
        return <LoadingState message="Загружаем словарь…" />;
    }

    if (error) {
        return (
            <ErrorState
                title="Не удалось загрузить словарь"
                message={error.message || "Проверьте подключение к серверу."}
                onRetry={refetch}
            />
        );
    }

    if (!data) return null;

    return (
        <div className="glossary">
            <header className="glossary__head">
                <h1 className="glossary__title">Словарь</h1>
                <p className="glossary__sub">
                    {data.terms.length} терминов · {data.categories.length} категорий
                </p>
            </header>

            <div className="glossary__search">
                <svg
                    className="glossary__search-icon"
                    width="18"
                    height="18"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="2"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                >
                    <circle cx="11" cy="11" r="7" />
                    <path d="M21 21l-4.35-4.35" />
                </svg>

                <input
                    type="text"
                    className="glossary__search-input"
                    placeholder="Найти термин…"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                />

                {query && (
                    <button
                        type="button"
                        className="glossary__search-clear"
                        onClick={() => setQuery("")}
                        aria-label="Очистить"
                    >
                        ×
                    </button>
                )}
            </div>

            <div className="glossary__tabs">
                <button
                    type="button"
                    className={
                        "glossary__tab" +
                        (activeCategory === "all" ? " is-active" : "")
                    }
                    onClick={() => setActiveCategory("all")}
                >
                    Все
                    <span className="glossary__tab-count">
                        {data.terms.length}
                    </span>
                </button>

                {data.categories.map((c) => (
                    <button
                        key={c.id}
                        type="button"
                        className={
                            "glossary__tab" +
                            (activeCategory === c.id ? " is-active" : "")
                        }
                        onClick={() => setActiveCategory(c.id)}
                    >
                        {c.title_ru}
                        <span className="glossary__tab-count">
                            {c.count}
                        </span>
                    </button>
                ))}
            </div>

            {filtered.length === 0 ? (
                <div className="glossary__empty">Ничего не найдено</div>
            ) : (
                <div className="glossary__grid">
                    {filtered.map((t) => (
                        <TermCard
                            key={t.id}
                            term={t}
                            onOpen={() => setOpenedTerm(t)}
                        />
                    ))}
                </div>
            )}

            {openedTerm && (
                <TermModal
                    term={openedTerm}
                    onClose={() => setOpenedTerm(null)}
                />
            )}
        </div>
    );
}

function TermCard({ term, onOpen }) {
    const cover = term.photos?.[0];

    return (
        <button
            type="button"
            className="glossary__card"
            onClick={onOpen}
        >
            <div className="glossary__card-photo">
                {cover ? (
                    <img
                        src={cover}
                        alt={term.label_ru}
                        loading="lazy"
                    />
                ) : (
                    <div className="glossary__card-photo-empty">
                        нет фото
                    </div>
                )}
            </div>

            <div className="glossary__card-body">
                <h3 className="glossary__card-title">
                    {term.label_ru}
                </h3>
                <p className="glossary__card-sub">
                    {term.label_en}
                </p>
            </div>
        </button>
    );
}

function TermModal({ term, onClose }) {
    useEffect(() => {
        function onKey(e) {
            if (e.key === "Escape") onClose();
        }

        document.addEventListener("keydown", onKey);

        return () => {
            document.removeEventListener("keydown", onKey);
        };
    }, [onClose]);

    return (
        <div className="glossary-modal" onClick={onClose}>
            <div
                className="glossary-modal__inner"
                onClick={(e) => e.stopPropagation()}
            >
                <button
                    type="button"
                    className="glossary-modal__close"
                    onClick={onClose}
                    aria-label="Закрыть"
                >
                    ×
                </button>

                <div className="glossary-modal__photos">
                    {(term.photos || []).slice(0, 3).map((src, i) => (
                        <div key={i} className="glossary-modal__photo">
                            <img
                                src={src}
                                alt={`${term.label_ru} ${i + 1}`}
                            />
                        </div>
                    ))}

                    {(term.photos || []).length === 0 && (
                        <div className="glossary-modal__photo glossary-modal__photo--empty">
                            нет фото
                        </div>
                    )}
                </div>

                <div className="glossary-modal__content">
                    <h2 className="glossary-modal__title">
                        {term.label_ru}
                    </h2>

                    <p className="glossary-modal__title-en">
                        {term.label_en}
                    </p>

                    {term.synonyms_ru?.length > 0 && (
                        <p className="glossary-modal__synonyms">
                            Синонимы: {term.synonyms_ru.join(", ")}
                        </p>
                    )}

                    <p className="glossary-modal__definition">
                        {term.definition_ru}
                    </p>

                    {term.definition_en && (
                        <p className="glossary-modal__definition-en">
                            {term.definition_en}
                        </p>
                    )}
                </div>
            </div>
        </div>
    );
}
