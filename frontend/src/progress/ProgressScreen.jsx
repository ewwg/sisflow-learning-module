import React from "react";
import { Link } from "react-router-dom";
import "./progress.css";
import "./dashboards.css";

const DASHBOARDS = [
    { to: "/dashboards/skill-mastery", icon: "↗", title: "Skill Mastery", subtitle: "Освоение навыков", description: "Динамика SkillLevel, сравнение навыков, структура Concept и история Evidence.", tags: ["SkillLevel", "Concept", "Evidence"] },
    { to: "/dashboards/activity", icon: "◷", title: "Learning Activity", subtitle: "Учебная активность", description: "Сводная статистика занятий, сессий, курсов и практических упражнений.", tags: ["Сессии", "Курсы", "Практика"] },
];

export default function ProgressScreen() {
    return (
        <main className="dashboards-page">
            <header className="dashboards-page__header">
                <div className="dashboards-page__eyebrow">ANALYTICS</div>
                <h1>Дашборды</h1>
                <p>Аналитика обучения и освоения навыков. Выберите дашборд, чтобы открыть подробные показатели и графики.</p>
            </header>
            <section className="dashboards-grid" aria-label="Список дашбордов">
                {DASHBOARDS.map((dashboard) => (
                    <Link className="dashboard-card" to={dashboard.to} key={dashboard.to}>
                        <div className="dashboard-card__top"><span className="dashboard-card__icon">{dashboard.icon}</span><span className="dashboard-card__open">Открыть →</span></div>
                        <div className="dashboard-card__title">{dashboard.title}</div>
                        <h2>{dashboard.subtitle}</h2>
                        <p>{dashboard.description}</p>
                        <div className="dashboard-card__tags">{dashboard.tags.map((tag) => <span key={tag}>{tag}</span>)}</div>
                    </Link>
                ))}
            </section>
        </main>
    );
}
