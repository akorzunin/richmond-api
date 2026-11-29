package cat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	e "richmond-api/internal/api/errors"
	"richmond-api/internal/api/fileutil"
	"richmond-api/internal/api/tx"
	"richmond-api/internal/db"
)

type Querier interface {
	CreateCat(ctx context.Context, params db.CreateCatParams) (db.Cat, error)
	GetCatByID(ctx context.Context, catID int32) (db.Cat, error)
	CreateFile(ctx context.Context, params db.CreateFileParams) (db.File, error)
	GetSessionByToken(ctx context.Context, token string) (db.Session, error)
	DeleteSession(ctx context.Context, token string) error
	DeleteUserSessions(ctx context.Context, userID int32) error
	ListCats(ctx context.Context, arg db.ListCatsParams) ([]db.Cat, error)
	GetCatOfWeek(ctx context.Context) (db.Cat, error)
	SetCatOfWeek(ctx context.Context, catID int32) (db.Cat, error)
	UpdateCat(ctx context.Context, arg db.UpdateCatParams) (db.Cat, error)
	DeleteCat(ctx context.Context, arg db.DeleteCatParams) error
	GetFilesByCatID(ctx context.Context, catID pgtype.Int4) ([]db.File, error)
	GetAllFilesByCatID(ctx context.Context, catID pgtype.Int4) ([]db.File, error)
	WithTx(tx tx.TxRunner) db.TxQuerier
}

// FileMetadata is re-exported from fileutil for convenience
type FileMetadata = fileutil.FileMetadata

// CreateCatRequest represents the JSON data for creating a cat
type CreateCatRequest struct {
	Name        string  `json:"name"`
	BirthDate   string  `json:"birthDate"`
	Breed       string  `json:"breed"`
	Habits      string  `json:"habits"`
	Description string  `json:"description"`
	Weight      float64 `json:"weight"`
}

// CreateCatResponse represents the response after creating a cat
type CreateCatResponse struct {
	CatID         string         `json:"catId"`
	TitlePhoto    FileMetadata   `json:"titlePhoto"`
	GalleryPhotos []FileMetadata `json:"galleryPhotos"`
}

// CatResponse represents a cat with photos
type CatResponse struct {
	CatID         int32          `json:"catId"`
	OwnerID       int32          `json:"ownerId"`
	Name          string         `json:"name"`
	BirthDate     string         `json:"birthDate"`
	Breed         string         `json:"breed"`
	Weight        float64        `json:"weight"`
	Habits        string         `json:"habits"`
	Description   string         `json:"description"`
	IsCatOfWeek   bool           `json:"isCatOfWeek"`
	CreatedAt     string         `json:"createdAt"`
	TitlePhoto    FileMetadata   `json:"titlePhoto"`
	GalleryPhotos []FileMetadata `json:"galleryPhotos"`
}

// UpdateCatRequest represents the JSON data for updating a cat (all fields optional)
type UpdateCatRequest struct {
	Name        *string  `json:"name,omitempty"`
	BirthDate   *string  `json:"birthDate,omitempty"`
	Breed       *string  `json:"breed,omitempty"`
	Habits      *string  `json:"habits,omitempty"`
	Description *string  `json:"description,omitempty"`
	Weight      *float64 `json:"weight,omitempty"`
}

// ListCatsResponse represents the response for listing cats
type ListCatsResponse struct {
	Cats   []CatResponse `json:"cats"`
	Limit  int32         `json:"limit"`
	Offset int32         `json:"offset"`
	Total  int32         `json:"total"`
}

type CatHandler struct {
	queries       Querier
	db            tx.Pool
	s3            fileutil.S3Uploader
	bucket        string
	fileProcessor *fileutil.FileProcessor
}

