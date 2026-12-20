// Единый источник правды для бокового меню и заголовка раздела в шапке.
// collapsible-группы свёрнуты, пока пользователь не находится внутри них.

export const NAV_GROUPS = [
    {
        id: "ai",
        label: "AI",
        items: [{ to: "/ai", label: "AI-чат", icon: "sparkle" }, { to: "/ai/roles", label: "Роли и модели", icon: "settings" }],
    },
    {
        id: "study",
        label: "Учёба",
        items: [
            { to: "/learning", label: "Курсы", icon: "cap" },
            { to: "/lessons", label: "Каталог уроков", icon: "book" },
            { to: "/practice", label: "Упражнения", icon: "edit" },
            { to: "/assignments", label: "Мои назначения", icon: "clipboard" },
            { to: "/calendar", label: "Календарь обучения", icon: "calendar" },
        ],
    },
    {
        id: "progress",
        label: "Прогресс",
        items: [
            { to: "/progress", label: "Аналитика", icon: "chart" },
            { to: "/history", label: "История активности", icon: "clock" },
        ],
    },
    {
        id: "flow",
        label: "Практики SisFlow",
        collapsible: true,
        items: [
            { to: "/flow/quests", label: "Дневные квесты", icon: "sparkle" },
            { to: "/flow/affirmations", label: "Аффирмации", icon: "sparkle" },
            { to: "/flow/diary", label: "Дневник рефлексии", icon: "book" },
            { to: "/flow/mood", label: "Трекер настроения", icon: "sparkle" },
            { to: "/flow/journal", label: "Дневник", icon: "book" },
            { to: "/flow/achievements", label: "Достижения", icon: "sparkle" },
            { to: "/flow/audio", label: "Вокальный тренажёр", icon: "sparkle" },
            { to: "/flow/mirror", label: "Зеркальный режим", icon: "sparkle" },
            { to: "/flow/pose", label: "Анализатор позы", icon: "sparkle" },
            { to: "/flow/routine", label: "Планировщик рутины", icon: "book" },
            { to: "/flow/coach", label: "Coach-канал", icon: "sparkle" },
            { to: "/flow/hypnosis", label: "Гипно-сессия", icon: "sparkle" },
            { to: "/flow/regression", label: "Детектор откатов", icon: "chart" },
        ],
    },
    {
        id: "author",
        label: "Автор",
        collapsible: true,
        items: [
            { to: "/course-graph", label: "Граф курса", icon: "chart" },
            { to: "/course-authoring", label: "Конструктор курсов", icon: "edit" },
            { to: "/kb", label: "База знаний", icon: "book" },
            { to: "/settings", label: "Администрирование", icon: "settings" },
            { to: "/settings/authorization", label: "Разрешения бесед", icon: "settings" },
        ],
    },
];

// Дополнительные маршруты, которые не показаны в меню, но относятся к разделу.
const EXTRA_ROUTES = {
    study: ["/glossary", "/lady", "/"],
    progress: ["/dashboards"],
    author: ["/sandbox"],
};

export function isPathInGroup(group, pathname) {
    const prefixes = [...group.items.map((item) => item.to), ...(EXTRA_ROUTES[group.id] || [])];
    return prefixes.some((prefix) => prefix === "/" ? pathname === "/" : pathname === prefix || pathname.startsWith(prefix + "/"));
}

// Название раздела для шапки. Заголовок самой страницы остаётся в её <h1>,
// поэтому шапка не дублирует его.
export function sectionForPath(pathname) {
    const group = NAV_GROUPS.find((candidate) => isPathInGroup(candidate, pathname));
    return group ? group.label : "SisFlow";
}
