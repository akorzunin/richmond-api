package neurocats

import (
	"bytes"
	"crypto/subtle"
	"errors"
	"image/jpeg"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	e "richmond-api/internal/api/errors"
	"richmond-api/internal/db"
)

func workerAuth(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if token == "" || subtle.ConstantTimeCompare([]byte(c.GetHeader("Authorization")), []byte("Bearer "+token)) != 1 {
			c.AbortWithStatus(http.StatusUnauthorized)
		}
	}
}

// Polling keeps the desktop visible even when another application is using the GPU.
func (h handler) poll(c *gin.Context) {
	ctx := c.Request.Context()
	lease := c.GetHeader("X-Job-Lease")
	ready := lease == "" && c.Query("ready") == "true"
	if err := h.queries.MoodHeartbeat(ctx, ready); err != nil {
		e.InternalError(c, "failed to record heartbeat")
		return
	}
	if lease != "" {
		n, err := h.queries.RenewMoodLease(ctx, lease)
		leaseResponse(c, n, err)
		return
	}
	if err := h.queries.RecoverMoodJobs(ctx); err != nil {
		e.InternalError(c, "failed to recover jobs")
		return
	}
	if !ready {
		c.Status(http.StatusNoContent)
		return
	}
	job, err := h.queries.ClaimMoodJob(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		c.Status(http.StatusNoContent)
		return
	}
	if err != nil {
		e.InternalError(c, "failed to claim job")
		return
	}
	c.JSON(http.StatusOK, job)
}

func (h handler) result(c *gin.Context) {
	data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	if err != nil {
		e.BadRequest(c, "invalid or oversized result")
		return
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width*cfg.Height > 2_000_000 {
		e.BadRequest(c, "invalid JPEG dimensions")
		return
	}
	if _, err = jpeg.Decode(bytes.NewReader(data)); err != nil {
		e.BadRequest(c, "invalid JPEG")
		return
	}
	h.finish(c, "done", data)
}

func (h handler) fail(c *gin.Context) {
	h.finish(c, "failed", nil)
}

func (h handler) finish(c *gin.Context, status string, data []byte) {
	n, err := h.queries.FinishMoodJob(c.Request.Context(), db.FinishMoodJobParams{
		Status: status, Result: data, Lease: c.GetHeader("X-Job-Lease"),
	})
	leaseResponse(c, n, err)
}

func leaseResponse(c *gin.Context, n int64, err error) {
	switch {
	case err != nil:
		e.InternalError(c, "failed to update job")
	case n == 0:
		e.Conflict(c, "job lease expired")
	default:
		c.Status(http.StatusNoContent)
	}
}
