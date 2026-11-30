package customers

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/platform/apierror"
)

type Service struct {
	db *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{db: pool}
}

type Customer struct {
	ID         uuid.UUID `json:"id"`
	BusinessID uuid.UUID `json:"business_id"`
	Name       string    `json:"name"`
	Phone      *string   `json:"phone"`
	Note       *string   `json:"note"`
	CreatedAt  time.Time `json:"created_at"`
}

type customerRequest struct {
	Name  string  `json:"name"`
	Phone *string `json:"phone"`
	Note  *string `json:"note"`
}

func (s *Service) List(ctx context.Context, businessID uuid.UUID) ([]Customer, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, business_id, name, phone, note, created_at
		FROM customers WHERE business_id = $1 ORDER BY created_at DESC, id DESC
	`, businessID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Customer, 0)
	for rows.Next() {
		var c Customer
		if err := rows.Scan(&c.ID, &c.BusinessID, &c.Name, &c.Phone, &c.Note, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) Create(ctx context.Context, businessID uuid.UUID, req customerRequest) (Customer, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return Customer{}, apierror.Validation("Name is required", nil)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Customer{}, err
	}
	var c Customer
	err = s.db.QueryRow(ctx, `
		INSERT INTO customers (id, business_id, name, phone, note)
		VALUES ($1,$2,$3,$4,$5)
		RETURNING id, business_id, name, phone, note, created_at
	`, id, businessID, name, trimPtr(req.Phone), trimPtr(req.Note)).Scan(&c.ID, &c.BusinessID, &c.Name, &c.Phone, &c.Note, &c.CreatedAt)
	return c, err
}

func (s *Service) Get(ctx context.Context, businessID, id uuid.UUID) (Customer, error) {
	var c Customer
	err := s.db.QueryRow(ctx, `
		SELECT id, business_id, name, phone, note, created_at
		FROM customers WHERE business_id=$1 AND id=$2
	`, businessID, id).Scan(&c.ID, &c.BusinessID, &c.Name, &c.Phone, &c.Note, &c.CreatedAt)
	if err == pgx.ErrNoRows {
		return Customer{}, apierror.NotFound("Customer not found")
	}
	return c, err
}

func (s *Service) Update(ctx context.Context, businessID, id uuid.UUID, req customerRequest) (Customer, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return Customer{}, apierror.Validation("Name is required", nil)
	}
	var c Customer
	err := s.db.QueryRow(ctx, `
		UPDATE customers SET name=$3, phone=$4, note=$5
		WHERE business_id=$1 AND id=$2
		RETURNING id, business_id, name, phone, note, created_at
	`, businessID, id, name, trimPtr(req.Phone), trimPtr(req.Note)).Scan(&c.ID, &c.BusinessID, &c.Name, &c.Phone, &c.Note, &c.CreatedAt)
	if err == pgx.ErrNoRows {
		return Customer{}, apierror.NotFound("Customer not found")
	}
	return c, err
}

func trimPtr(v *string) *string {
	if v == nil {
		return nil
	}
	t := strings.TrimSpace(*v)
	if t == "" {
		return nil
	}
	return &t
}
