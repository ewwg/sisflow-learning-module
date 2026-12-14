// governance-bootstrap publishes only the three graph versions selected in
// config.json. It is an explicit operator command; the HTTP server never runs it.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/lib/pq"

	"github.com/sisflow/learning-module/internal/config"
	"github.com/sisflow/learning-module/internal/governance"
)

type example struct {
	file string
	kind governance.GraphType
}

func main() {
	examplesDir := flag.String("examples-dir", "governance/examples/v1", "directory containing the three Governance graph JSON examples")
	actorFlag := flag.String("actor", "", "audit actor (default: GOVERNANCE_BOOTSTRAP_ACTOR or governance-bootstrap)")
	timeout := flag.Duration("timeout", 30*time.Second, "overall bootstrap timeout")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if cfg.DatabaseURL == "" {
		log.Fatal("database_url is empty; set DATABASE_URL or configure it in config.json")
	}

	actor := *actorFlag
	if actor == "" {
		actor = os.Getenv("GOVERNANCE_BOOTSTRAP_ACTOR")
	}
	if actor == "" {
		actor = "governance-bootstrap"
	}

	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(4)
	if err := db.Ping(); err != nil {
		log.Fatalf("ping database: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	store := governance.NewGraphStore(db)
	items := []struct {
		kind governance.GraphType
		ref  governance.GraphReference
	}{
		{governance.GraphOrganization, cfg.Governance.Organization},
		{governance.GraphWorkflow, cfg.Governance.Workflow},
		{governance.GraphPolicy, cfg.Governance.Policy},
	}

	for _, selected := range items {
		// Published database versions are immutable and authoritative. Do not
		// compare them to an example file or attempt to rewrite them; resolve a
		// local example only when the selected version still needs publishing.
		_, existingStatus, existingErr := store.Get(ctx, selected.kind, selected.ref.GraphID, selected.ref.Version)
		if existingErr == nil && existingStatus == "published" {
			var drafts, published int
			err = db.QueryRowContext(ctx, `
				SELECT count(*) FILTER (WHERE event_type='graph_draft_created'),
				       count(*) FILTER (WHERE event_type='graph_published')
				FROM public.governance_graph_events
				WHERE graph_type=$1 AND graph_id=$2 AND graph_version=$3`,
				selected.kind, selected.ref.GraphID, selected.ref.Version,
			).Scan(&drafts, &published)
			if err != nil {
				log.Fatalf("verify audit events for %s/%s v%d: %v", selected.kind, selected.ref.GraphID, selected.ref.Version, err)
			}
			fmt.Printf("%s: %s/%s v%d status=published result=already_published audit(draft=%d,published=%d)\n",
				"database", selected.kind, selected.ref.GraphID, selected.ref.Version, drafts, published)
			continue
		}
		if existingErr != nil && !errors.Is(existingErr, governance.ErrGraphNotFound) {
			log.Fatalf("inspect configured %s graph %s v%d: %v", selected.kind, selected.ref.GraphID, selected.ref.Version, existingErr)
		}
		item, err := findSelectedExample(*examplesDir, selected.kind, selected.ref)
		if err != nil {
			log.Fatalf("resolve configured %s graph: %v", selected.kind, err)
		}
		path := filepath.Join(*examplesDir, item.file)
		raw, err := os.ReadFile(path)
		if err != nil {
			log.Fatalf("read %s: %v", path, err)
		}
		var identity struct {
			ContractVersion int    `json:"contract_version"`
			ID              string `json:"graph_id"`
			Version         int    `json:"version"`
		}
		if err := json.Unmarshal(raw, &identity); err != nil {
			log.Fatalf("decode identity in %s: %v", path, err)
		}
		doc := governance.Document{
			ContractVersion: identity.ContractVersion,
			GraphType:       item.kind,
			ID:              identity.ID,
			Version:         identity.Version,
			Definition:      json.RawMessage(raw),
		}
		if err := governance.ValidateDocument(doc, nil, nil); err != nil {
			log.Fatalf("validate %s: %v", path, err)
		}
		result, err := store.EnsurePublished(ctx, doc, actor)
		if err != nil {
			log.Fatalf("bootstrap %s: %v", path, err)
		}
		_, status, err := store.Get(ctx, item.kind, doc.ID, doc.Version)
		if err != nil {
			log.Fatalf("verify %s: %v", path, err)
		}
		if status != "published" {
			log.Fatalf("verify %s: expected published, got %q", path, status)
		}
		var drafts, published int
		err = db.QueryRowContext(ctx, `
			SELECT count(*) FILTER (WHERE event_type='graph_draft_created'),
			       count(*) FILTER (WHERE event_type='graph_published')
			FROM public.governance_graph_events
			WHERE graph_type=$1 AND graph_id=$2 AND graph_version=$3`,
			item.kind, doc.ID, doc.Version,
		).Scan(&drafts, &published)
		if err != nil {
			log.Fatalf("verify audit events for %s: %v", path, err)
		}
		if drafts < 1 || published < 1 {
			log.Fatalf("verify audit events for %s: expected draft and publish events, got draft=%d publish=%d", path, drafts, published)
		}
		fmt.Printf("%s: %s/%s v%d status=%s result=%s audit(draft=%d,published=%d)\n",
			item.file, item.kind, doc.ID, doc.Version, status, result, drafts, published)
	}
	fmt.Println("Configured Governance graph bootstrap completed successfully.")
}

// findSelectedExample resolves the configured immutable graph identity to one
// checked-in example. Bootstrap publishes only the three selected graph
// versions and does not attempt to rewrite unselected legacy examples.
func findSelectedExample(dir string, kind governance.GraphType, ref governance.GraphReference) (example, error) {
	if strings.TrimSpace(ref.GraphID) == "" || ref.Version < 1 {
		return example{}, fmt.Errorf("invalid selected graph reference %q v%d", ref.GraphID, ref.Version)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return example{}, err
	}
	prefix := string(kind)
	for _, path := range files {
		base := filepath.Base(path)
		if !strings.HasPrefix(base, prefix) {
			continue
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return example{}, readErr
		}
		var identity struct {
			ID      string `json:"graph_id"`
			Version int    `json:"version"`
		}
		if json.Unmarshal(raw, &identity) != nil {
			continue
		}
		if identity.ID == ref.GraphID && identity.Version == ref.Version {
			return example{file: base, kind: kind}, nil
		}
	}
	return example{}, fmt.Errorf("no checked-in example matches %s/%s v%d in %s", kind, ref.GraphID, ref.Version, dir)
}
