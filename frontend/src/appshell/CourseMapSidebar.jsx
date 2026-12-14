import React, { useState } from "react";
import { NavLink, Link } from "react-router-dom";
import Icon from "./Icon";
import COURSE_MAP from "../data/course-map.json";

export default function CourseMapSidebar() {
  return (
    <aside className="app__sidebar app__sidebar--tree">
      {/* Логотип и кнопка назад */}
      <div className="app__logo">
        <div className="app__logo-mark">S</div>
        <div className="app__logo-text">
          <span className="app__logo-title">SisFlow</span>
          <span className="app__logo-sub">Couture Academy</span>
        </div>
      </div>

      <NavLink to="/learning" className="app__nav-item app__back">
        <span className="app__nav-icon">
          <Icon name="arrowLeft" size={20} />
        </span>
        <span className="app__nav-label">Все курсы</span>
      </NavLink>

      <div className="app__tree-title">{COURSE_MAP.title}</div>

      <nav className="app__tree">
        {COURSE_MAP.sections.map((section) => (
          <TreeNode key={section.id} node={section} level={0} />
        ))}
      </nav>
    </aside>
  );
}

// Рекурсивный компонент узла
function TreeNode({ node, level }) {
  // По умолчанию раскрываем только верхние 2 уровня (Group и Section)
  const [expanded, setExpanded] = useState(level < 2);

  const hasChildren = node.children && node.children.length > 0;
  
  // Определяем иконку
  let iconName = "book";
  if (node.type === "group") iconName = "library";
  if (node.type === "section") iconName = "folder";
  if (node.type === "topic") iconName = "book";
  if (node.type === "lesson") iconName = "edit";

  const paddingLeft = 12 + level * 16;

  // Логика для Листьев (Уроков)
  if (!hasChildren && node.type === "lesson") {
    return (
      <Link
        to={`/practice?lesson=${node.id}`} // Ведем на практику с ID урока
        className="app__tree-item"
        style={{ paddingLeft }}
        title={node.title}
      >
        <span className="app__tree-icon">
          <Icon name={iconName} size={14} />
        </span>
        <span className="app__tree-label">{node.title}</span>
      </Link>
    );
  }

  // Логика для Папок (Group, Section, Topic)
  return (
    <div className="app__tree-group">
      <button
        type="button"
        className={`app__tree-folder ${hasChildren ? "has-children" : ""}`}
        style={{ paddingLeft, fontWeight: level === 0 ? 700 : 500 }}
        onClick={() => setExpanded(!expanded)}
      >
        {hasChildren ? (
          <span 
            className="app__tree-arrow" 
            style={{ 
              transform: expanded ? "rotate(90deg)" : "rotate(0deg)",
              display: "inline-block",
              marginRight: 8,
              fontSize: 10,
              transition: "transform 0.2s"
            }}
          >
            ▶
          </span>
        ) : (
          <span style={{ width: 18, display: "inline-block" }} /> // Отступ, если нет стрелки
        )}
        
        <span className="app__tree-icon" style={{ marginRight: 8, color: "var(--accent)" }}>
          <Icon name={iconName} size={14} />
        </span>
        <span className="app__tree-label">{node.title}</span>
      </button>

      {expanded && hasChildren && (
        <div className="app__tree-children">
          {node.children.map((child) => (
            <TreeNode key={child.id} node={child} level={level + 1} />
          ))}
        </div>
      )}
    </div>
  );
}