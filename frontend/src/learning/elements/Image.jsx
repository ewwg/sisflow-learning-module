import React from "react";

export default function Image({ id, data, aspect, rounded }) {
    // data может быть строкой (URL) или объектом { src, alt, caption }
    const src =
        typeof data === "string"
            ? data
            : data?.src ?? "";

   if (!src) {
    return (
        <div className="learning-image learning-image--empty">
            <span className="learning-image__placeholder">
                No photo
            </span>
        </div>
    );
}

    const alt = (typeof data === "object" ? data?.alt : "") ?? "";
    const caption = (typeof data === "object" ? data?.caption : "") ?? "";
    const finalAspect = aspect ?? data?.aspect ?? "auto";
    const finalRounded = rounded ?? data?.rounded ?? false;

    const classes = [
        "learning-image",
        finalAspect && finalAspect !== "auto"
            ? `learning-image--aspect-${finalAspect}`
            : "",
        finalRounded ? "learning-image--rounded" : "",
    ]
        .filter(Boolean)
        .join(" ");

    return (
        <figure data-element-id={id} className={classes}>
            <img
                src={src}
                alt={alt}
                className="learning-image__img"
            />
            {caption && (
                <figcaption className="learning-image__caption">
                    {caption}
                </figcaption>
            )}
        </figure>
    );
}