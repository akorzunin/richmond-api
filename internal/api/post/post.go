package post

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"

	e "richmond-api/internal/api/errors"
	"richmond-api/internal/api/fileutil"
	"richmond-api/internal/api/tx"
	"richmond-api/internal/db"
)

// Querier defines the database operations needed by post handler
type Querier interface {
	GetCatByID(ctx context.Context, catID int32) (db.Cat, error)
	CreatePost(ctx context.Context, params db.CreatePostParams) (db.Post, error)
	GetPostByID(ctx context.Context, postID int32) (db.Post, error)
	ListPosts(ctx context.Context, params db.ListPostsParams) ([]db.Post, error)
	UpdatePost(ctx context.Context, params db.UpdatePostParams) (db.Post, error)
	DeletePost(ctx context.Context, params db.DeletePostParams) (int32, error)
	CreateFile(ctx context.Context, params db.CreateFileParams) (db.File, error)
	GetFilesByPostID(ctx context.Context, postID pgtype.Int4) ([]db.File, error)
	WithTx(tx tx.TxRunner) db.TxQuerier
}

// PostHandler handles post-related API endpoints
type PostHandler struct {
	queries       Querier
	db            tx.Pool
	s3            fileutil.S3Uploader
	bucket        string
	fileProcessor *fileutil.FileProcessor
}

// NewPostHandler creates a new PostHandler
func NewPostHandler(
	queries Querier,
	s3 fileutil.S3Uploader,
	bucket string,
	database ...tx.Pool,
) *PostHandler {
	var dbPool tx.Pool
	if len(database) > 0 {
		dbPool = database[0]
	}
	fp := fileutil.NewFileProcessor(s3, bucket, "post/")
	return &PostHandler{
		queries:       queries,
		db:            dbPool,
		s3:            s3,
		bucket:        bucket,
		fileProcessor: fp,
	}
}

