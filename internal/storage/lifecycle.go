package storage

import (
	"context"
	"database/sql"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/stopcheck"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
)

type StopChecks struct {
	Business, Files, Rendering *sql.DB
	References                 stopcheck.References
	Dispatch                   stopcheck.Dispatch
}

func (c StopChecks) Blockers(ctx context.Context) ([]protocol.LifecycleBlocker, error) {
	return stopcheck.WithDispatch(ctx, c.References, c.Dispatch, []stopcheck.Ledger{
		{DB: c.Business, Table: "annotation_reference_mutations", Column: "state", Terminal: []string{"delivered", "aborted"}},
		{DB: c.Files, Table: "asset_reference_intents", Column: "state", Terminal: []string{"committed", "aborted"}},
		{DB: c.Files, Table: "asset_file_deletions", Column: "status", Terminal: []string{"completed", "failed"}},
	})
}
