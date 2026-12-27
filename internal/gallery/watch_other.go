//go:build !linux

package gallery

import "context"

func (g *Gallery) watch(ctx context.Context) {}
