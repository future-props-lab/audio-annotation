package storage

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestGalgameReadProjectionIsOwnedConsistentAndNarrow(t *testing.T) {
	store, db := fixture(t)
	ctx := context.Background()
	if _, err := db.Exec(`UPDATE audio_annotation_documents SET speakers='[{"id":"speaker","name":"Name remains private","color":"#000000"}]',segments='[{"id":"seg1","start_ms":0,"end_ms":2000,"speaker_ids":["speaker"],"text":"原文","emotion":"private-label","localized_texts":[{"language":"zh","text":"中文"}],"status":"reviewed"}]',revision=7 WHERE project_id='project'`); err != nil {
		t.Fatal(err)
	}
	source, err := store.GalgameSource(ctx, "owner", "project")
	if err != nil {
		t.Fatal(err)
	}
	if source.ID != "project" || source.Asset != "synthetic-audio" || source.Revision != 7 || source.Duration != 2000 || len(source.Segments) != 1 || source.Segments[0].Speakers[0] != "speaker" || source.Segments[0].Localized[0].Text != "中文" {
		t.Fatal("projection changed content or revision")
	}
	raw, _ := json.Marshal(source)
	for _, private := range []string{"Name remains private", "private-label", "reviewed", "owner", "updated_at", "custom_emotions"} {
		if strings.Contains(string(raw), private) {
			t.Fatal("unrelated source state exposed")
		}
	}
	if _, err := store.GalgameSource(ctx, "other-owner", "project"); err == nil {
		t.Fatal("foreign annotation exposed")
	}
	if err := store.GalgameAudioBinding(ctx, "owner", "project", "synthetic-audio"); err != nil {
		t.Fatal(err)
	}
	for _, scope := range [][3]string{{"other-owner", "project", "synthetic-audio"}, {"owner", "project", "unrelated-audio"}, {"owner", "missing", "synthetic-audio"}} {
		if err := store.GalgameAudioBinding(ctx, scope[0], scope[1], scope[2]); err == nil {
			t.Fatal("unbound source original exposed")
		}
	}
}
