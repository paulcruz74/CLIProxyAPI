package registry

import (
	"testing"

	"github.com/MoeForge/moego/json"
)

const forkModelID = "gpt-6.3-astra"

func restoreModelsCatalog(t *testing.T) {
	t.Helper()
	original := getModels()
	t.Cleanup(func() {
		modelsCatalogStore.mu.Lock()
		modelsCatalogStore.data = original
		modelsCatalogStore.mu.Unlock()
	})
}

func countModelID(models []*ModelInfo, id string) (int, *ModelInfo) {
	count := 0
	var found *ModelInfo
	for _, model := range models {
		if model != nil && model.ID == id {
			count++
			found = model
		}
	}
	return count, found
}

func TestForkModelsSurviveCatalogRefresh(t *testing.T) {
	restoreModelsCatalog(t)

	// A remote catalog that does not list the fork model yet.
	remote := []byte(`{
		"codex-free": [{"id": "gpt-6-luna"}],
		"codex-team": [{"id": "gpt-6.2-astra"}],
		"codex-plus": [{"id": "gpt-6.2-astra"}],
		"codex-pro": [{"id": "gpt-6.2-astra"}]
	}`)
	if _, err := publishCatalogBytes(remote); err != nil {
		t.Fatalf("publish catalog: %v", err)
	}

	for name, models := range map[string][]*ModelInfo{
		"team": GetCodexTeamModels(),
		"plus": GetCodexPlusModels(),
		"pro":  GetCodexProModels(),
	} {
		count, model := countModelID(models, forkModelID)
		if count != 1 {
			t.Fatalf("codex %s has %d %s entries, want 1", name, count, forkModelID)
		}
		if model.DisplayName != "GPT 6.3 Astra" || model.Thinking == nil || len(model.Thinking.Levels) == 0 {
			t.Fatalf("codex %s %s = %+v, want the fork definition", name, forkModelID, model)
		}
		if other, _ := countModelID(models, "gpt-6.2-astra"); other != 1 {
			t.Fatalf("codex %s lost the catalog's own models", name)
		}
	}
	if count, _ := countModelID(GetCodexFreeModels(), forkModelID); count != 0 {
		t.Fatalf("codex free lists %s, want it absent", forkModelID)
	}
	if info := LookupStaticModelInfo(forkModelID); info == nil {
		t.Fatalf("LookupStaticModelInfo(%q) = nil after refresh", forkModelID)
	}
}

func TestForkModelsYieldToCatalogEntry(t *testing.T) {
	restoreModelsCatalog(t)

	remote := []byte(`{
		"codex-team": [{"id": "gpt-6.2-astra"}],
		"codex-pro": [{"id": "gpt-6.2-astra"}, {"id": "gpt-6.3-astra", "display_name": "Upstream Astra"}]
	}`)
	if _, err := publishCatalogBytes(remote); err != nil {
		t.Fatalf("publish catalog: %v", err)
	}

	count, model := countModelID(GetCodexProModels(), forkModelID)
	if count != 1 || model.DisplayName != "Upstream Astra" {
		t.Fatalf("codex pro %s count = %d, model = %+v; want only the catalog entry", forkModelID, count, model)
	}
	if count, _ = countModelID(GetCodexTeamModels(), forkModelID); count != 1 {
		t.Fatalf("codex team has %d %s entries, want the fork entry", count, forkModelID)
	}
}

func TestForkCodexClientModelsSurviveCatalogRefresh(t *testing.T) {
	original, _ := GetCodexClientModelsSnapshot()
	t.Cleanup(func() {
		if _, err := loadCodexClientModelsFromBytes(original, "test cleanup"); err != nil {
			t.Fatalf("restore original catalog: %v", err)
		}
	})
	if err := ValidateCodexClientModelsJSON(embeddedForkCodexClientModelsJSON); err != nil {
		t.Fatalf("embedded fork Codex client catalog is invalid: %v", err)
	}

	slugs := func() map[string]map[string]any {
		t.Helper()
		data, _ := GetCodexClientModelsSnapshot()
		var payload codexClientModelsPayload
		if err := json.Unmarshal(data, &payload); err != nil {
			t.Fatalf("decode catalog: %v", err)
		}
		bySlug := make(map[string]map[string]any, len(payload.Models))
		for _, model := range payload.Models {
			slug, _ := model["slug"].(string)
			if _, dup := bySlug[slug]; dup {
				t.Fatalf("catalog lists %s twice", slug)
			}
			bySlug[slug] = model
		}
		return bySlug
	}

	// A remote catalog that does not list the fork model yet.
	if _, err := loadCodexClientModelsFromBytes(testCodexClientCatalog(t, testCodexClientModel("gpt-5.5", 1)), "test"); err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	models := slugs()
	if _, ok := models["gpt-5.5"]; !ok {
		t.Fatal("catalog lost its own model")
	}
	if model, ok := models[forkModelID]; !ok || model["display_name"] != "GPT-6.3-Astra" {
		t.Fatalf("catalog %s = %v, want the fork template", forkModelID, model)
	}
	if !CodexClientModelUsesResponsesLite(forkModelID) {
		t.Fatalf("%s does not use Responses Lite", forkModelID)
	}

	// Once the remote catalog lists the model, its entry wins.
	upstream := testCodexClientModel(forkModelID, 2)
	upstream["display_name"] = "Upstream Astra"
	if _, err := loadCodexClientModelsFromBytes(testCodexClientCatalog(t, testCodexClientModel("gpt-5.5", 1), upstream), "test"); err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	if model := slugs()[forkModelID]; model["display_name"] != "Upstream Astra" {
		t.Fatalf("catalog %s = %v, want the remote entry", forkModelID, model)
	}
}