func NewCatHandler(
	queries Querier,
	db tx.Pool,
	s3Adapter fileutil.S3Uploader,
	bucket string,
) *CatHandler {
	fp := fileutil.NewFileProcessor(
		s3Adapter,
		bucket,
		"cat/",
	)
	return &CatHandler{
		queries:       queries,
		db:            db,
		s3:            s3Adapter,
		bucket:        bucket,
		fileProcessor: fp,
	}
}

// catResponseFromDB converts a db.Cat to CatResponse with optional file loading
func catResponseFromDB(cat db.Cat, files []db.File) CatResponse {
	var titlePhoto FileMetadata
	var galleryPhotos []FileMetadata

	if len(files) > 0 {
		titlePhoto = fileutil.MetadataFromStoredObject(
			files[0].Key,
			files[0].Url,
			int(files[0].Width),
			int(files[0].Height),
			files[0].Size,
			files[0].Type,
		)
		if len(files) > 1 {
			galleryPhotos = make([]FileMetadata, len(files)-1)
			for i, f := range files[1:] {
				galleryPhotos[i] = fileutil.MetadataFromStoredObject(
					f.Key,
					f.Url,
					int(f.Width),
					int(f.Height),
					f.Size,
					f.Type,
				)
			}
		}
	}

	var birthDate string
	if cat.BirthDate.Valid {
		birthDate = cat.BirthDate.Time.Format("2006-01-02")
	}

	var createdAt string
	if cat.CreatedAt.Valid {
		createdAt = cat.CreatedAt.Time.Format("2006-01-02T15:04:05Z")
	}

	return CatResponse{
		CatID:         cat.CatID,
		OwnerID:       cat.UserID,
		Name:          cat.Name,
		BirthDate:     birthDate,
		Breed:         cat.Breed,
		Weight:        cat.Weight,
		Habits:        cat.Habits,
		Description:   cat.Description,
		IsCatOfWeek:   cat.IsCatOfWeek,
		CreatedAt:     createdAt,
		TitlePhoto:    titlePhoto,
		GalleryPhotos: galleryPhotos,
	}
}

// GetCatOfWeek handles GET /api/v1/cat/of-week.
// @Summary Get the cat of the week
// @Tags cat
// @Produce json
// @Success 200 {object} CatResponse
// @Failure 404 {object} e.ErrorResponse
// @Router /api/v1/cat/of-week [get]
func (h *CatHandler) GetCatOfWeek(c *gin.Context) {
	cat, err := h.queries.GetCatOfWeek(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusNotFound, e.ErrorResponse{Error: "cat of the week not selected"})
		return
	}
	files, err := h.queries.GetFilesByCatID(c.Request.Context(), pgtype.Int4{Int32: cat.CatID, Valid: true})
	if err != nil {
		e.InternalError(c, "failed to fetch cat files")
		return
	}
	c.JSON(http.StatusOK, catResponseFromDB(cat, files))
}

// SetCatOfWeek handles PUT /api/v1/cat/:id/of-week.
// @Summary Set a cat of the week
// @Description Selects one cat to feature on the home page. Admin only.
// @Tags cat
// @Produce json
// @Param id path int true "Cat ID"
// @Success 200 {object} CatResponse
// @Failure 401 {object} e.ErrorResponse
// @Failure 403 {object} e.ErrorResponse
// @Failure 404 {object} e.ErrorResponse
// @Router /api/v1/cat/{id}/of-week [put]
// @Security BearerAuth
// @Param Authorization header string true "Insert your access token"
func (h *CatHandler) SetCatOfWeek(c *gin.Context) {
	if isAdmin, _ := c.Get("is_admin"); isAdmin != true {
		c.JSON(http.StatusForbidden, e.ErrorResponse{Error: "admin access required"})
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "invalid cat id"})
		return
	}
	ctx := c.Request.Context()
	tx, err := h.db.Begin(ctx)
	if err != nil {
		e.InternalError(c, "failed to begin cat of the week transaction")
		return
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()
	txQueries := h.queries.WithTx(tx)
	if err := txQueries.ResetCatOfWeek(ctx); err != nil {
		e.InternalError(c, "failed to reset cat of the week")
		return
	}
	cat, err := txQueries.SetCatOfWeek(ctx, int32(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, e.ErrorResponse{Error: "cat not found"})
			return
		}
		e.InternalError(c, "failed to set cat of the week")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		e.InternalError(c, "failed to commit cat of the week")
		return
	}
	committed = true
	files, err := h.queries.GetFilesByCatID(c.Request.Context(), pgtype.Int4{Int32: cat.CatID, Valid: true})
	if err != nil {
		e.InternalError(c, "failed to fetch cat files")
		return
	}
	c.JSON(http.StatusOK, catResponseFromDB(cat, files))
}

