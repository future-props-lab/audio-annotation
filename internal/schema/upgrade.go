package schema

import (
	"context"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
)

func Upgrade(ctx context.Context, root string) error {
	return apphost.UpgradeBusiness(ctx, root, "dsh-audio-annotation", Registries())
}
