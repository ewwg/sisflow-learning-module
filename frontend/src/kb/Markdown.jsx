import React from "react";

function inline(text, keyPrefix) {
    const parts = String(text).split(/(\*\*[^*]+\*\*)/g);
    return parts.map((part, i) => {
        if (part.startsWith("**") && part.endsWith("**") && part.length > 4) {
            return <strong key={`${keyPrefix}-${i}`}>{part.slice(2, -2)}</strong>;
        }
        return <React.Fragment key={`${keyPrefix}-${i}`}>{part}</React.Fragment>;
    });
}

export default function Markdown({ text }) {
    const lines = String(text || "").split(/\r?\n/);
    const blocks = [];
    let list = null;
    let listType = null;

    const flushList = () => {
        if (!list) return;
        const Tag = listType === "ol" ? "ol" : "ul";
        blocks.push(
            <Tag className="kb-md__list" key={`list-${blocks.length}`}>
                {list}
            </Tag>,
        );
        list = null;
        listType = null;
    };

    lines.forEach((raw, index) => {
        const line = raw.trimEnd();
        if (!line.trim()) {
            flushList();
            return;
        }

        const heading = /^(#{1,3})\s+(.*)$/.exec(line);
        if (heading) {
            flushList();
            const level = heading[1].length;
            const Tag = `h${level + 1}`;
            blocks.push(
                <Tag className={`kb-md__h kb-md__h${level}`} key={`h-${index}`}>
                    {inline(heading[2], `h-${index}`)}
                </Tag>,
            );
            return;
        }

        const bullet = /^[-—•]\s+(.*)$/.exec(line);
        if (bullet) {
            if (listType !== "ul") {
                flushList();
                listType = "ul";
                list = [];
            }
            list.push(<li key={`li-${index}`}>{inline(bullet[1], `li-${index}`)}</li>);
            return;
        }

        const numbered = /^\d+[.)]\s+(.*)$/.exec(line);
        if (numbered) {
            if (listType !== "ol") {
                flushList();
                listType = "ol";
                list = [];
            }
            list.push(<li key={`li-${index}`}>{inline(numbered[1], `li-${index}`)}</li>);
            return;
        }

        flushList();
        blocks.push(
            <p className="kb-md__p" key={`p-${index}`}>
                {inline(line, `p-${index}`)}
            </p>,
        );
    });

    flushList();

    return <div className="kb-md">{blocks}</div>;
}
