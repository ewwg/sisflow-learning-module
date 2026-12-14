package photorepo

import (
	"container/list"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lib/pq"
)

// ─── Типы ────────────────────────────────────────────────

type Material struct {
	ID          string         `json:"id"`
	Type        string         `json:"type"`
	Asset       string         `json:"asset"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

type PhotoQuery struct {
	Role        string   `json:"role"`
	TagsAll     []string `json:"tags_all,omitempty"`
	TagsAny     []string `json:"tags_any,omitempty"`
	TagsLikeAny []string `json:"tags_like_any,omitempty"`
	Code        string   `json:"code,omitempty"`
	TTL         string   `json:"ttl,omitempty"`
	ScoreBy     string   `json:"score_by,omitempty"`
		Strict      bool     `json:"strict,omitempty"`
}


// SQLWhereClean — фильтр "чистых" фото: только 1-2 субъекта в разметке.
// Применяется во всех запросах к photos, кроме fallback.
const SQLWhereClean = `jsonb_array_length(analysis->'subjects') <= 2`


func (q PhotoQuery) EffectiveTTL(defaultTTL time.Duration) time.Duration {
	if q.TTL == "" {
		return defaultTTL
	}
	d, err := time.ParseDuration(q.TTL)
	if err != nil || d <= 0 {
		return defaultTTL
	}
	return d
}

// ─── Repo ────────────────────────────────────────────────

type Repo struct {
	DB        *sql.DB
	BasePath  string
	URLPrefix string
	cache     *materialCache
}

func New(db *sql.DB, basePath, urlPrefix string) *Repo {
	return &Repo{
		DB:        db,
		BasePath:  filepath.Clean(basePath),
		URLPrefix: urlPrefix,
		cache:     newMaterialCache(2000),
	}
}

// ─── Get / GetMany ───────────────────────────────────────

func (r *Repo) Get(id string) (Material, error) {
	if id == "" {
		return Material{}, errors.New("material id is empty")
	}
	if m, ok := r.cache.Get(id); ok {
		return m, nil
	}

	const query = `
		SELECT id, code, path, source,
		       width, height,
		       analysis, schema_version, is_multi_person,
		       tags
		FROM photos
		WHERE code = $1
		LIMIT 1
	`

	var (
		numericID     int64
		code          string
		path          string
		source        string
		width         sql.NullInt64
		height        sql.NullInt64
		analysisBytes []byte
		schemaVer     sql.NullInt64
		isMulti       sql.NullBool
		tagsRaw       []byte
	)

	err := r.DB.QueryRow(query, id).Scan(
		&numericID, &code, &path, &source,
		&width, &height,
		&analysisBytes, &schemaVer, &isMulti,
		&tagsRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Material{}, fmt.Errorf("material %q not found", id)
	}
	if err != nil {
		return Material{}, fmt.Errorf("query material %q: %w", id, err)
	}

	m, err := r.buildMaterial(
		numericID, code, path, source,
		width, height, analysisBytes, schemaVer, isMulti,
	)
	if err != nil {
		return Material{}, err
	}
	if tags := parsePgTextArray(tagsRaw); len(tags) > 0 {
		if m.Metadata == nil {
			m.Metadata = map[string]any{}
		}
		m.Metadata["tags"] = tags
	}

	r.cache.Put(code, m)
	return m, nil
}

func (r *Repo) GetMany(ids []string) (map[string]Material, error) {
	result := make(map[string]Material, len(ids))
	if len(ids) == 0 {
		return result, nil
	}

	var missing []string
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}

		if m, ok := r.cache.Get(id); ok {
			result[id] = m
		} else {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return result, nil
	}

	const query = `
		SELECT id, code, path, source,
		       width, height,
		       analysis, schema_version, is_multi_person,
		       tags
		FROM photos
		WHERE code = ANY($1)
	`

	rows, err := r.DB.Query(query, pq.Array(missing))
	if err != nil {
		return nil, fmt.Errorf("query materials: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			numericID     int64
			code          string
			path          string
			source        string
			width         sql.NullInt64
			height        sql.NullInt64
			analysisBytes []byte
			schemaVer     sql.NullInt64
			isMulti       sql.NullBool
			tagsRaw       []byte
		)
		if err := rows.Scan(
			&numericID, &code, &path, &source,
			&width, &height,
			&analysisBytes, &schemaVer, &isMulti,
			&tagsRaw,
		); err != nil {
			return nil, fmt.Errorf("scan material: %w", err)
		}

		m, err := r.buildMaterial(
			numericID, code, path, source,
			width, height, analysisBytes, schemaVer, isMulti,
		)
		if err != nil {
			continue
		}
		if tags := parsePgTextArray(tagsRaw); len(tags) > 0 {
			if m.Metadata == nil {
				m.Metadata = map[string]any{}
			}
			m.Metadata["tags"] = tags
		}

		r.cache.Put(code, m)
		result[code] = m
	}

	return result, rows.Err()
}
func (r *Repo) FindOne(query PhotoQuery, exclude []string) (Material, error) {
	if query.Code != "" {
		return r.Get(query.Code)
	}
	if query.Role == "exercise" {
		query.Role = "lesson"
	}

	// 1. Как есть (с фильтром "чистых").
	if m, err := r.findOne(query, exclude, false); err == nil {
		return m, nil
	}

	// 2. Без фильтра "чистых".
	if m, err := r.findOne(query, exclude, true); err == nil {
		return m, nil
	}

	// Никаких tags_all → tags_any. Если не нашли — ошибка.
	return Material{}, fmt.Errorf("no photos match")
}
func (r *Repo) findOne(query PhotoQuery, exclude []string, skipFilter bool) (Material, error) {
	log.Printf(
		"[media] findOne role=%q all=%v any=%v like=%v excl=%d score=%q skipFilter=%v",
		query.Role, query.TagsAll, query.TagsAny, query.TagsLikeAny,
		len(exclude), query.ScoreBy, skipFilter,
	)

	filter := SQLWhereClean
	if skipFilter {
		filter = "TRUE"
	}

	sqlQuery := `
		SELECT id, code, path, source, width, height,
		       analysis, schema_version, is_multi_person,
		       tags
		FROM photos
		WHERE ($1 = '' OR role = $1)
		  AND ` + filter + `
		  AND (
		      COALESCE(cardinality($2::text[]), 0) = 0
		      OR tags @> $2::text[]
		  )
		  AND (
		      COALESCE(cardinality($3::text[]), 0) = 0
		      OR tags && $3::text[]
		  )
		  AND (
		      COALESCE(cardinality($4::text[]), 0) = 0
		      OR EXISTS (
		          SELECT 1
		          FROM unnest(tags) AS have
		          CROSS JOIN unnest($4::text[]) AS pattern
		          WHERE have LIKE pattern
		      )
		  )
		  AND (
		      COALESCE(cardinality($5::text[]), 0) = 0
		      OR code <> ALL($5::text[])
		  )
		ORDER BY
		    CASE WHEN $6 = 'garment'
		         THEN teaching_score_garment
		         ELSE teaching_score_person
		    END DESC NULLS LAST,
		    random()
		LIMIT 1
	`

	var (
		numericID     int64
		code          string
		path          string
		source        string
		width         sql.NullInt64
		height        sql.NullInt64
		analysisBytes []byte
		schemaVer     sql.NullInt64
		isMulti       sql.NullBool
		tagsRaw       []byte
	)

	err := r.DB.QueryRow(
		sqlQuery,
		query.Role,
		pq.Array(query.TagsAll),
		pq.Array(query.TagsAny),
		pq.Array(query.TagsLikeAny),
		pq.Array(exclude),
		query.ScoreBy,
	).Scan(
		&numericID, &code, &path, &source,
		&width, &height,
		&analysisBytes, &schemaVer, &isMulti,
		&tagsRaw,
	)

	if errors.Is(err, sql.ErrNoRows) {
		return Material{}, fmt.Errorf("no photos")
	}
	if err != nil {
		return Material{}, fmt.Errorf("find photo: %w", err)
	}

	m, err := r.buildMaterial(
		numericID, code, path, source,
		width, height, analysisBytes, schemaVer, isMulti,
	)
	if err != nil {
		return Material{}, err
	}
	if tags := parsePgTextArray(tagsRaw); len(tags) > 0 {
		if m.Metadata == nil {
			m.Metadata = map[string]any{}
		}
		m.Metadata["tags"] = tags
	}

	r.cache.Put(code, m)
	return m, nil
}

// ─── ByTag / AllCodes ────────────────────────────────────

func (r *Repo) ByTag(tag string, limit int) ([]string, error) {
	rows, err := r.DB.Query(`
		SELECT path FROM photos
		WHERE $1 = ANY(tags)
		  AND role = 'lesson'
		  AND `+SQLWhereClean+`
		ORDER BY md5($1 || code)
		LIMIT $2
	`, tag, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		if url := r.PathToURL(p); url != "" {
			out = append(out, url)
		}
	}
	return out, rows.Err()
}

func (r *Repo) AllCodes() (map[string]bool, error) {
	rows, err := r.DB.Query(`
		SELECT code FROM photos
		WHERE role = 'lesson'
		  AND ` + SQLWhereClean + `
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out[c] = true
	}
	return out, rows.Err()
}