// CreateCat handles POST /api/v1/cat/new
// @Summary Create a new cat
// @Description Creates a new cat with photos (multipart/form-data)
// @Tags cat
// @Accept multipart/form-data
// @Produce json
// @Param data formData string true "JSON cat data"
// @Param file formData []file true "Photo files (first is title photo)"
// @Success 100 {object} CreateCatRequest "Cat data model"
// @Success 201 {object} CreateCatResponse
// @Failure 400 {object} e.ErrorResponse
// @Failure 401 {object} e.ErrorResponse
// @Router /api/v1/cat/new [post]
// @Security BearerAuth
// @Param Authorization header string true "Insert your access token" default(Bearer <Add access token here>)
func (h *CatHandler) CreateCat(c *gin.Context) {
	ctx := c.Request.Context()

	anyUserID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, e.ErrorResponse{Error: "unauthorized"})
		return
	}
	userID := anyUserID.(int32)
	if err := c.Request.ParseMultipartForm(32 << 20); err != nil { // 32MB max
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
			e.ErrorResponse{Error: "missing cat data"},
		)
		return
	}
	var req CreateCatRequest
	if err := json.Unmarshal([]byte(dataField), &req); err != nil {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: fmt.Sprintf("invalid json: %v", err)},
		)
		return
	}

	// Validate required fields
	if strings.TrimSpace(req.Name) == "" {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "name is required"},
		)
		return
	}
	if strings.TrimSpace(req.Description) == "" {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "description is required"},
		)
		return
	}
	if req.Weight < 0 {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "weight cannot be negative"},
		)
		return
	}

	form := c.Request.MultipartForm
	if form == nil || form.File == nil {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "title photo required"},
		)
		return
	}

	files := form.File["file"]
	if len(files) == 0 {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "title photo required"},
		)
		return
	}

	// Validate gallery photo count limit (first file is title photo, rest are gallery)
	if len(files) > 21 { // 1 title + 20 gallery max
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{
				Error: "too many files: maximum is 20 gallery photos",
			},
		)
		return
	}

	// Guard clause: ensure required services are available before DB operations
	if h.db == nil {
		e.InternalError(c, "database not configured")
		return
	}
	if h.s3 == nil {
		e.InternalError(c, "S3 client not configured")
		return
	}

	// Begin transaction
	tx, err := h.db.Begin(ctx)
	if err != nil {
		e.InternalError(c, "failed to begin transaction")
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
	committed := false
	defer func() {
		if !committed {
			deleteUploaded()
		}
		tx.Rollback(ctx)
	}()

	txQueries := h.queries.WithTx(tx)

	// Process title photo (first file)
	titlePhoto, err := h.fileProcessor.Process(files[0], userID)
	if err != nil {
		tx.Rollback(ctx)
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: err.Error()})
		return
	}

	uploaded = append(uploaded, titlePhoto)

	// Save title photo to DB with null cat_id
	titleFile, err := txQueries.CreateFile(ctx, db.CreateFileParams{
		UserID:  userID,
		CatID:   pgtype.Int4{Valid: false},
		PostID:  pgtype.Int4{Valid: false},
		Key:     titlePhoto.Key,
		Url:     titlePhoto.URL,
		Width:   int32(titlePhoto.Width),
		Height:  int32(titlePhoto.Height),
		Size:    titlePhoto.Size,
		Quality: "original",
		Type:    titlePhoto.Type,
		IsTitle: true,
	})
	if err != nil {
		tx.Rollback(ctx)
		e.InternalError(c, "failed to save title photo: "+err.Error())
		return
	}

	// Process gallery photos (remaining files, optional)
	var galleryPhotos []fileutil.FileMetadata
	var galleryFileIDs []int32
	for i := 1; i < len(files); i++ {
		photo, err := h.fileProcessor.Process(files[i], userID)
		if err != nil {
			tx.Rollback(ctx)
			c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: err.Error()})
			return
		}

		uploaded = append(uploaded, photo)

		galleryFile, err := txQueries.CreateFile(ctx, db.CreateFileParams{
			UserID:  userID,
			CatID:   pgtype.Int4{Valid: false},
			PostID:  pgtype.Int4{Valid: false},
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
			tx.Rollback(ctx)
			e.InternalError(c, "failed to save gallery photo: "+err.Error())
			return
		}

		galleryPhotos = append(galleryPhotos, *photo)
		galleryFileIDs = append(galleryFileIDs, galleryFile.ID)
	}

	// Parse birth_date if provided
	var birthDate pgtype.Date
	if req.BirthDate != "" {
		parsed, err := time.Parse("2006-01-02", req.BirthDate)
		if err != nil {
			tx.Rollback(ctx)
			c.JSON(
				http.StatusBadRequest,
				e.ErrorResponse{
					Error: "invalid birth_date format, use YYYY-MM-DD",
				},
			)
			return
		}
		birthDate = pgtype.Date{Time: parsed, Valid: true}
	} else {
		birthDate = pgtype.Date{Valid: false}
	}

	// Create cat record
	cat, err := txQueries.CreateCat(ctx, db.CreateCatParams{
		UserID:      userID,
		Name:        req.Name,
		BirthDate:   birthDate,
		Breed:       req.Breed,
		Weight:      req.Weight,
		Habits:      req.Habits,
		Description: req.Description,
	})
	if err != nil {
		tx.Rollback(ctx)
		e.InternalError(c, "failed to create cat: "+err.Error())
		return
	}

	// Update title photo with cat_id
	_, err = tx.Exec(
		ctx,
		"UPDATE files SET cat_id = $1 WHERE id = $2",
		cat.CatID,
		titleFile.ID,
	)
	if err != nil {
		tx.Rollback(ctx)
		e.InternalError(c, "failed to update title photo: "+err.Error())
		return
	}

	// Update gallery photos with cat_id
	for _, fileID := range galleryFileIDs {
		_, err = tx.Exec(
			ctx,
			"UPDATE files SET cat_id = $1 WHERE id = $2",
			cat.CatID,
			fileID,
		)
		if err != nil {
			tx.Rollback(ctx)
			e.InternalError(c, "failed to update gallery photo: "+err.Error())
			return
		}
	}

	// Commit transaction
	if err = tx.Commit(ctx); err != nil {
		e.InternalError(c, "failed to commit transaction")
		return
	}
	committed = true

	if galleryPhotos == nil {
		galleryPhotos = []FileMetadata{}
	}

	c.JSON(http.StatusCreated, CreateCatResponse{
		CatID:         fmt.Sprintf("%d", cat.CatID),
		TitlePhoto:    *titlePhoto,
		GalleryPhotos: galleryPhotos,
	})
}

