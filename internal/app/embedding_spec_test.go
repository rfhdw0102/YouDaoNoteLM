package app

import (
	"testing"

	"YoudaoNoteLm/internal/model/entity"
)

func TestEmbeddingSpecIdentityTracksConfigAndDimension(t *testing.T) {
	dim := 3
	cfg := &entity.UserConfig{Provider: "openai", APIURL: "https://example.invalid", Model: "embed-a", APIKey: "fictional-a", Dimensions: &dim}
	first := newEmbeddingSpec(cfg, nil)
	cfg.APIKey = "fictional-b"
	second := newEmbeddingSpec(cfg, nil)
	if first.Identity == second.Identity {
		t.Fatal("credential rotation must invalidate cached components")
	}
	if first.Identity == "" || first.Dimension != 3 {
		t.Fatalf("unexpected embedding spec: %+v", first)
	}
}
