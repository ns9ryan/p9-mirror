package utils

import (
	"context"

	corei18n "oa.98ent.com/p9/common/i18n"
)

func TGOperatorGame(ctx context.Context, nameKey string) string {
	name := corei18n.TG(ctx, corei18n.CodeOperator, "game", nameKey)
	return name
}

func TGOperatorBase(ctx context.Context, nameKey string) string {
	name := corei18n.TG(ctx, corei18n.CodeOperator, "base", nameKey)
	return name
}
