package registry

import (
	_ "embed"
	"strings"
	"sync"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
	log "github.com/sirupsen/logrus"
)

// Fork-only Codex models that the official router-for-me/models catalogs do not
// list yet. Remote refreshes replace the stored catalogs, and CI overwrites the
// embedded catalogs before building, so these entries live in separate files.
// They are merged into every catalog this package stores, but only when that
// catalog lacks the ID, so the official entry wins once upstream ships it.
// Remove an entry after upstream publishes the model.

//go:embed models/fork_models.json
var embeddedForkModelsJSON []byte

//go:embed models/fork_codex_client_models.json
var embeddedForkCodexClientModelsJSON []byte

type forkCodexClientModel struct {
	slug string
	raw  []byte
}

var (
	forkModelsOnce        sync.Once
	forkModels            staticModelsJSON
	forkCodexClientModels []forkCodexClientModel
)

func loadForkModels() {
	forkModelsOnce.Do(func() {
		if err := json.Unmarshal(embeddedForkModelsJSON, &forkModels); err != nil {
			log.Warnf("registry: failed to parse embedded fork_models.json: %v", err)
			forkModels = staticModelsJSON{}
		}
		var payload struct {
			Models []json.RawMessage `json:"models"`
		}
		if err := json.Unmarshal(embeddedForkCodexClientModelsJSON, &payload); err != nil {
			log.Warnf("registry: failed to parse embedded fork_codex_client_models.json: %v", err)
			return
		}
		for _, raw := range payload.Models {
			if slug := strings.TrimSpace(ojson.GetBytes(raw, "slug").String()); slug != "" {
				forkCodexClientModels = append(forkCodexClientModels, forkCodexClientModel{slug: slug, raw: raw})
			}
		}
	})
}

// addForkModels puts each fork Codex model that data lacks at the front of its tier.
func addForkModels(data *staticModelsJSON) {
	if data == nil {
		return
	}
	loadForkModels()
	data.CodexFree = prependMissingModels(data.CodexFree, forkModels.CodexFree)
	data.CodexTeam = prependMissingModels(data.CodexTeam, forkModels.CodexTeam)
	data.CodexPlus = prependMissingModels(data.CodexPlus, forkModels.CodexPlus)
	data.CodexPro = prependMissingModels(data.CodexPro, forkModels.CodexPro)
}

func prependMissingModels(models, fork []*ModelInfo) []*ModelInfo {
	var missing []*ModelInfo
	for _, model := range fork {
		if model != nil && findStaticModel(models, model.ID) == nil {
			missing = append(missing, cloneModelInfo(model))
		}
	}
	if len(missing) == 0 {
		return models
	}
	return append(missing, models...)
}

// addForkCodexClientModels appends each fork Codex client model whose slug the
// catalog lacks. It returns data unchanged when nothing is missing or the
// catalog has no models array, leaving the verdict to the caller's validation.
func addForkCodexClientModels(data []byte) []byte {
	loadForkModels()
	if len(forkCodexClientModels) == 0 {
		return data
	}
	models := ojson.GetBytes(data, "models")
	if !models.IsArray() {
		return data
	}
	present := make(map[string]struct{})
	models.ForEach(func(_, model ojson.Result) bool {
		present[strings.TrimSpace(model.Get("slug").String())] = struct{}{}
		return true
	})
	var doc *ojson.Doc
	for _, model := range forkCodexClientModels {
		if _, ok := present[model.slug]; ok {
			continue
		}
		if doc == nil {
			doc = ojson.NewDoc(data)
		}
		if errSet := doc.SetRawBytes("models.-1", model.raw); errSet != nil {
			log.Warnf("registry: failed to add fork Codex client model %s: %v", model.slug, errSet)
			return data
		}
	}
	if doc == nil {
		return data
	}
	return doc.Bytes()
}
