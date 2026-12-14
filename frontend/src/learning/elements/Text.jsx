import React from "react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";

export default function Text({ id, data }) {
    const body =
        typeof data === "string"
            ? data
            : data?.markdown ?? data?.text ?? "";

    if (!body.trim()) return null;

    return (
        <div data-element-id={id} className="learning-text">
            <ReactMarkdown remarkPlugins={[remarkGfm]}>
                {body}
            </ReactMarkdown>
        </div>
    );
}