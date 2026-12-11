package storage

import (
	"context"
	"database/sql"
	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

// GalgameSource is the narrow public read projection, not an internal document
// dump. Custom emotions, review state and unrelated project data stay here.
type GalgameSpeaker struct {
	ID string `json:"id"`
}
type GalgameSegment struct {
	ID        string                   `json:"id"`
	Start     int64                    `json:"start_ms"`
	End       int64                    `json:"end_ms"`
	Speakers  []string                 `json:"speaker_ids"`
	Text      string                   `json:"text"`
	Language  *string                  `json:"language"`
	Localized []document.LocalizedText `json:"localized_texts"`
}
type GalgameSource struct {
	ID       string           `json:"id"`
	Asset    string           `json:"asset_id"`
	Duration int64            `json:"duration_ms"`
	Revision int64            `json:"revision"`
	Speakers []GalgameSpeaker `json:"speakers"`
	Segments []GalgameSegment `json:"segments"`
}

func (s *Store) GalgameSource(ctx context.Context, owner, id string) (GalgameSource, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return GalgameSource{}, err
	}
	defer tx.Rollback()
	content, duration, err := readDocument(ctx, tx, owner, id)
	if err != nil {
		return GalgameSource{}, err
	}
	result := GalgameSource{ID: id, Duration: duration, Revision: content.Revision, Speakers: []GalgameSpeaker{}, Segments: []GalgameSegment{}}
	if err := tx.QueryRowContext(ctx, "SELECT asset_id FROM audio_annotation_projects WHERE owner_user_id=? AND id=?", owner, id).Scan(&result.Asset); err != nil {
		return result, err
	}
	for _, speaker := range content.Speakers {
		result.Speakers = append(result.Speakers, GalgameSpeaker{speaker.ID})
	}
	for _, segment := range content.Segments {
		result.Segments = append(result.Segments, GalgameSegment{segment.ID, segment.Start, segment.End, segment.SpeakerIDs, segment.Text, segment.Language, segment.LocalizedTexts})
	}
	return result, tx.Commit()
}
func (s *Store) GalgameAudioBinding(ctx context.Context, owner, project, asset string) error {
	var one int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM audio_annotation_projects WHERE owner_user_id=? AND id=? AND asset_id=?", owner, project, asset).Scan(&one)
	if err == sql.ErrNoRows {
		return fault.New(404, "source_audio_missing", "广播剧源音频不可用")
	}
	return err
}