// ─── buildMaterial ───────────────────────────────────────

func (r *Repo) buildMaterial(
	numericID int64, code, path, source string,
	width, height sql.NullInt64,
	analysisBytes []byte,
	schemaVer sql.NullInt64,
	isMulti sql.NullBool,
) (Material, error) {
	assetURL := r.PathToURL(path)
	if assetURL == "" {
		return Material{}, fmt.Errorf("photo %q: empty url", code)
	}

	m := Material{
		ID:    code,
		Type:  "image",
		Asset: assetURL,
	}
	m.Metadata = map[string]any{
		"numeric_id":      numericID,
		"source":          source,
		"path":            path,
		"width":           width.Int64,
		"height":          height.Int64,
		"schema_version":  schemaVer.Int64,
		"is_multi_person": isMulti.Bool,
	}

	if len(analysisBytes) > 0 {
		var analysis map[string]any
		if err := json.Unmarshal(analysisBytes, &analysis); err == nil {
			m.Metadata["analysis"] = analysis
			if s := extractTitle(analysis); s != "" {
				m.Title = s
			}
		}
	}
	return m, nil
}

// ─── PathToURL ───────────────────────────────────────────

func (r *Repo) PathToURL(filePath string) string {
	if filePath == "" {
		return ""
	}
	norm := strings.ReplaceAll(filePath, "\\", "/")
	base := strings.ReplaceAll(r.BasePath, "\\", "/")
	rel := strings.TrimPrefix(norm, base)
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" || rel == norm {
		rel = filepath.Base(filePath)
	}
	return strings.TrimSuffix(r.URLPrefix, "/") + "/" + rel
}

