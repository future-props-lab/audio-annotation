package storage

import (
	"context"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
)

func (s *Store) FileProjects(ctx context.Context, owner string) ([]protocol.FileProjectSummary, error) {
	return assets.ScanFileProjects(s.db.QueryContext(ctx, "SELECT id,title FROM audio_annotation_projects WHERE owner_user_id=? ORDER BY updated_at DESC,id", owner))
}
