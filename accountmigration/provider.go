// Package accountmigration registers the application's stopped storage adapter.
package accountmigration

import (
	"context"
	"github.com/future-props-lab/audio-annotation/internal/schema"
	"github.com/future-props-lab/fpl-core/packages/go/accountmerge"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/workshopschema"
	"github.com/future-props-lab/fpl-core/packages/go/embedded"
	"os"
	"path/filepath"
)

func Provider() accountmerge.Provider {
	return accountmerge.Provider{App: "dsh-audio-annotation", Service: "annotation", Projects: "audio_annotation_projects", Port: 9366, Open: schema.Open, UpgradeBusiness: schema.Upgrade, LegacyInitializeRoot: initializeLegacyRoot, LegacyInitializeDatabases: schema.Initialize, LegacyCopyDatabases: copyLegacyDatabases, Restricted: []string{}}
}

func copyLegacyDatabases(ctx context.Context, source, target, from, to string) error {
	return workshopschema.ImportLegacyDatabases(ctx, source, target, schema.Registries(), from, to, "annotation_migration_receipts", "rendering_migration_receipts", "asset_migration_receipts")
}

func initializeLegacyRoot(ctx context.Context, root string) error {
	d := apphost.Definition{ApplicationID: "dsh-audio-annotation", Version: "0.6.0-dev", Port: 9366, Editors: true, Embedded: embedded.Provider{}, Initialize: func(ctx context.Context, root string) error {
		if err := schema.Initialize(ctx, root); err != nil {
			return err
		}
		if err := dispatch.Initialize(ctx, root); err != nil {
			return err
		}
		return os.Mkdir(filepath.Join(root, "staging"), 0700)
	}}
	return d.InitializeAccountTransferRoot(ctx, root)
}