// ─── helpers ─────────────────────────────────────────────

func extractTitle(analysis map[string]any) string {
	if ova, ok := analysis["outfit_visual_analysis"].(map[string]any); ok {
		if s, ok := ova["style_identity"].(string); ok && s != "" {
			return s
		}
	}
	subjects, ok := analysis["subjects"].([]any)
	if ok {
		for _, s := range subjects {
			subj, ok := s.(map[string]any)
			if !ok {
				continue
			}
			garment, ok := subj["garment"].(map[string]any)
			if !ok {
				continue
			}
			ident, ok := garment["identification"].(map[string]any)
			if !ok {
				continue
			}
			if name, ok := ident["name"].(string); ok && name != "" {
				return name
			}
		}
	}
	return ""
}

func parsePgTextArray(raw []byte) []string {
	if len(raw) < 2 {
		return nil
	}
	s := string(raw)
	if s[0] != '{' || s[len(s)-1] != '}' {
		return nil
	}
	s = s[1 : len(s)-1]
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.Trim(p, `"`)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ─── cache ───────────────────────────────────────────────

type materialCache struct {
	mu       sync.Mutex
	capacity int
	items    map[string]*list.Element
	order    *list.List
}

type cacheEntry struct {
	key   string
	value Material
}

func newMaterialCache(capacity int) *materialCache {
	if capacity <= 0 {
		capacity = 1000
	}
	return &materialCache{
		capacity: capacity,
		items:    make(map[string]*list.Element, capacity),
		order:    list.New(),
	}
}

func (c *materialCache) Get(key string) (Material, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return Material{}, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*cacheEntry).value, true
}

