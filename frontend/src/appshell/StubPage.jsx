import React from "react";

export default function StubPage({ title }) {
    return (
        <div className="app-stub">
            <h1 className="app-stub__title">{title}</h1>
            <p className="app-stub__text">Раздел в разработке.</p>
        </div>
    );
}