// ListCats handles GET /api/v1/cat/all
// @Summary List all cats
// @Description Lists cats with pagination (no auth required)
// @Tags cat
// @Produce json
// @Param limit query int false "Limit (default 20, max 100)"
// @Param offset query int false "Offset (default 0)"
// @Success 200 {object} ListCatsResponse
// @Router /api/v1/cat/all [get]
func (h *CatHandler) ListCats(c *gin.Context) {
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

	// Fetch cats with pagination
	cats, err := h.queries.ListCats(ctx, db.ListCatsParams{
		Limit:  int32(limit),
		Offset: int32(offset),
	})
	if err != nil {
		e.InternalError(c, "failed to fetch cats: "+err.Error())
		return
	}

	// Build response with files for each cat
	var catResponses []CatResponse
	for _, cat := range cats {
		files, err := h.queries.GetFilesByCatID(
			ctx,
			pgtype.Int4{Int32: cat.CatID, Valid: true},
		)
		if err != nil {
			e.InternalError(c, "failed to fetch cat files: "+err.Error())
			return
		}
		catResponses = append(catResponses, catResponseFromDB(cat, files))
	}

	if catResponses == nil {
		catResponses = []CatResponse{}
	}

	c.JSON(http.StatusOK, ListCatsResponse{
		Cats:   catResponses,
		Limit:  int32(limit),
		Offset: int32(offset),
		Total:  int32(len(cats)),
	})
}

