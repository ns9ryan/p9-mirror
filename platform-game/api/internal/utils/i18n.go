package utils

import (
	"context"

	corei18n "oa.98ent.com/p9/common/i18n"
)

func TGPlatformGame(ctx context.Context, nameKey string) string {
	name := corei18n.TG(ctx, corei18n.CodePlatform, "game", nameKey)
	return name
}

func TGPlatformBase(ctx context.Context, nameKey string) string {
	name := corei18n.TG(ctx, corei18n.CodePlatform, "base", nameKey)
	return name
}