func (c *materialCache) Put(key string, value Material) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.order.MoveToFront(el)
		el.Value.(*cacheEntry).value = value
		return
	}
	if c.order.Len() >= c.capacity {
		oldest := c.order.Back()
		if oldest != nil {
			c.order.Remove(oldest)
			delete(c.items, oldest.Value.(*cacheEntry).key)
		}
	}
	el := c.order.PushFront(&cacheEntry{key: key, value: value})
	c.items[key] = el
}

// HasAnyForQuery — есть ли хоть одно фото под запрос.
// Та же цепочка fallback, что у FindOne: с фильтром → без → tags_all→any.
// func (r *Repo) HasAnyForQuery(q PhotoQuery) (bool, error) {
// 	if q.Code != "" {
// 		var n int
// 		err := r.DB.QueryRow(
// 			`SELECT COUNT(*) FROM photos WHERE code = $1`, q.Code,
// 		).Scan(&n)
// 		return n > 0, err
// 	}

// 	// В БД все фото role=lesson. Подменяем exercise на lesson.
// 	if q.Role == "exercise" {
// 		q.Role = "lesson"
// 	}

// 	// 1. С фильтром "чистых" фото.
// 	if ok, err := r.existsForQuery(q, false); err != nil {
// 		return false, err
// 	} else if ok {
// 		return true, nil
// 	}

// 	// 2. Без фильтра.
// 	if ok, err := r.existsForQuery(q, true); err != nil {
// 		return false, err
// 	} else if ok {
// 		return true, nil
// 	}

// 	// 3. tags_all → tags_any.
// 	if len(q.TagsAll) > 0 {
// 		loose := PhotoQuery{
// 			Role:    q.Role,
// 			TagsAny: append(append([]string{}, q.TagsAll...), q.TagsAny...),
// 			ScoreBy: q.ScoreBy,
// 		}
// 		if ok, err := r.existsForQuery(loose, false); err != nil {
// 			return false, err
// 		} else if ok {
// 			return true, nil
// 		}
// 	}

// 	return false, nil
// }
func (r *Repo) HasAnyForQuery(q PhotoQuery) (bool, error) {
	if q.Code != "" {
		// Code-only lookup: короткий путь, минуя теговые условия.
		var n int
		err := r.DB.QueryRow(
			`SELECT COUNT(*) FROM photos WHERE code = $1`, q.Code,
		).Scan(&n)
		if err != nil {
			return false, err
		}
		if n > 0 {
			return true, nil
		}
		// Не нашли по коду — продолжаем по остальным условиям (tags и т.д.),
		// чтобы caller'у не вернуть ложно-отрицательный результат, если он
		// передал Code «на всякий случай» вместе с реальными тегами.
	}

	// В БД все фото role=lesson. Подменяем exercise на lesson.
	if q.Role == "exercise" {
		q.Role = "lesson"
	}

	if ok, err := r.existsForQuery(q, false); err != nil {
		return false, err
	} else if ok {
		return true, nil
	}

	if ok, err := r.existsForQuery(q, true); err != nil {
		return false, err
	} else if ok {
		return true, nil
	}

	return false, nil
}
func (r *Repo) existsForQuery(q PhotoQuery, skipFilter bool) (bool, error) {
	filter := SQLWhereClean
	if skipFilter {
		filter = "TRUE"
	}

	var n int
	err := r.DB.QueryRow(`
		SELECT 1 FROM photos
		WHERE ($1 = '' OR role = $1)
		  AND `+filter+`
		  AND (COALESCE(cardinality($2::text[]), 0) = 0 OR tags @> $2::text[])
		  AND (COALESCE(cardinality($3::text[]), 0) = 0 OR tags && $3::text[])
		  AND (COALESCE(cardinality($4::text[]), 0) = 0
		      OR EXISTS (
		          SELECT 1 FROM unnest(tags) AS have
		          CROSS JOIN unnest($4::text[]) AS pattern
		          WHERE have LIKE pattern
		      ))
		LIMIT 1
	`, q.Role,
		pq.Array(q.TagsAll),
		pq.Array(q.TagsAny),
		pq.Array(q.TagsLikeAny),
	).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}




