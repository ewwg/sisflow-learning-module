import React from "react";

export default function TheoryTimeline({ data }) {
    if (!data) return null;
    return (
        <div style={{ background: "#fff", borderRadius: "24px", padding: "32px", border: "1px solid #f2e6e1", boxShadow: "0 20px 40px rgba(199, 163, 153, 0.1)" }}>
            <div style={{ fontSize: "11px", color: "#b08d83", textTransform: "uppercase", letterSpacing: "2px", fontWeight: "600", marginBottom: "8px" }}>{data.category}</div>
            <h2 style={{ fontFamily: '"Playfair Display", serif', fontSize: "24px", color: "#2a211d", marginBottom: "8px" }}>{data.title}</h2>
            <p style={{ fontSize: "14px", color: "#8c7870", marginBottom: "24px" }}>{data.subtitle}</p>

            {data.image && (
                <div style={{ marginBottom: "24px", borderRadius: "16px", overflow: "hidden", height: "240px" }}>
                    <img src={data.image} alt={data.title} style={{ width: "100%", height: "100%", objectFit: "cover" }} />
                </div>
            )}

            {data.text && data.text.map((p, idx) => (
                <p key={idx} style={{ fontSize: "15px", color: "#594a42", lineHeight: "1.6", marginBottom: "24px" }}>{p}</p>
            ))}

            <div style={{ borderLeft: "2px solid #f2e6e1", paddingLeft: "20px", display: "flex", flexDirection: "column", gap: "24px", marginLeft: "10px" }}>
                {data.milestones?.map((m, idx) => (
                    <div key={idx} style={{ position: "relative" }}>
                        <div style={{ position: "absolute", left: "-27px", top: "4px", width: "12px", height: "12px", borderRadius: "50%", background: "#bc7c6c", border: "3px solid #fff" }} />
                        <div style={{ fontSize: "12px", color: "#bc7c6c", fontWeight: "700", marginBottom: "2px", textTransform: "uppercase" }}>{m.year}</div>
                        <h4 style={{ fontSize: "16px", color: "#2a211d", margin: "0 0 4px 0" }}>{m.title}</h4>
                        <p style={{ fontSize: "14px", color: "#594a42", margin: 0, lineHeight: "1.5" }}>{m.desc}</p>
                    </div>
                ))}
            </div>
        </div>
    );
}