// CreatePostRequest represents the JSON data for creating a post
type CreatePostRequest struct {
	CatID string `json:"catId"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// PostResponse represents a post
type PostResponse struct {
	PostID    string                  `json:"postId"`
	CatID     string                  `json:"catId"`
	UserID    int32                   `json:"userId"`
	Title     string                  `json:"title"`
	Body      string                  `json:"body"`
	Photos    []fileutil.FileMetadata `json:"photos"`
	CreatedAt string                  `json:"createdAt"`
}

// FileMetadata is re-exported from fileutil for convenience
type FileMetadata = fileutil.FileMetadata

// UpdatePostRequest represents the JSON data for updating a post
type UpdatePostRequest struct {
	Title *string `json:"title,omitempty"`
	Body  *string `json:"body,omitempty"`
}

// ListPostsResponse represents the response for listing posts
type ListPostsResponse struct {
	Posts  []PostResponse `json:"posts"`
	Limit  int32          `json:"limit"`
	Offset int32          `json:"offset"`
	Total  int32          `json:"total"`
}

// postResponseFromDB converts a db.Post to PostResponse
func postResponseFromDB(post db.Post, files []db.File) PostResponse {
	var createdAt string
	if post.CreatedAt.Valid {
		createdAt = post.CreatedAt.Time.Format("2006-01-02T15:04:05Z")
	}

	var photos []fileutil.FileMetadata
	for _, f := range files {
		photos = append(photos, fileutil.MetadataFromStoredObject(
			f.Key,
			f.Url,
			int(f.Width),
			int(f.Height),
			f.Size,
			f.Type,
		))
	}
	// Initialize empty slice instead of nil for JSON array
	if photos == nil {
		photos = []fileutil.FileMetadata{}
	}

	return PostResponse{
		PostID:    strconv.FormatInt(int64(post.PostID), 10),
		CatID:     strconv.FormatInt(int64(post.CatID), 10),
		UserID:    post.UserID,
		Title:     post.Title,
		Body:      post.Body,
		Photos:    photos,
		CreatedAt: createdAt,
	}
}

// CreatePost handles POST /api/v1/post/new
// @Summary Create a new post
// @Description Creates a new post for a cat with photos (multipart/form-data)
// @Tags post
// @Accept multipart/form-data
// @Produce json
// @Param data formData string true "JSON post data"
// @Param file formData []file true "Photo files"
// @Success 201 {object} PostResponse
// @Failure 400 {object} e.ErrorResponse
// @Failure 401 {object} e.ErrorResponse
// @Failure 404 {object} e.ErrorResponse
// @Failure 403 {object} e.ErrorResponse
// @Router /api/v1/post/new [post]
// @Security BearerAuth
// @Param Authorization header string true "Insert your access token" default(Bearer <Add access token here>)
func (h *PostHandler) CreatePost(c *gin.Context) {
	ctx := c.Request.Context()

	anyUserID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, e.ErrorResponse{Error: "unauthorized"})
		return
	}
	userID := anyUserID.(int32)

	if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "failed to parse multipart form"},
		)
		return
	}

	// Extract JSON from "data" form field
	dataField := c.PostForm("data")
	if dataField == "" {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "missing post data"},
		)
		return
	}
	var req CreatePostRequest
	if err := json.Unmarshal([]byte(dataField), &req); err != nil {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: fmt.Sprintf("invalid json: %v", err)},
		)
		return
	}

	// Validate required fields
	if strings.TrimSpace(req.CatID) == "" {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "cat_id is required"},
		)
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "title is required"},
		)
		return
	}

	// Parse cat_id
	catID, err := strconv.ParseInt(req.CatID, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "invalid cat_id"})
		return
	}

	// Fetch cat to validate ownership
	cat, err := h.queries.GetCatByID(ctx, int32(catID))
	if err != nil {
		c.JSON(http.StatusNotFound, e.ErrorResponse{Error: "cat not found"})
		return
	}

	// Allow cat owners and admins to create posts.
	isAdmin, _ := c.Get("is_admin")
	if cat.UserID != userID && isAdmin != true {
		c.JSON(
			http.StatusForbidden,
			e.ErrorResponse{Error: "you do not own this cat"},
		)
		return
	}

	// Guard clause: ensure required services are available before operations
	if h.s3 == nil {
		e.InternalError(c, "S3 client not configured")
		return
	}

	// Create post first
	post, err := h.queries.CreatePost(ctx, db.CreatePostParams{
		UserID: userID,
		CatID:  cat.CatID,
		Title:  strings.TrimSpace(req.Title),
		Body:   req.Body,
	})
	if err != nil {
		e.InternalError(c, "failed to create post")
		return
	}

	// Process and save files (if any)
	var postFiles []fileutil.FileMetadata
	uploaded := make([]*fileutil.FileMetadata, 0)
	completed := false
	defer func() {
		if completed {
			return
		}
		for _, photo := range uploaded {
			for _, key := range fileutil.StoredKeys(photo.Key, photo.URL) {
				if err := h.s3.Delete(ctx, key); err != nil {
					slog.Error("failed to delete uploaded S3 object", "key", key, "error", err)
				}
			}
		}
	}()
	form := c.Request.MultipartForm
	if form != nil && form.File != nil {
		files := form.File["file"]
		for _, file := range files {
			processedFile, err := h.fileProcessor.Process(file, userID)
			if err != nil {
				// Clean up: delete the post if file processing fails
				h.queries.DeletePost(ctx, db.DeletePostParams{
					PostID: post.PostID,
					UserID: userID,
				})
				c.JSON(
					http.StatusBadRequest,
					e.ErrorResponse{Error: err.Error()},
				)
				return
			}

			uploaded = append(uploaded, processedFile)

			fileRecord, err := h.queries.CreateFile(ctx, db.CreateFileParams{
				UserID:  userID,
				CatID:   pgtype.Int4{Int32: cat.CatID, Valid: true},
				PostID:  pgtype.Int4{Int32: post.PostID, Valid: true},
				Key:     processedFile.Key,
				Url:     processedFile.URL,
				Width:   int32(processedFile.Width),
				Height:  int32(processedFile.Height),
				Size:    processedFile.Size,
				Quality: "original",
				Type:    processedFile.Type,
				IsTitle: false,
			})
			if err != nil {
				// Clean up: delete the post and uploaded files
				h.queries.DeletePost(ctx, db.DeletePostParams{
					PostID: post.PostID,
					UserID: userID,
				})
				e.InternalError(c, "failed to save file: "+err.Error())
				return
			}

			postFiles = append(postFiles, fileutil.MetadataFromStoredObject(
				fileRecord.Key,
				fileRecord.Url,
				int(fileRecord.Width),
				int(fileRecord.Height),
				fileRecord.Size,
				fileRecord.Type,
			))
		}
	}

	completed = true
	c.JSON(http.StatusCreated, PostResponse{
		PostID:    strconv.FormatInt(int64(post.PostID), 10),
		CatID:     strconv.FormatInt(int64(post.CatID), 10),
		UserID:    post.UserID,
		Title:     post.Title,
		Body:      post.Body,
		Photos:    postFiles,
		CreatedAt: post.CreatedAt.Time.Format("2006-01-02T15:04:05Z"),
	})
}

// ListPosts handles GET /api/v1/post/all
// @Summary List all posts
// @Description Lists posts with pagination (no auth required)
// @Tags post
// @Produce json
// @Param limit query int false "Limit (default 20, max 100)"
// @Param offset query int false "Offset (default 0)"
// @Success 200 {object} ListPostsResponse
// @Router /api/v1/post/all [get]
func (h *PostHandler) ListPosts(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse query params with defaults
	limitStr := c.DefaultQuery("limit", "20")
	offsetStr := c.DefaultQuery("offset", "0")

	limit, err := strconv.ParseInt(limitStr, 10, 32)
	if err != nil || limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	offset, err := strconv.ParseInt(offsetStr, 10, 32)
	if err != nil || offset < 0 {
		offset = 0
	}

	// Fetch posts with pagination
	posts, err := h.queries.ListPosts(ctx, db.ListPostsParams{
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		e.InternalError(c, "failed to fetch posts: "+err.Error())
		return
	}

	// Build response
	var postResponses []PostResponse
	for _, post := range posts {
		files, err := h.queries.GetFilesByPostID(
			ctx,
			pgtype.Int4{Int32: post.PostID, Valid: true},
		)
		if err != nil {
			e.InternalError(c, "failed to fetch files: "+err.Error())
			return
		}
		postResponses = append(postResponses, postResponseFromDB(post, files))
	}

	if postResponses == nil {
		postResponses = []PostResponse{}
	}

	c.JSON(http.StatusOK, ListPostsResponse{
		Posts:  postResponses,
		Limit:  int32(limit),
		Offset: int32(offset),
		Total:  int32(len(posts)),
	})
}

// GetPost handles GET /api/v1/post/:id
// @Summary Get a post by ID
// @Description Gets a post by ID
// @Tags post
// @Produce json
// @Param id path int true "Post ID"
// @Success 200 {object} PostResponse
// @Failure 400 {object} e.ErrorResponse
// @Failure 404 {object} e.ErrorResponse
// @Router /api/v1/post/{id} [get]
func (h *PostHandler) GetPost(c *gin.Context) {
	ctx := c.Request.Context()

	idStr := c.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "invalid post id"})
		return
	}

	post, err := h.queries.GetPostByID(ctx, int32(id))
	if err != nil {
		c.JSON(http.StatusNotFound, e.ErrorResponse{Error: "post not found"})
		return
	}

	files, err := h.queries.GetFilesByPostID(
		ctx,
		pgtype.Int4{Int32: post.PostID, Valid: true},
	)
	if err != nil {
		e.InternalError(c, "failed to fetch files")
		return
	}

	c.JSON(http.StatusOK, postResponseFromDB(post, files))
}

// UpdatePost handles PUT /api/v1/post/:id
// @Summary Update a post
// @Description Updates a post by ID (auth required, must be owner or admin)
// @Tags post
// @Accept json
// @Produce json
// @Param id path int true "Post ID"
// @Param data body UpdatePostRequest true "Update data"
// @Success 200 {object} PostResponse
// @Failure 400 {object} e.ErrorResponse
// @Failure 401 {object} e.ErrorResponse
// @Failure 403 {object} e.ErrorResponse
// @Failure 404 {object} e.ErrorResponse
// @Router /api/v1/post/{id} [put]
// @Security BearerAuth
// @Param Authorization header string true "Insert your access token" default(Bearer <Add access token here>)
func (h *PostHandler) UpdatePost(c *gin.Context) {
	ctx := c.Request.Context()

	// Auth check
	anyUserID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, e.ErrorResponse{Error: "unauthorized"})
		return
	}
	userID := anyUserID.(int32)

	// Parse post ID from path
	idStr := c.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "invalid post id"})
		return
	}

	// Fetch post to check ownership
	post, err := h.queries.GetPostByID(ctx, int32(id))
	if err != nil {
		c.JSON(http.StatusNotFound, e.ErrorResponse{Error: "post not found"})
		return
	}

	// Ownership check
	isAdmin, _ := c.Get("is_admin")
	if post.UserID != userID && isAdmin != true {
		c.JSON(http.StatusForbidden, e.ErrorResponse{Error: "forbidden"})
		return
	}

	// Bind JSON
	var req UpdatePostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "invalid request body"},
		)
		return
	}

	// Validate title if provided
	if req.Title != nil && strings.TrimSpace(*req.Title) == "" {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "title cannot be empty"},
		)
		return
	}

	// Build update params
	updateParams := db.UpdatePostParams{
		PostID: post.PostID,
		Title:  post.Title,
		Body:   post.Body,
		UserID: userID,
	}

	if req.Title != nil {
		updateParams.Title = strings.TrimSpace(*req.Title)
	}
	if req.Body != nil {
		updateParams.Body = *req.Body
	}

	// Perform update
	updatedPost, err := h.queries.UpdatePost(ctx, updateParams)
	if err != nil {
		e.InternalError(c, "failed to update post")
		return
	}

	c.JSON(http.StatusOK, postResponseFromDB(updatedPost, []db.File{}))
}

// UpdatePostImages handles PUT /api/v1/post/:id/images
// @Summary Replace a post's photos
// @Description Replaces all photos attached to a post. Send no files to remove all photos.
// @Tags post
// @Accept multipart/form-data
// @Produce json
// @Param id path int true "Post ID"
// @Param file formData []file false "Photo files"
// @Success 200 {object} PostResponse
// @Failure 400 {object} e.ErrorResponse
// @Failure 401 {object} e.ErrorResponse
// @Failure 403 {object} e.ErrorResponse
// @Failure 404 {object} e.ErrorResponse
// @Router /api/v1/post/{id}/images [put]
// @Security BearerAuth
// @Param Authorization header string true "Insert your access token" default(Bearer <Add access token here>)
func (h *PostHandler) UpdatePostImages(c *gin.Context) {
	ctx := c.Request.Context()

	anyUserID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, e.ErrorResponse{Error: "unauthorized"})
		return
	}
	userID := anyUserID.(int32)

	id, err := strconv.ParseInt(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "invalid post id"})
		return
	}
	post, err := h.queries.GetPostByID(ctx, int32(id))
	if err != nil {
		c.JSON(http.StatusNotFound, e.ErrorResponse{Error: "post not found"})
		return
	}
	isAdmin, _ := c.Get("is_admin")
	if post.UserID != userID && isAdmin != true {
		c.JSON(http.StatusForbidden, e.ErrorResponse{Error: "forbidden"})
		return
	}

	if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "failed to parse multipart form"})
		return
	}
	var files []*multipart.FileHeader
	if c.Request.MultipartForm != nil {
		files = c.Request.MultipartForm.File["file"]
	}

	existingFiles, err := h.queries.GetFilesByPostID(ctx, pgtype.Int4{Int32: post.PostID, Valid: true})
	if err != nil {
		e.InternalError(c, "failed to fetch post files")
		return
	}
	if h.db == nil || (h.s3 == nil && (len(files) > 0 || len(existingFiles) > 0)) {
		e.InternalError(c, "image storage not configured")
		return
	}

	uploaded := make([]*fileutil.FileMetadata, 0, len(files))
	deleteUploaded := func() {
		for _, photo := range uploaded {
			for _, key := range fileutil.StoredKeys(photo.Key, photo.URL) {
				if err := h.s3.Delete(ctx, key); err != nil {
					slog.Error("failed to delete uploaded S3 object", "key", key, "error", err)
				}
			}
		}
	}
	for _, file := range files {
		photo, err := h.fileProcessor.Process(file, userID)
		if err != nil {
			deleteUploaded()
			c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: err.Error()})
			return
		}
		uploaded = append(uploaded, photo)
	}

	tx, err := h.db.Begin(ctx)
	if err != nil {
		deleteUploaded()
		e.InternalError(c, "failed to begin transaction")
		return
	}
	committed := false
	defer func() {
		if !committed {
			tx.Rollback(ctx)
		}
	}()
	txQueries := h.queries.WithTx(tx)
	if err := txQueries.DeleteFilesByPostID(ctx, pgtype.Int4{Int32: post.PostID, Valid: true}); err != nil {
		deleteUploaded()
		e.InternalError(c, "failed to replace post photos")
		return
	}

	newFiles := make([]db.File, 0, len(uploaded))
	for _, photo := range uploaded {
		file, err := txQueries.CreateFile(ctx, db.CreateFileParams{
			UserID:  post.UserID,
			CatID:   pgtype.Int4{Int32: post.CatID, Valid: true},
			PostID:  pgtype.Int4{Int32: post.PostID, Valid: true},
			Key:     photo.Key,
			Url:     photo.URL,
			Width:   int32(photo.Width),
			Height:  int32(photo.Height),
			Size:    photo.Size,
			Quality: "original",
			Type:    photo.Type,
			IsTitle: false,
		})
		if err != nil {
			deleteUploaded()
			e.InternalError(c, "failed to save post photo")
			return
		}
		newFiles = append(newFiles, file)
	}
	if err := tx.Commit(ctx); err != nil {
		e.InternalError(c, "failed to commit transaction")
		return
	}
	committed = true

	for _, file := range existingFiles {
		for _, key := range fileutil.StoredKeys(file.Key, file.Url) {
			if err := h.s3.Delete(ctx, key); err != nil {
				slog.Error("failed to delete replaced S3 object", "key", key, "error", err)
			}
		}
	}
	c.JSON(http.StatusOK, postResponseFromDB(post, newFiles))
}

// DeletePost handles DELETE /api/v1/post/:id
// @Summary Delete a post
// @Description Deletes a post by ID (auth required, must be owner or admin)
// @Tags post
// @Produce json
// @Param id path int true "Post ID"
// @Success 204
// @Failure 401 {object} e.ErrorResponse
// @Failure 403 {object} e.ErrorResponse
// @Failure 404 {object} e.ErrorResponse
// @Router /api/v1/post/{id} [delete]
// @Security BearerAuth
// @Param Authorization header string true "Insert your access token" default(Bearer <Add access token here>)
func (h *PostHandler) DeletePost(c *gin.Context) {
	ctx := c.Request.Context()

	// Auth check
	anyUserID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, e.ErrorResponse{Error: "unauthorized"})
		return
	}
	userID := anyUserID.(int32)

	// Parse post ID from path
	idStr := c.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "invalid post id"})
		return
	}

	// Fetch post to check ownership
	post, err := h.queries.GetPostByID(ctx, int32(id))
	if err != nil {
		c.JSON(http.StatusNotFound, e.ErrorResponse{Error: "post not found"})
		return
	}

	// Ownership check
	isAdmin, _ := c.Get("is_admin")
	if post.UserID != userID && isAdmin != true {
		c.JSON(http.StatusForbidden, e.ErrorResponse{Error: "forbidden"})
		return
	}

	// Fetch file keys before cascade delete removes them from DB
	files, err := h.queries.GetFilesByPostID(ctx, pgtype.Int4{Int32: post.PostID, Valid: true})
	if err != nil {
		slog.Error("failed to get files for post before deletion", "post_id", post.PostID, "error", err)
	}

	_, err = h.queries.DeletePost(ctx, db.DeletePostParams{
		PostID: post.PostID,
		UserID: userID,
	})
	if err != nil {
		slog.Error("failed to delete post", "post_id", post.PostID, "error", err)
		e.InternalError(c, "failed to delete post")
		return
	}

	// Clean up S3 objects - best effort, don't fail if S3 deletion errors
	if h.s3 != nil {
		for _, file := range files {
			for _, key := range fileutil.StoredKeys(file.Key, file.Url) {
				if err := h.s3.Delete(ctx, key); err != nil {
					slog.Error("failed to delete S3 object", "key", key, "error", err)
				}
			}
		}
	}

	c.Status(http.StatusNoContent)
}
