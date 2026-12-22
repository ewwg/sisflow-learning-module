-- Сид: 8 доменов и 23 темы из документа «Сгруппировано по темам».
-- Идемпотентно: ON CONFLICT (code) DO UPDATE.
-- Применять после 20261119_kb_schema.sql.

BEGIN;

INSERT INTO public.kb_domains (code, title, description, sort_order) VALUES
 ('identity',   'Идентичность и цель',      'Кто такая сисси, чем отличается от мужчины, маркеры и завершение процесса.', 10),
 ('behavior',   'Поведение и ограничения',  'Табу, навыки, отношение к мужчинам, сексуальная роль, контроль оргазма.',   20),
 ('psychology', 'Психотехники',             'Методики перестройки, «шёлковая клетка», разделение, переписывание биографии.', 30),
 ('body',       'Тело и здоровье',          'Подготовка к HRT, анатомия и символика, практические ограничения.',        40),
 ('media',      'Медиа и captions',         'Калибровка взгляда, эффект двойной связи, работа с визуальным контентом.', 50),
 ('roles',      'Ролевые модели',           'Архетипы, примеры для подражания, расширенные роли.',                       60),
 ('tools',      'Инструменты',              'Роль ИИ и вспомогательных средств в процессе.',                            70),
 ('meta',       'Итоги и рамки',            'Заключение, границы применимости, риски.',                                  80)
ON CONFLICT (code) DO UPDATE
SET title = EXCLUDED.title, description = EXCLUDED.description, sort_order = EXCLUDED.sort_order;

INSERT INTO public.kb_topics (code, domain_id, title, summary, sort_order, source_ref, status)
SELECT v.code, d.id, v.title, v.summary, v.sort_order, v.source_ref, 'draft'
FROM (VALUES
 ('osnova-sissifikacii',      'identity',   'Суть процесса сиссификации',                      'Определение процесса и его рамки.', 10, '1. Суть процесса сиссификации'),
 ('otlichiya-muzhchina-sissi','identity',   'Что отличает мужчину от сисси',                  'Ключевые различия роли и поведения.', 20, '2. Что отличает мужчину от сисси'),
 ('markery-uspekha',          'identity',   'Признаки успешной трансформации',                 'Маркеры, по которым видно прогресс.', 30, '3. Признаки успешной трансформации'),
 ('zaprety-i-tabu',           'behavior',   'Запреты и табу',                                  'От чего отучают сисси.', 40, '4. От чего необходимо отучать'),
 ('obraz-evgenii',            'identity',   'Качества и черты идеальной сисси',                'Образ «Евгении» как ориентир.', 50, '5. Качества и черты идеальной сисси'),
 ('zhenskie-navyki',          'behavior',   'Обязательные женские навыки',                     'Навыки, которые нужно освоить.', 60, '6. Обязательные женские навыки'),
 ('otnoshenie-k-muzhchinam',  'behavior',   'Отношение сисси к мужчинам',                      'Роль мужчины в картине мира.', 70, '7. Отношение сисси к мужчинам'),
 ('seksualnaya-rol',          'behavior',   'Сексуальная роль сисси',                          'Роль и её закрепление.', 80, '8. Сексуальная роль сисси'),
 ('rolevye-modeli',           'roles',      'Ролевые модели для обучения',                     'На кого ориентироваться в обучении.', 90, '9. Ролевые модели для обучения'),
 ('metodiki-perestroyki',     'psychology', 'Методики приучения и перестройки',                 'Практики психологической перестройки.', 100, '10. Методики приучения'),
 ('podgotovka-k-hrt',         'body',       'Психологическая подготовка к HRT',                'Что важно перед гормональной терапией.', 110, '11. Подготовка к HRT'),
 ('zavershenie-processa',     'identity',   'Признаки окончательного завершения',              'Как понять, что процесс завершён.', 120, '12. Признаки завершения'),
 ('shelkovaya-kletka',        'psychology', 'Техника «Шёлковой клетки»',                       'Физическое смирение и его механика.', 130, '13. Шёлковая клетка'),
 ('razdelenie',               'psychology', 'Метод «Разделения» и деконструкция воли',          'Compartmentalization и работа с волей.', 140, '14. Метод разделения'),
 ('rol-ii',                   'tools',      'Роль искусственного интеллекта',                  'ИИ как инструмент трансформации.', 150, '15. Роль ИИ'),
 ('kalibrovka-vzglyada',      'media',      'Реакция на визуальный контент',                   'Калибровка взгляда и реакции.', 160, '16. Калибровка взгляда'),
 ('anatomiya-simvolika',      'body',       'Вопрос анатомии: символика размера',              'Символика как маркер статуса.', 170, '17. Вопрос анатомии'),
 ('orgasm-control',           'behavior',   'Отказ от оргазма как метод',                      'Orgasm control и закрепление роли.', 180, '18. Отказ от оргазма'),
 ('captions-dvoynaya-svyaz',  'media',      'Captions: эффект двойной связи',                  'Когнитивный диссонанс в captions.', 190, '19. Captions'),
 ('dopolnitelnye-metody-hrt', 'psychology', 'Дополнительные методы подготовки к HRT',          'Расширенные практики подготовки.', 200, '20. Дополнительные методы'),
 ('perepisyvanie-biografii',  'psychology', 'Расширенные техники переписывания биографии',     'Работа с прошлым и самоописанием.', 210, '21. Переписывание биографии'),
 ('rasshirennye-roli',        'roles',      'Расширенные ролевые модели и архетипы',           'Дополнительные архетипы.', 220, '22. Расширенные ролевые модели'),
 ('zaklyuchenie',             'meta',       'Заключение',                                      'Итоги и рамки документа.', 230, 'Заключение')
) AS v(code, domain_code, title, summary, sort_order, source_ref)
JOIN public.kb_domains d ON d.code = v.domain_code
ON CONFLICT (code) DO UPDATE
SET title = EXCLUDED.title,
    summary = EXCLUDED.summary,
    sort_order = EXCLUDED.sort_order,
    source_ref = EXCLUDED.source_ref,
    domain_id = EXCLUDED.domain_id;

COMMIT;

-- Проверка: 8 доменов, 23 темы.
-- SELECT d.title, count(t.id) FROM public.kb_domains d
--   LEFT JOIN public.kb_topics t ON t.domain_id = d.id GROUP BY d.id, d.title ORDER BY d.sort_order;
