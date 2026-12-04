// Package media composes this application's independently owned Assets state.
package media

import (
	"context"
	"database/sql"
	"github.com/future-props-lab/fpl-core/apphost/assets"
)

type Asset = assets.Asset
type Store = assets.Store

func New(ctx context.Context, db *sql.DB, root string) (*Store, error) {
	return assets.New(ctx, db, root)
}
