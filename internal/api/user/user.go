package user

import (
	"context"
	"net/http"
	"time"

	e "richmond-api/internal/api/errors"
	"richmond-api/internal/db"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"
)

type CreateRequest struct {
	Login    string `json:"login"    binding:"required"`
	Password string `json:"password" binding:"required"`
}

type LoginRequest struct {
	Login    string `json:"login"    binding:"required"`
	Password string `json:"password" binding:"required"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refreshToken" binding:"required"`
}

type UserResponse struct {
	ID        int32    `json:"id"`
	Login     string   `json:"login"`
	UserRoles []string `json:"userRoles"`
}

type TokenResponse struct {
	Token        string    `json:"token"`
	RefreshToken string    `json:"refreshToken"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

const (
	accessTokenTTL  = time.Hour
	refreshTokenTTL = 30 * 24 * time.Hour
	adminRole       = "ADMIN"
)

type Querier interface {
	GetUserByName(ctx context.Context, userName string) (db.User, error)
	GetUserByID(ctx context.Context, userID int32) (db.User, error)
	CreateUser(ctx context.Context, params db.CreateUserParams) (db.User, error)
	CreateSession(
		ctx context.Context,
		params db.CreateSessionParams,
	) (db.Session, error)
	RefreshSession(
		ctx context.Context,
		params db.RefreshSessionParams,
	) (db.Session, error)
}

type UserHandler struct {
	queries Querier
}

func NewUserHandler(queries Querier) *UserHandler {
	return &UserHandler{queries: queries}
}

func userResponseFromDB(user db.User) UserResponse {
	roles := make([]string, 0, 1)
	if user.IsAdmin {
		roles = append(roles, adminRole)
	}

	return UserResponse{
		ID:        user.UserID,
		Login:     user.UserName,
		UserRoles: roles,
	}
}

// @Summary Create a new user
// @Description Creates a new user with hashed password
// @Tags user
// @Accept json
// @Produce json
// @Param request body CreateRequest true "User credentials"
// @Success 201 {object} UserResponse
// @Failure 409 {object} e.ErrorResponse
// @Router /api/v1/user/new [post]
func (h *UserHandler) Create(c *gin.Context) {
	var req CreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		e.BadRequest(c, "invalid request")
		return
	}
	_, err := h.queries.GetUserByName(c.Request.Context(), req.Login)
	if err == nil {
		e.Conflict(c, "user already exists")
		return
	}
	hashedPassword, err := bcrypt.GenerateFromPassword(
		[]byte(req.Password),
		bcrypt.DefaultCost,
	)
	if err != nil {
		e.InternalError(c, "failed to hash password")
		return
	}
	user, err := h.queries.CreateUser(c.Request.Context(), db.CreateUserParams{
		UserName: req.Login,
		UserPass: string(hashedPassword),
	})
	if err != nil {
		e.InternalError(c, "failed to create user")
		return
	}
	c.JSON(http.StatusCreated, userResponseFromDB(user))
}

// @Summary Login
// @Description Login with credentials, returns access and refresh tokens
// @Tags user
// @Accept json
// @Produce json
// @Param request body LoginRequest true "User credentials"
// @Success 200 {object} TokenResponse
// @Failure 401 {object} e.ErrorResponse
// @Router /api/v1/user/login [post]
func (h *UserHandler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		e.BadRequest(c, "invalid request")
		return
	}
	user, err := h.queries.GetUserByName(c.Request.Context(), req.Login)
	if err != nil {
		e.Unauthorized(c, "invalid credentials")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.UserPass), []byte(req.Password)); err != nil {
		e.Unauthorized(c, "invalid credentials")
		return
	}
	token := uuid.New().String()
	refreshToken := uuid.New().String()
	expiresAt := time.Now().Add(accessTokenTTL)
	_, err = h.queries.CreateSession(
		c.Request.Context(),
		db.CreateSessionParams{
			UserID: user.UserID,
			Token:  token,
			ExpiresAt: pgtype.Timestamp{
				Time:  expiresAt,
				Valid: true,
			},
			RefreshToken: pgtype.Text{
				String: refreshToken,
				Valid:  true,
			},
			RefreshExpiresAt: pgtype.Timestamp{
				Time:  time.Now().Add(refreshTokenTTL),
				Valid: true,
			},
		},
	)
	if err != nil {
		e.InternalError(c, "failed to create session")
		return
	}
	c.JSON(http.StatusOK, TokenResponse{
		Token:        token,
		RefreshToken: refreshToken,
		ExpiresAt:    expiresAt,
	})
}

// @Summary Refresh access token
// @Description Exchanges a refresh token for new access and refresh tokens
// @Tags user
// @Accept json
// @Produce json
// @Param request body RefreshRequest true "Refresh token"
// @Success 200 {object} TokenResponse
// @Failure 401 {object} e.ErrorResponse
// @Router /api/v1/user/refresh [post]
func (h *UserHandler) Refresh(c *gin.Context) {
	var req RefreshRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		e.BadRequest(c, "invalid request")
		return
	}

	token := uuid.New().String()
	refreshToken := uuid.New().String()
	expiresAt := time.Now().Add(accessTokenTTL)
	_, err := h.queries.RefreshSession(
		c.Request.Context(),
		db.RefreshSessionParams{
			Token: token,
			ExpiresAt: pgtype.Timestamp{
				Time:  expiresAt,
				Valid: true,
			},
			RefreshToken: pgtype.Text{
				String: refreshToken,
				Valid:  true,
			},
			RefreshExpiresAt: pgtype.Timestamp{
				Time:  time.Now().Add(refreshTokenTTL),
				Valid: true,
			},
			OldRefreshToken: pgtype.Text{
				String: req.RefreshToken,
				Valid:  true,
			},
		},
	)
	if err != nil {
		e.Unauthorized(c, "invalid or expired refresh token")
		return
	}

	c.JSON(http.StatusOK, TokenResponse{
		Token:        token,
		RefreshToken: refreshToken,
		ExpiresAt:    expiresAt,
	})
}

// @Summary Get current user
// @Description Returns user data for authenticated user
// @Tags user
// @Produce json
// @Success 200 {object} UserResponse
// @Failure 401 {object} e.ErrorResponse
// @Router /api/v1/user [get]
// @Security BearerAuth
// @Param Authorization header string true "Insert your access token" default(Bearer <Add access token here>)
func (h *UserHandler) Get(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		e.Unauthorized(c, "unauthorized")
		return
	}
	user, err := h.queries.GetUserByID(c.Request.Context(), userID.(int32))
	if err != nil {
		e.NotFound(c, "user not found")
		return
	}
	c.JSON(http.StatusOK, userResponseFromDB(user))
}
