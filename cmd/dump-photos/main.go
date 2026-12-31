package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"sort"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if cfg.DatabaseURL == "" {
		log.Fatal("DATABASE_URL не задан")
	}

	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		log.Fatalf("ping db: %v", err)
	}

	out := os.Stdout

	// 1. Всего фото и по ролям
	fmt.Fprintln(out, "=== PHOTOS: total & by role ===")
	var total int
	if err := db.QueryRow(`SELECT count(*) FROM photos`).Scan(&total); err != nil {
		log.Fatalf("count: %v", err)
	}
	fmt.Fprintf(out, "total: %d\n", total)

	rows, err := db.Query(`SELECT role, count(*) FROM photos GROUP BY role ORDER BY 2 DESC`)
	if err != nil {
		log.Fatalf("roles: %v", err)
	}
	for rows.Next() {
		var role string
		var cnt int
		if err := rows.Scan(&role, &cnt); err != nil {
			log.Fatalf("scan role: %v", err)
		}
		fmt.Fprintf(out, "  role=%q count=%d\n", role, cnt)
	}
	rows.Close()

	// 2. Примеры кодов и scores
	fmt.Fprintln(out, "\n=== PHOTOS: sample rows (10) ===")
	rows, err = db.Query(`
		SELECT code, role,
		       COALESCE(teaching_score_person, 0),
		       COALESCE(teaching_score_garment, 0),
		       cardinality(tags)
		FROM photos
		ORDER BY id
		LIMIT 10
	`)
	if err != nil {
		log.Fatalf("sample: %v", err)
	}
	for rows.Next() {
		var code, role string
		var sp, sg float64
		var tagCount int
		if err := rows.Scan(&code, &role, &sp, &sg, &tagCount); err != nil {
			log.Fatalf("scan sample: %v", err)
		}
		fmt.Fprintf(out, "  code=%-20s role=%-10s person=%.2f garment=%.2f tags=%d\n",
			code, role, sp, sg, tagCount)
	}
	rows.Close()

	// 3. Все уникальные теги + частота
	fmt.Fprintln(out, "\n=== TAGS: все уникальные с частотой ===")
	rows, err = db.Query(`
		SELECT tag, count(*) AS cnt
		FROM photos, unnest(tags) AS tag
		GROUP BY tag
		ORDER BY cnt DESC, tag ASC
	`)
	if err != nil {
		log.Fatalf("tags: %v", err)
	}
	tagCounts := map[string]int{}
	for rows.Next() {
		var tag string
		var cnt int
		if err := rows.Scan(&tag, &cnt); err != nil {
			log.Fatalf("scan tag: %v", err)
		}
		tagCounts[tag] = cnt
	}
	rows.Close()

	// префиксы тегов
	prefixes := map[string]int{}
	for tag, cnt := range tagCounts {
		prefix := "no_prefix"
		for i, c := range tag {
			if c == ':' {
				prefix = tag[:i]
				break
			}
		}
		prefixes[prefix] += cnt
	}

	fmt.Fprintf(out, "уникальных тегов: %d\n", len(tagCounts))
	fmt.Fprintln(out, "\n-- по префиксам --")
	keys := make([]string, 0, len(prefixes))
	for k := range prefixes {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return prefixes[keys[i]] > prefixes[keys[j]]
	})
	for _, k := range keys {
		fmt.Fprintf(out, "  %-15s всего показов: %d\n", k, prefixes[k])
	}

	fmt.Fprintln(out, "\n-- топ 60 тегов --")
	type kv struct {
		k string
		v int
	}
	list := make([]kv, 0, len(tagCounts))
	for k, v := range tagCounts {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].v != list[j].v {
			return list[i].v > list[j].v
		}
		return list[i].k < list[j].k
	})
	for i, e := range list {
		if i >= 60 {
			break
		}
		fmt.Fprintf(out, "  %4d  %s\n", e.v, e.k)
	}

	// 4. Сколько фото имеют scores
	fmt.Fprintln(out, "\n=== SCORES ===")
	var hasPerson, hasGarment int
	db.QueryRow(`SELECT count(*) FROM photos WHERE teaching_score_person IS NOT NULL`).Scan(&hasPerson)
	db.QueryRow(`SELECT count(*) FROM photos WHERE teaching_score_garment IS NOT NULL`).Scan(&hasGarment)
	fmt.Fprintf(out, "  с person score:  %d\n", hasPerson)
	fmt.Fprintf(out, "  с garment score: %d\n", hasGarment)
}
