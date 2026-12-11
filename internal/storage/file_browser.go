package storage

import (
	"context"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
)

func (s *Store) FileProjects(ctx context.Context, owner string) ([]protocol.FileProjectSummary, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,title FROM audio_annotation_projects WHERE owner_user_id=? ORDER BY updated_at DESC,id", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []protocol.FileProjectSummary{}
	for rows.Next() {
		var p protocol.FileProjectSummary
		if err := rows.Scan(&p.ID, &p.Title); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}