// GetCat handles GET /api/v1/cat/:id
// @Summary Get a cat by ID
// @Description Gets a cat with photos by ID
// @Tags cat
// @Produce json
// @Param id path int true "Cat ID"
// @Success 200 {object} CatResponse
// @Failure 401 {object} e.ErrorResponse
// @Failure 404 {object} e.ErrorResponse
// @Router /api/v1/cat/{id} [get]
func (h *CatHandler) GetCat(c *gin.Context) {
	ctx := c.Request.Context()
	idStr := c.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "invalid cat id"})
		return
	}
	cat, err := h.queries.GetCatByID(ctx, int32(id))
	if err != nil {
		c.JSON(http.StatusNotFound, e.ErrorResponse{Error: "cat not found"})
		return
	}
	files, err := h.queries.GetFilesByCatID(
		ctx,
		pgtype.Int4{Int32: cat.CatID, Valid: true},
	)
	if err != nil {
		e.InternalError(c, "failed to fetch cat files: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, catResponseFromDB(cat, files))
}

// UpdateCat handles PUT /api/v1/cat/:id
// @Summary Update a cat
// @Description Updates a cat by ID (auth required, must be owner or admin)
// @Tags cat
// @Accept json
// @Produce json
// @Param id path int true "Cat ID"
// @Param data body UpdateCatRequest true "Update data"
// @Success 200 {object} CatResponse
// @Failure 400 {object} e.ErrorResponse
// @Failure 401 {object} e.ErrorResponse
// @Failure 403 {object} e.ErrorResponse
// @Failure 404 {object} e.ErrorResponse
// @Router /api/v1/cat/{id} [put]
// @Security BearerAuth
// @Param Authorization header string true "Insert your access token" default(Bearer <Add access token here>)
func (h *CatHandler) UpdateCat(c *gin.Context) {
	ctx := c.Request.Context()

	// Auth check
	anyUserID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, e.ErrorResponse{Error: "unauthorized"})
		return
	}
	userID := anyUserID.(int32)

	// Parse cat ID from path
	idStr := c.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "invalid cat id"})
		return
	}

	// Fetch cat to check ownership
	cat, err := h.queries.GetCatByID(ctx, int32(id))
	if err != nil {
		c.JSON(http.StatusNotFound, e.ErrorResponse{Error: "cat not found"})
		return
	}

	// Ownership check
	isAdmin, _ := c.Get("is_admin")
	if cat.UserID != userID && isAdmin != true {
		c.JSON(http.StatusForbidden, e.ErrorResponse{Error: "forbidden"})
		return
	}

	// Bind JSON to request
	var req UpdateCatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "invalid request body"},
		)
		return
	}

	// Parse birth_date if provided
	var birthDate pgtype.Date
	birthDate.Valid = false
	if req.BirthDate != nil && *req.BirthDate != "" {
		parsed, err := time.Parse("2006-01-02", *req.BirthDate)
		if err != nil {
			c.JSON(
				http.StatusBadRequest,
				e.ErrorResponse{
					Error: "invalid birth_date format, use YYYY-MM-DD",
				},
			)
			return
		}
		birthDate = pgtype.Date{Time: parsed, Valid: true}
	}

	// Validate weight if provided
	if req.Weight != nil && *req.Weight < 0 {
		c.JSON(
			http.StatusBadRequest,
			e.ErrorResponse{Error: "weight cannot be negative"},
		)
		return
	}

	// Build update params - always set all fields, COALESCE in SQL keeps existing values for nulls
	updateParams := db.UpdateCatParams{
		CatID:       cat.CatID,
		UserID:      userID,
		Name:        cat.Name,
		BirthDate:   cat.BirthDate,
		Breed:       cat.Breed,
		Weight:      cat.Weight,
		Habits:      cat.Habits,
		Description: cat.Description,
	}

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			c.JSON(
				http.StatusBadRequest,
				e.ErrorResponse{Error: "name cannot be empty"},
			)
			return
		}
		updateParams.Name = name
	}
	if req.BirthDate != nil {
		updateParams.BirthDate = birthDate
	}
	if req.Breed != nil {
		updateParams.Breed = *req.Breed
	}
	if req.Habits != nil {
		updateParams.Habits = *req.Habits
	}
	if req.Description != nil {
		description := strings.TrimSpace(*req.Description)
		if description == "" {
			c.JSON(
				http.StatusBadRequest,
				e.ErrorResponse{Error: "description cannot be empty"},
			)
			return
		}
		updateParams.Description = description
	}
	if req.Weight != nil {
		updateParams.Weight = *req.Weight
	}

	// Perform update
	updatedCat, err := h.queries.UpdateCat(ctx, updateParams)
	if err != nil {
		e.InternalError(c, "failed to update cat")
		return
	}

	// Fetch updated files
	files, err := h.queries.GetFilesByCatID(
		ctx,
		pgtype.Int4{Int32: updatedCat.CatID, Valid: true},
	)
	if err != nil {
		e.InternalError(c, "failed to fetch cat files")
		return
	}

	c.JSON(http.StatusOK, catResponseFromDB(updatedCat, files))
}

