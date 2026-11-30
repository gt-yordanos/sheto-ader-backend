package money

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/apierror"
)

type accountRequest struct {
	Kind         string  `json:"kind"`
	ProviderCode *string `json:"provider_code"`
	Label        string  `json:"label"`
	HolderName   *string `json:"holder_name"`
	AcctLast4    *string `json:"acct_last4"`
	Phone        *string `json:"phone"`
}

func (s *Service) ListAccounts(ctx context.Context, businessID uuid.UUID) ([]Account, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, business_id, kind, provider_code, label, holder_name, acct_last4, phone, active, created_at
		FROM money_accounts WHERE business_id = $1 ORDER BY created_at, id
	`, businessID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Account, 0)
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.ID, &a.BusinessID, &a.Kind, &a.ProviderCode, &a.Label, &a.HolderName, &a.AcctLast4, &a.Phone, &a.Active, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Service) CreateAccount(ctx context.Context, businessID uuid.UUID, req accountRequest) (Account, error) {
	if err := validateAccount(req); err != nil {
		return Account{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Account{}, err
	}
	var a Account
	err = s.db.QueryRow(ctx, `
		INSERT INTO money_accounts (id, business_id, kind, provider_code, label, holder_name, acct_last4, phone)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id, business_id, kind, provider_code, label, holder_name, acct_last4, phone, active, created_at
	`, id, businessID, req.Kind, trimPtr(req.ProviderCode), strings.TrimSpace(req.Label), trimPtr(req.HolderName), trimPtr(req.AcctLast4), trimPtr(req.Phone)).
		Scan(&a.ID, &a.BusinessID, &a.Kind, &a.ProviderCode, &a.Label, &a.HolderName, &a.AcctLast4, &a.Phone, &a.Active, &a.CreatedAt)
	if err != nil {
		return Account{}, err
	}
	return a, nil
}

func (s *Service) UpdateAccount(ctx context.Context, businessID, accountID uuid.UUID, req accountRequest) (Account, error) {
	if err := validateAccount(req); err != nil {
		return Account{}, err
	}
	var a Account
	err := s.db.QueryRow(ctx, `
		UPDATE money_accounts
		SET kind=$3, provider_code=$4, label=$5, holder_name=$6, acct_last4=$7, phone=$8
		WHERE business_id=$1 AND id=$2
		RETURNING id, business_id, kind, provider_code, label, holder_name, acct_last4, phone, active, created_at
	`, businessID, accountID, req.Kind, trimPtr(req.ProviderCode), strings.TrimSpace(req.Label), trimPtr(req.HolderName), trimPtr(req.AcctLast4), trimPtr(req.Phone)).
		Scan(&a.ID, &a.BusinessID, &a.Kind, &a.ProviderCode, &a.Label, &a.HolderName, &a.AcctLast4, &a.Phone, &a.Active, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, apierror.NotFound("Money account not found")
	}
	return a, err
}

func (s *Service) DeactivateAccount(ctx context.Context, businessID, accountID uuid.UUID) error {
	tag, err := s.db.Exec(ctx, `UPDATE money_accounts SET active=false WHERE business_id=$1 AND id=$2`, businessID, accountID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apierror.NotFound("Money account not found")
	}
	return nil
}

func validateAccount(req accountRequest) error {
	switch req.Kind {
	case BucketCash, BucketBank, BucketWallet:
	default:
		return apierror.Validation("Invalid money account kind", map[string]any{"kind": req.Kind})
	}
	if strings.TrimSpace(req.Label) == "" {
		return apierror.Validation("Label is required", nil)
	}
	return nil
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

func RegisterRoutes(router *gin.Engine, svc *Service, requireAuth gin.HandlerFunc) {
	group := router.Group("/v1/money-accounts")
	if requireAuth != nil {
		group.Use(requireAuth)
	}
	group.GET("", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		accounts, err := svc.ListAccounts(c.Request.Context(), p.BusinessID)
		if err != nil {
			apierror.Write(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"accounts": accounts})
	})
	group.POST("", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		if !p.Can(identity.PermissionAccountWrite) {
			apierror.Write(c, apierror.Forbidden("Insufficient role"))
			return
		}
		var req accountRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			apierror.Write(c, apierror.Validation("Invalid request body", nil))
			return
		}
		account, err := svc.CreateAccount(c.Request.Context(), p.BusinessID, req)
		if err != nil {
			apierror.Write(c, err)
			return
		}
		c.JSON(http.StatusCreated, account)
	})
	group.PUT("/:id", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		if !p.Can(identity.PermissionAccountWrite) {
			apierror.Write(c, apierror.Forbidden("Insufficient role"))
			return
		}
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			apierror.Write(c, apierror.Validation("Invalid account id", nil))
			return
		}
		var req accountRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			apierror.Write(c, apierror.Validation("Invalid request body", nil))
			return
		}
		account, err := svc.UpdateAccount(c.Request.Context(), p.BusinessID, id, req)
		if err != nil {
			apierror.Write(c, err)
			return
		}
		c.JSON(http.StatusOK, account)
	})
	group.DELETE("/:id", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		if !p.Can(identity.PermissionAccountWrite) {
			apierror.Write(c, apierror.Forbidden("Insufficient role"))
			return
		}
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			apierror.Write(c, apierror.Validation("Invalid account id", nil))
			return
		}
		if err := svc.DeactivateAccount(c.Request.Context(), p.BusinessID, id); err != nil {
			apierror.Write(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
}
