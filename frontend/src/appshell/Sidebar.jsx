import React, { useCallback, useState } from "react";
import { apiFetch } from "../lib/api";


import { useFetch } from "../lib/useFetch";
import Icon from "./Icon";
import { NAV_GROUPS, isPathInGroup } from "./navConfig";
import { NavLink, Link, useLocation } from "react-router-dom";





export default function Sidebar() {
    const location = useLocation();
    const match = /^\/learning\/([^/]+)/.exec(location.pathname);
    const courseID = match ? match[1] : null;

    if (courseID) {
        return <CourseTreeSidebar courseID={courseID} />;
    }

    return <DefaultSidebar />;
}

function Logo() {
    return (
        <div className="app__logo">
            <div className="app__logo-mark">S</div>
            <div className="app__logo-text">
                <span className="app__logo-title">SisFlow</span>
                <span className="app__logo-sub">Couture Academy</span>
            </div>
        </div>
    );
}

function UserCard() {
    return (
        <div className="app__user">
            <div className="app__user-card">
                <div className="app__user-avatar">ER</div>
                <div className="app__user-info">
                    <div className="app__user-name">Elena Rostova</div>
                    <div className="app__user-role">Master Stylist</div>
                </div>
                <button type="button" className="app__user-logout" title="Выход">
                    <Icon name="logout" size={18} />
                </button>
            </div>
        </div>
    );
}

function NavItem({ item }) {
    return (
        <NavLink
            to={item.to}
            className={({ isActive }) => "app__nav-item" + (isActive ? " is-active" : "")}
        >
            <span className="app__nav-icon">
                <Icon name={item.icon} size={20} />
            </span>
            <span className="app__nav-label">{item.label}</span>
        </NavLink>
    );
}

function NavGroup({ group }) {
    const { pathname } = useLocation();
    const containsActive = isPathInGroup(group, pathname);
    // null = следовать маршруту: группа раскрыта, пока пользователь внутри неё.
    const [manual, setManual] = useState(null);
    const open = !group.collapsible || (manual ?? containsActive);
    const listId = `nav-group-${group.id}`;

    return (
        <div className="app__nav-group">
            {group.collapsible ? (
                <button
                    type="button"
                    className="app__nav-group-toggle"
                    aria-expanded={open}
                    aria-controls={listId}
                    onClick={() => setManual(!open)}
                >
                    <span>{group.label}</span>
                    <span className="app__nav-group-chevron" aria-hidden="true">{open ? "▾" : "▸"}</span>
                </button>
            ) : (
                <div className="app__nav-group-label">{group.label}</div>
            )}
            {open && (
                <nav className="app__nav" id={listId} aria-label={group.label}>
                    {group.items.map((item) => <NavItem key={item.to} item={item} />)}
                </nav>
            )}
        </div>
    );
}

function DefaultSidebar() {
    return (
        <aside className="app__sidebar">
            <Logo />
            {NAV_GROUPS.map((group) => <NavGroup key={group.id} group={group} />)}
            <UserCard />
        </aside>
    );
}
function CourseTreeSidebar({ courseID }) {
    const fetchTree = useCallback(
        (signal) => apiFetch(
            `/api/v1/course-tree/${encodeURIComponent(courseID)}`,
            { signal }
        ),
        [courseID]
    );

    const {
        data: tree,
        loading,
        error,
        refetch,
    } = useFetch(fetchTree, { initialData: null });

    const units = Array.isArray(tree?.units) ? tree.units : [];

    return (
        <aside className="app__sidebar app__sidebar--tree">
            <Logo />
            <NavLink to="/learning" className="app__nav-item app__back">
                <span className="app__nav-icon">
                    <Icon name="arrowLeft" size={20} />
                </span>
                <span className="app__nav-label">Все курсы</span>
            </NavLink>

            {loading && (
                <div className="app__tree-loading">Загрузка…</div>
            )}

            {!loading && error && (
                <div className="app__tree-loading">
                    <div>Не удалось загрузить дерево курса</div>
                    <button type="button" onClick={refetch}>
                        Повторить
                    </button>
                </div>
            )}

            {!loading && !error && tree && (
                <>
                    <div className="app__tree-title">{tree.title}</div>
                    <TreeSection
                        label="Теория"
                        units={units.filter((u) => u.type !== "exercise")}
                        courseID={courseID}
                    />
                    <TreeSection
                        label="Упражнения"
                        units={units.filter((u) => u.type === "exercise")}
                        courseID={courseID}
                    />
                </>
            )}
        </aside>
    );
}

function TreeSection({ label, units, courseID }) {
    if (units.length === 0) return null;
    return (
        <div className="app__tree-section">
            <div className="app__tree-section-label">{label}</div>
            <nav className="app__tree">
                {units.map((u, i) => (
                    <TreeItem key={u.id} unit={u} index={i + 1} courseID={courseID} />
                ))}
            </nav>
        </div>
    );
}

function TreeItem({ unit, index, courseID }) {
    const icon = iconForType(unit.type);
    return (
        <Link
            to={`/learning/${encodeURIComponent(courseID)}?unit=${encodeURIComponent(unit.id)}`}
            className="app__tree-item"
            title={unit.title}
        >
            <span className="app__tree-num">{index}</span>
            <span className="app__tree-icon">
                <Icon name={icon} size={14} />
            </span>
            <span className="app__tree-label">{unit.title}</span>
        </Link>
    );
}

function iconForType(type) {
    switch (type) {
        case "welcome":
            return "sparkle";
        case "topic":
            return "book";
        case "exercise":
            return "edit";
        case "summary":
            return "check";
        default:
            return "book";
    }
}