// UpdateCatTitlePhoto handles PUT /api/v1/cat/:id/title-photo
// @Summary Replace a cat's title photo
// @Description Replaces only the title photo and keeps the gallery unchanged.
// @Tags cat
// @Accept multipart/form-data
// @Produce json
// @Param id path int true "Cat ID"
// @Param file formData file true "Title photo"
// @Success 200 {object} CatResponse
// @Failure 400 {object} e.ErrorResponse
// @Failure 401 {object} e.ErrorResponse
// @Failure 403 {object} e.ErrorResponse
// @Failure 404 {object} e.ErrorResponse
// @Router /api/v1/cat/{id}/title-photo [put]
// @Security BearerAuth
// @Param Authorization header string true "Insert your access token" default(Bearer <Add access token here>)
func (h *CatHandler) UpdateCatTitlePhoto(c *gin.Context) {
	ctx := c.Request.Context()

	anyUserID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, e.ErrorResponse{Error: "unauthorized"})
		return
	}
	userID := anyUserID.(int32)

	id, err := strconv.ParseInt(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "invalid cat id"})
		return
	}
	cat, err := h.queries.GetCatByID(ctx, int32(id))
	if err != nil {
		c.JSON(http.StatusNotFound, e.ErrorResponse{Error: "cat not found"})
		return
	}
	isAdmin, _ := c.Get("is_admin")
	if cat.UserID != userID && isAdmin != true {
		c.JSON(http.StatusForbidden, e.ErrorResponse{Error: "forbidden"})
		return
	}

	if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "failed to parse multipart form"})
		return
	}
	files := c.Request.MultipartForm.File["file"]
	if len(files) != 1 {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "exactly one title photo is required"})
		return
	}
	if h.db == nil || h.s3 == nil {
		e.InternalError(c, "image storage not configured")
		return
	}

	existingFiles, err := h.queries.GetFilesByCatID(ctx, pgtype.Int4{Int32: cat.CatID, Valid: true})
	if err != nil {
		e.InternalError(c, "failed to fetch cat files")
		return
	}
	var oldTitle *db.File
	for i := range existingFiles {
		if existingFiles[i].IsTitle {
			oldTitle = &existingFiles[i]
			break
		}
	}

	photo, err := h.fileProcessor.Process(files[0], userID)
	if err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: err.Error()})
		return
	}
	deleteUploaded := func() {
		for _, key := range fileutil.StoredKeys(photo.Key, photo.URL) {
			if err := h.s3.Delete(ctx, key); err != nil {
				slog.Error("failed to delete uploaded S3 object", "key", key, "error", err)
			}
		}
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
	if oldTitle != nil {
		if err := txQueries.DeleteFileByID(ctx, oldTitle.ID); err != nil {
			deleteUploaded()
			e.InternalError(c, "failed to replace title photo")
			return
		}
	}
	newTitle, err := txQueries.CreateFile(ctx, db.CreateFileParams{
		UserID:  cat.UserID,
		CatID:   pgtype.Int4{Int32: cat.CatID, Valid: true},
		Key:     photo.Key,
		Url:     photo.URL,
		Width:   int32(photo.Width),
		Height:  int32(photo.Height),
		Size:    photo.Size,
		Quality: "original",
		Type:    photo.Type,
		IsTitle: true,
	})
	if err != nil {
		deleteUploaded()
		e.InternalError(c, "failed to save title photo")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		e.InternalError(c, "failed to commit transaction")
		return
	}
	committed = true

	if oldTitle != nil {
		for _, key := range fileutil.StoredKeys(oldTitle.Key, oldTitle.Url) {
			if err := h.s3.Delete(ctx, key); err != nil {
				slog.Error("failed to delete replaced S3 object", "key", key, "error", err)
			}
		}
	}
	responseFiles := []db.File{newTitle}
	for _, file := range existingFiles {
		if !file.IsTitle {
			responseFiles = append(responseFiles, file)
		}
	}
	c.JSON(http.StatusOK, catResponseFromDB(cat, responseFiles))
}

