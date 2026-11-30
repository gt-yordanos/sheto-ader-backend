package closing

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/money"
	"github.com/shetoader/backend/internal/platform/apierror"
)

func (s *Service) DayReport(ctx context.Context, businessID uuid.UUID, date time.Time) (money.DayReport, error) {
	return money.NewService(s.db).DayReport(ctx, businessID, date)
}

func (s *Service) CloseDay(ctx context.Context, principal identity.Principal, date time.Time, req CloseRequest) (CloseResponse, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return CloseResponse{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	report, err := moneyDayReportTx(ctx, tx, principal.BusinessID, date)
	if err != nil {
		return CloseResponse{}, err
	}
	expectedJSON, err := json.Marshal(report.Expected)
	if err != nil {
		return CloseResponse{}, err
	}
	variance := req.CountedCashSantim - report.Expected.CashNetSantim

	_, err = tx.Exec(ctx, `
		INSERT INTO day_closings (business_id, business_date, expected, counted_cash_santim, variance_santim, opening_float_santim, closed_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (business_id, business_date) DO UPDATE
		SET expected=EXCLUDED.expected, counted_cash_santim=EXCLUDED.counted_cash_santim, variance_santim=EXCLUDED.variance_santim,
		    opening_float_santim=EXCLUDED.opening_float_santim, closed_by=EXCLUDED.closed_by, closed_at=now(), reopened_by=NULL, reopened_at=NULL, reopen_reason=NULL
	`, principal.BusinessID, date, expectedJSON, req.CountedCashSantim, variance, req.OpeningFloatSantim, principal.UserID)
	if err != nil {
		return CloseResponse{}, err
	}

	auditID, err := uuid.NewV7()
	if err != nil {
		return CloseResponse{}, err
	}
	after, _ := json.Marshal(map[string]any{"date": date.Format("2006-01-02"), "counted_cash_santim": req.CountedCashSantim, "variance_santim": variance})
	_, err = tx.Exec(ctx, `INSERT INTO audit_log (id, actor_type, actor_id, action, entity, entity_id, after) VALUES ($1,'user',$2,'day_close','day_closing',$3,$4)`, auditID, principal.UserID, principal.BusinessID.String()+":"+date.Format("2006-01-02"), after)
	if err != nil {
		return CloseResponse{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO change_log (business_id, entity, entity_id, op) VALUES ($1,'day_closing',$2,'close')`, principal.BusinessID, principal.BusinessID)
	if err != nil {
		return CloseResponse{}, err
	}

	var closedAt time.Time
	err = tx.QueryRow(ctx, `SELECT closed_at FROM day_closings WHERE business_id=$1 AND business_date=$2`, principal.BusinessID, date).Scan(&closedAt)
	if err != nil {
		return CloseResponse{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return CloseResponse{}, err
	}
	return CloseResponse{BusinessID: principal.BusinessID, BusinessDate: date.Format("2006-01-02"), Expected: report.Expected, CountedCashSantim: req.CountedCashSantim, VarianceSantim: variance, OpeningFloatSantim: req.OpeningFloatSantim, ClosedAt: closedAt}, nil
}

func (s *Service) ReopenDay(ctx context.Context, principal identity.Principal, date time.Time, req ReopenRequest) error {
	if req.Reason == "" {
		return apierror.Validation("Reason is required", nil)
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		UPDATE day_closings SET reopened_by=$3, reopened_at=now(), reopen_reason=$4
		WHERE business_id=$1 AND business_date=$2 AND reopened_at IS NULL
	`, principal.BusinessID, date, principal.UserID, req.Reason)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apierror.NotFound("Active day closing not found")
	}
	auditID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	after, _ := json.Marshal(map[string]any{"date": date.Format("2006-01-02"), "reason": req.Reason, "reopened_by": principal.UserID})
	_, err = tx.Exec(ctx, `INSERT INTO audit_log (id, actor_type, actor_id, action, entity, entity_id, after) VALUES ($1,'user',$2,'day_reopen','day_closing',$3,$4)`, auditID, principal.UserID, principal.BusinessID.String()+":"+date.Format("2006-01-02"), after)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO change_log (business_id, entity, entity_id, op) VALUES ($1,'day_closing',$2,'reopen')`, principal.BusinessID, principal.BusinessID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) IsDayClosed(ctx context.Context, businessID uuid.UUID, date time.Time) (bool, error) {
	return money.NewService(s.db).IsDayClosed(ctx, businessID, date)
}

func moneyDayReportTx(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, date time.Time) (money.DayReport, error) {
	return money.NewService(nil).WithTx(tx).DayReport(ctx, businessID, date)
}

func RegisterRoutes(router *gin.Engine, svc *Service, requireAuth gin.HandlerFunc) {
	reports := router.Group("/v1/reports")
	closings := router.Group("/v1/closings")
	if requireAuth != nil {
		reports.Use(requireAuth)
		closings.Use(requireAuth)
	}
	reports.GET("/day", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		date, err := money.ParseDate(c.Query("date"))
		if err != nil {
			apierror.Write(c, apierror.Validation("Invalid date, expected YYYY-MM-DD", nil))
			return
		}
		report, err := svc.DayReport(c.Request.Context(), p.BusinessID, date)
		if err != nil {
			apierror.Write(c, err)
			return
		}
		c.JSON(http.StatusOK, report)
	})
	closings.POST("", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		if !p.Can(identity.PermissionDayClose) {
			apierror.Write(c, apierror.Forbidden("Insufficient role"))
			return
		}
		date, err := money.ParseDate(c.Query("date"))
		if err != nil {
			apierror.Write(c, apierror.Validation("Invalid date, expected YYYY-MM-DD", nil))
			return
		}
		var req CloseRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			apierror.Write(c, apierror.Validation("Invalid request body", nil))
			return
		}
		res, err := svc.CloseDay(c.Request.Context(), p, date, req)
		if err != nil {
			apierror.Write(c, err)
			return
		}
		c.JSON(http.StatusOK, res)
	})
	closings.POST("/:date/reopen", func(c *gin.Context) {
		p, ok := identity.CurrentPrincipal(c)
		if !ok {
			apierror.Write(c, apierror.New(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required", nil, nil))
			return
		}
		if !p.Can(identity.PermissionDayReopen) {
			apierror.Write(c, apierror.Forbidden("Insufficient role"))
			return
		}
		date, err := money.ParseDate(c.Param("date"))
		if err != nil {
			apierror.Write(c, apierror.Validation("Invalid date, expected YYYY-MM-DD", nil))
			return
		}
		var req ReopenRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			apierror.Write(c, apierror.Validation("Invalid request body", nil))
			return
		}
		if err := svc.ReopenDay(c.Request.Context(), p, date, req); err != nil {
			apierror.Write(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
}

var _ = errors.Is
