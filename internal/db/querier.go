package db

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"
)

// TxQuerier defines the interface for database operations within a transaction
type TxQuerier interface {
	CreateFile(ctx context.Context, params CreateFileParams) (File, error)
	CreateCat(ctx context.Context, params CreateCatParams) (Cat, error)
	ResetCatOfWeek(ctx context.Context) error
	SetCatOfWeek(ctx context.Context, catID int32) (Cat, error)
	DeleteFileByID(ctx context.Context, id int32) error
	DeleteFilesByCatID(ctx context.Context, catID pgtype.Int4) error
	DeleteFilesByPostID(ctx context.Context, postID pgtype.Int4) error
}

// QuerierAdapter adapts *Queries to implement cat.Querier interface
type QuerierAdapter struct {
	*Queries
}
