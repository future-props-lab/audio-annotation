package storage

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
)

type StopChecks struct {
	Business, Files, Rendering *sql.DB
	References                 interface{ ResumePending(context.Context) error }
	Dispatch                   interface {
		LifecycleBlockers(context.Context) ([]protocol.LifecycleBlocker, error)
	}
}

func (c StopChecks) Blockers(ctx context.Context) ([]protocol.LifecycleBlocker, error) {
	if c.References == nil || c.Dispatch == nil {
		return nil, fmt.Errorf("应用停止核查端口未配置")
	}
	if err := c.References.ResumePending(ctx); err != nil {
		return nil, err
	}
	remote, err := c.Dispatch.LifecycleBlockers(ctx)
	if err != nil {
		return nil, err
	}
	local, err := apphost.LifecycleBlockers(ctx, []apphost.LedgerCheck{
		{DB: c.Business, Table: "annotation_reference_mutations", Column: "state", Terminal: []string{"delivered", "aborted"}},
		{DB: c.Files, Table: "asset_reference_intents", Column: "state", Terminal: []string{"committed", "aborted"}},
		{DB: c.Files, Table: "asset_file_deletions", Column: "status", Terminal: []string{"completed", "failed"}},
	})
	if err != nil {
		return nil, err
	}
	return append(remote, local...), nil
}