// ClientPhoto — облегченная структура для клиентского резолвера (без analysis).
type ClientPhoto struct {
	Code string   `json:"code"`
	Src  string   `json:"src"`
	Tags []string `json:"tags"`
}

// GetAllForClient возвращает все фото (code, url, tags) для выгрузки на фронт.
func (r *Repo) GetAllForClient() ([]ClientPhoto, error) {
	rows, err := r.DB.Query(`
		SELECT code, path, tags 
		FROM photos 
		WHERE role = 'lesson'
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ClientPhoto
	for rows.Next() {
		var code, path string
		var tags []string
		if err := rows.Scan(&code, &path, pq.Array(&tags)); err != nil {
			continue
		}
		out = append(out, ClientPhoto{
			Code: code,
			Src:  r.PathToURL(path),
			Tags: tags,
		})
	}
	return out, rows.Err()
}

// ─── Practice ─────────────────────────────────────────────

type PracticeTopic struct {
	ID          string             `json:"id"`
	Title       string             `json:"title"`
	Description string             `json:"description"`
	Slots       json.RawMessage    `json:"slots"`
	Exercises   []PracticeExercise `json:"exercises"`
}

type PracticeExercise struct {
	ID      string          `json:"id"`
	Format  string          `json:"format"`
	Level   int             `json:"level"`
	Content json.RawMessage `json:"content"`
}
// GetPracticeTopics возвращает все темы практики вместе с упражнениями.
func (r *Repo) GetPracticeTopics() ([]PracticeTopic, error) {
	rows, err := r.DB.Query(`
		SELECT t.id, t.title, t.description, t.slots,
		       e.id, e.format, e.level, e.content
		FROM practice_topics t
		LEFT JOIN practice_exercises e ON t.id = e.topic_id
			WHERE e.id IS NOT NULL  
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	topicsMap := make(map[string]*PracticeTopic)
	var order []string

	for rows.Next() {
		var (
			tID, tTitle, tDesc string
			tSlots             []byte
			eID, eFormat       sql.NullString
			eLevel             sql.NullInt64
			eContent           []byte
		)
		
		if err := rows.Scan(&tID, &tTitle, &tDesc, &tSlots, &eID, &eFormat, &eLevel, &eContent); err != nil {
			return nil, err
		}

		if _, exists := topicsMap[tID]; !exists {
			topicsMap[tID] = &PracticeTopic{
				ID: tID, Title: tTitle, Description: tDesc,
				Slots: tSlots, Exercises: []PracticeExercise{},
			}
			order = append(order, tID)
		}

		if eID.Valid {
			level := 1 // По умолчанию 1, если вдруг в базе NULL
			if eLevel.Valid {
				level = int(eLevel.Int64)
			}
			
			topicsMap[tID].Exercises = append(topicsMap[tID].Exercises, PracticeExercise{
				ID:      eID.String, 
				Format:  eFormat.String, 
				Level:   level, 
				Content: eContent,
			})
		}
	}

	var result []PracticeTopic
	for _, id := range order {
		result = append(result, *topicsMap[id])
	}
	return result, rows.Err()
}
// ─── Practice Admin ──────────────────────────────────────

func (r *Repo) SaveTopic(t PracticeTopic) error {
	_, err := r.DB.Exec(`
		INSERT INTO practice_topics (id, title, description, slots)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET
			title = EXCLUDED.title,
			description = EXCLUDED.description,
			slots = EXCLUDED.slots
	`, t.ID, t.Title, t.Description, t.Slots)
	return err
}

func (r *Repo) DeleteTopic(id string) error {
	_, err := r.DB.Exec(`DELETE FROM practice_topics WHERE id = $1`, id)
	return err
}
func (r *Repo) SaveExercise(e PracticeExercise, topicID string) error {
	_, err := r.DB.Exec(`
		INSERT INTO practice_exercises (id, topic_id, format, level, content)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (id) DO UPDATE SET
			topic_id = EXCLUDED.topic_id,
			format = EXCLUDED.format,
			level = EXCLUDED.level,
			content = EXCLUDED.content
	`, e.ID, topicID, e.Format, e.Level, e.Content)
	return err
}
func (r *Repo) DeleteExercise(id string) error {
	_, err := r.DB.Exec(`DELETE FROM practice_exercises WHERE id = $1`, id)
	return err
}