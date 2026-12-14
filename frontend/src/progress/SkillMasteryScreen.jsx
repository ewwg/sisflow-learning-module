import React from "react";
import { Link } from "react-router-dom";
import MasteryDashboard from "./MasteryDashboard";
import "./dashboards.css";

export default function SkillMasteryScreen() {
    return (
        <main className="dashboard-detail">
            <nav className="dashboard-breadcrumb"><Link to="/progress">Дашборды</Link><span>/</span><span>Skill Mastery</span></nav>
            <header className="dashboard-detail__header">
                <div><div className="dashboards-page__eyebrow">ANALYTICS / SKILL MASTERY</div><h1>Освоение навыков</h1><p>Текущие уровни и историческая динамика освоения Skill, Concept и Evidence.</p></div>
                <Link className="dashboard-back" to="/progress">← Все дашборды</Link>
            </header>
            <MasteryDashboard />
        </main>
    );
}
