import React, { useEffect } from "react";
import { useLocation } from "react-router-dom";
import Sidebar from "./Sidebar";
import Header from "./Header";
import LearningPathDots from "./LearningPathDots";
import { useLearning } from "./LearningContext";
import "./appshell.css";
import { startActivitySession, trackPageOpened, trackActivityLifecycle } from "../lib/telemetry";

//import CourseMapSidebar from "./CourseMapSidebar";

function courseFromID(id) {
    if (!id) return null;
    if (id.startsWith("color")) return "color";
    if (id.startsWith("fabrics")) return "fabrics";
    if (id.startsWith("pattern")) return "pattern";
    return null;
}

// Порог: если шагов больше — правый aside не показываем
const MAX_DOTS = 15;

export default function AppShell({ children }) {
    const location = useLocation();
    const { unit, courseID } = useLearning();

    useEffect(() => {
        void startActivitySession().catch(() => {});
        return trackActivityLifecycle();
    }, []);

    useEffect(() => {
        trackPageOpened(location.pathname, location.search);
    }, [location.pathname, location.search]);

    const learnMatch = /^\/learning\/([^/]+)/.exec(location.pathname);
    const routeID = learnMatch?.[1] ?? null;
    const isLearning = Boolean(learnMatch);

    const course = courseFromID(courseID ?? routeID) ?? undefined;

    const total = Number(unit?.total) || 0;
    const index = Number(unit?.index) || 0;
    const done = index > 0 ? index - 1 : 0;

    // Показываем aside только для коротких курсов (≤ 15 шагов)
    const showAside = isLearning && total > 0 && total <= MAX_DOTS;

    return (
        <div className="app" data-course={course}>
 
 {/* <--- Вместо   <CourseMapSidebar /> */}

<Sidebar />

            <main className="app__main">
                <Header />
                <div className="app__content">{children}</div>
            </main>
            {showAside && (
                <aside className="app__aside">
                    <LearningPathDots index={index} total={total} done={done} />
                </aside>
            )}
        </div>
    );
}