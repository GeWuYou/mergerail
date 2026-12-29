package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// slowAdminWriteDeadline extends http.Server.WriteTimeout for slow administrative operations
// (database backups, encrypted offsite push/restore, diagnostics bundle assembly, and revert PRs).
const slowAdminWriteDeadline = 5 * time.Minute

func extendWriteDeadline(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	gc, ok := ctx.(*gin.Context)
	if !ok || gc == nil || gc.Writer == nil {
		return
	}
	rc := http.NewResponseController(gc.Writer)
	_ = rc.SetWriteDeadline(time.Now().Add(d))
}
