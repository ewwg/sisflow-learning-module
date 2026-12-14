import React from "react";

export default function Heading({ id, data, level }) {
    const text =
        typeof data === "string"
            ? data
            : data?.text ?? data?.title ?? "";

    if (!text.trim()) return null;

    const finalLevel = level ?? data?.level ?? 1;
    const Tag = `h${finalLevel}`;

    return (
        <Tag data-element-id={id} className={`learning-heading learning-heading--${finalLevel}`}>
            {text}
        </Tag>
    );
}
function normalizeLevel(value) {
    const lvl = Number(value);
    if (!Number.isInteger(lvl)) return 1;
    return Math.min(6, Math.max(1, lvl));
}