// UpdateCatImages handles PUT /api/v1/cat/:id/images
// @Summary Replace a cat's photos
// @Description Replaces all cat photos; the first file is the title photo.
// @Tags cat
// @Accept multipart/form-data
// @Produce json
// @Param id path int true "Cat ID"
// @Param file formData []file true "Photo files (first is title photo)"
// @Success 200 {object} CatResponse
// @Failure 400 {object} e.ErrorResponse
// @Failure 401 {object} e.ErrorResponse
// @Failure 403 {object} e.ErrorResponse
// @Failure 404 {object} e.ErrorResponse
// @Router /api/v1/cat/{id}/images [put]
// @Security BearerAuth
// @Param Authorization header string true "Insert your access token" default(Bearer <Add access token here>)
func (h *CatHandler) UpdateCatImages(c *gin.Context) {
	ctx := c.Request.Context()

	anyUserID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, e.ErrorResponse{Error: "unauthorized"})
		return
	}
	userID := anyUserID.(int32)

	id, err := strconv.ParseInt(c.Param("id"), 10, 32)
	if err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "invalid cat id"})
		return
	}
	cat, err := h.queries.GetCatByID(ctx, int32(id))
	if err != nil {
		c.JSON(http.StatusNotFound, e.ErrorResponse{Error: "cat not found"})
		return
	}
	isAdmin, _ := c.Get("is_admin")
	if cat.UserID != userID && isAdmin != true {
		c.JSON(http.StatusForbidden, e.ErrorResponse{Error: "forbidden"})
		return
	}

	if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "failed to parse multipart form"})
		return
	}
	files := c.Request.MultipartForm.File["file"]
	if len(files) == 0 {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "title photo required"})
		return
	}
	if len(files) > 21 {
		c.JSON(http.StatusBadRequest, e.ErrorResponse{Error: "too many files: maximum is 20 gallery photos"})
		return
	}
	if h.db == nil || h.s3 == nil {
		e.InternalError(c, "image storage not configured")
		return
	}

	existingFiles, err := h.queries.GetFilesByCatID(ctx, pgtype.Int4{Int32: cat.CatID, Valid: true})
	if err != nil {
		e.InternalError(c, "failed to fetch cat files")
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
	if err := txQueries.DeleteFilesByCatID(ctx, pgtype.Int4{Int32: cat.CatID, Valid: true}); err != nil {
		deleteUploaded()
		e.InternalError(c, "failed to replace cat photos")
		return
	}

	newFiles := make([]db.File, 0, len(uploaded))
	for _, photo := range uploaded {
		file, err := txQueries.CreateFile(ctx, db.CreateFileParams{
			UserID:  cat.UserID,
			CatID:   pgtype.Int4{Int32: cat.CatID, Valid: true},
			Key:     photo.Key,
			Url:     photo.URL,
			Width:   int32(photo.Width),
			Height:  int32(photo.Height),
			Size:    photo.Size,
			Quality: "original",
			Type:    photo.Type,
			IsTitle: len(newFiles) == 0,
		})
		if err != nil {
			deleteUploaded()
			e.InternalError(c, "failed to save cat photo")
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
	c.JSON(http.StatusOK, catResponseFromDB(cat, newFiles))
}

// DeleteCat handles DELETE /api/v1/cat/:id
// @Summary Delete a cat
// @Description Deletes a cat by ID (auth required, must be owner or admin)
// @Tags cat
// @Produce json
// @Param id path int true "Cat ID"
// @Success 204
// @Failure 401 {object} e.ErrorResponse
// @Failure 403 {object} e.ErrorResponse
// @Failure 404 {object} e.ErrorResponse
// @Router /api/v1/cat/{id} [delete]
// @Security BearerAuth
// @Param Authorization header string true "Insert your access token" default(Bearer <Add access token here>)
func (h *CatHandler) DeleteCat(c *gin.Context) {
	ctx := c.Request.Context()

	// Auth check
	anyUserID, exists := c.Get("user_id")
	if !exists {
		e.Unauthorized(c, "unauthorized")
		return
	}
	userID := anyUserID.(int32)

	// Parse cat ID from path
	idStr := c.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 32)
	if err != nil {
		e.BadRequest(c, "invalid cat id")
		return
	}

	// Fetch cat to check ownership
	cat, err := h.queries.GetCatByID(ctx, int32(id))
	if err != nil {
		e.NotFound(c, "cat not found")
		return
	}

	// Ownership check
	isAdmin, _ := c.Get("is_admin")
	if cat.UserID != userID && isAdmin != true {
		c.JSON(http.StatusForbidden, e.ErrorResponse{Error: "forbidden"})
		return
	}

	// Fetch file keys before cascade delete removes them from DB
	files, err := h.queries.GetAllFilesByCatID(ctx, pgtype.Int4{Int32: cat.CatID, Valid: true})
	if err != nil {
		slog.Error("failed to get files for cat before deletion", "cat_id", cat.CatID, "error", err)
		// Don't abort - files may not exist, proceed with deletion
	}

	err = h.queries.DeleteCat(ctx, db.DeleteCatParams{
		CatID:  cat.CatID,
		UserID: userID,
	})
	if err != nil {
		slog.Error("failed to delete cat", "cat_id", cat.CatID, "error", err)
		e.InternalError(c, "failed to delete cat")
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
