package neurocats

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"richmond-api/internal/api/auth"
	e "richmond-api/internal/api/errors"
	"richmond-api/internal/db"
)

const activeLimit = 3

var errQueueFull = errors.New("active generation limit reached")

type queueDB interface {
	db.DBTX
	Begin(context.Context) (pgx.Tx, error)
}

type handler struct {
	queries *db.Queries
	conn    queueDB
}

func Register(group *gin.RouterGroup, conn queueDB, token string) {
	h := handler{queries: db.New(conn), conn: conn}
	group.GET("/status", h.status)
	jobs := group.Group("/jobs", auth.Middleware(h.queries))
	jobs.POST("", h.enqueue)
	jobs.GET("", h.history)
	jobs.GET("/:id/image", h.image)
	worker := group.Group("/worker", workerAuth(token))
	worker.POST("/poll", h.poll)
	worker.POST("/result", h.result)
	worker.POST("/fail", h.fail)
}

type WorkerStatus struct {
	Status string `json:"status" binding:"required" enums:"offline,ready,busy,gpu_unavailable"`
	// Number of waiting jobs, excluding the job currently running.
	QueuedCount int64 `json:"queuedCount" binding:"required" minimum:"0"`
	// Maximum number of queued or running jobs per account.
	ActiveLimit int `json:"activeLimit" binding:"required" minimum:"1"`
}

// @Summary Get mood generator availability and queue length
// @ID moodWorkerStatus
// @Tags neurocats
// @Success 200 {object} WorkerStatus
// @Router /api/v1/neurocats/status [get]
func (h handler) status(c *gin.Context) {
	row, err := h.queries.MoodWorkerStatus(c.Request.Context())
	if err != nil {
		e.InternalError(c, "failed to check worker")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, WorkerStatus{Status: row.Status, QueuedCount: row.QueuedCount, ActiveLimit: activeLimit})
}

type MoodRequest struct {
	PhotoKey string `json:"photoKey" binding:"required,max=1024"`
	Mood     string `json:"mood" binding:"required,oneof=angry happy scared tired judging zoomies guilty"`
}

// @Summary Queue a mood edit of one of your cat photos
// @ID enqueueMood
// @Tags neurocats
// @Accept json
// @Param Authorization header string true "Bearer token"
// @Param request body MoodRequest true "Photo and preset"
// @Success 202
// @Failure 400,401,404,409 {object} e.ErrorResponse
// @Router /api/v1/neurocats/jobs [post]
func (h handler) enqueue(c *gin.Context) {
	var req MoodRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	if c.ShouldBindJSON(&req) != nil {
		e.BadRequest(c, "invalid photo or mood")
		return
	}
	ctx := c.Request.Context()
	userID := c.GetInt32("user_id")
	err := pgx.BeginFunc(ctx, h.conn, func(tx pgx.Tx) error {
		q := h.queries.WithTx(tx)
		// Serialize enqueues for this account so concurrent requests see each other's inserts.
		if _, err := q.LockMoodOwner(ctx, userID); err != nil {
			return err
		}
		count, err := q.CountActiveMoodJobs(ctx, userID)
		if err != nil {
			return err
		}
		if count >= activeLimit {
			return errQueueFull
		}
		_, err = q.EnqueueMood(ctx, db.EnqueueMoodParams{UserID: userID, PhotoKey: req.PhotoKey, Mood: req.Mood})
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		e.NotFound(c, "cat photo not found")
	case errors.Is(err, errQueueFull):
		e.Conflict(c, errQueueFull.Error())
	case err != nil:
		e.InternalError(c, "failed to enqueue mood")
	default:
		c.Status(http.StatusAccepted)
	}
}

type Job struct {
	ID        int32     `json:"id" binding:"required"`
	CatName   string    `json:"catName" binding:"required"`
	Mood      string    `json:"mood" binding:"required"`
	PhotoKey  string    `json:"photoKey" binding:"required"`
	Status    string    `json:"status" binding:"required"`
	CreatedAt time.Time `json:"createdAt" binding:"required"`
}

// @Summary List your recent mood edits
// @ID moodHistory
// @Tags neurocats
// @Param Authorization header string true "Bearer token"
// @Success 200 {array} Job
// @Router /api/v1/neurocats/jobs [get]
func (h handler) history(c *gin.Context) {
	rows, err := h.queries.ListMoodJobs(c.Request.Context(), c.GetInt32("user_id"))
	if err != nil {
		e.InternalError(c, "failed to load mood jobs")
		return
	}
	jobs := make([]Job, 0, len(rows))
	for _, row := range rows {
		jobs = append(jobs, Job{row.ID, row.CatName, row.Mood, row.PhotoKey, row.Status, row.CreatedAt.Time})
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, jobs)
}

// @Summary Download your generated photo
// @ID moodImage
// @Tags neurocats
// @Param Authorization header string true "Bearer token"
// @Param id path int true "Job ID"
// @Produce image/jpeg
// @Success 200 {file} binary
// @Router /api/v1/neurocats/jobs/{id}/image [get]
func (h handler) image(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 32)
	if err != nil || id < 1 {
		e.BadRequest(c, "invalid job id")
		return
	}
	image, err := h.queries.GetMoodImage(c.Request.Context(), db.GetMoodImageParams{
		ID: int32(id), UserID: c.GetInt32("user_id"),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		e.NotFound(c, "image not found")
		return
	}
	if err != nil {
		e.InternalError(c, "failed to load image")
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Data(http.StatusOK, "image/jpeg", image)
}
