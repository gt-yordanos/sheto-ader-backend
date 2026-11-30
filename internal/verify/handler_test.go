package verify

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/shetoader/backend/internal/identity"
)

func TestRegisterRoutesCreateAndReplay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := newFakeStore()
	fetcher := &countingFetcher{response: jsonFetchResult(dynamicReceiptJSON())}
	svc := testService(t, store, fetcher, testVariant(t, "https://bank.test/receipt/{receipt_id}", "bank.test"))
	principal := identity.Principal{UserID: uuid.New(), BusinessID: uuid.New(), Role: "cashier"}
	auth := func(c *gin.Context) {
		c.Set("identity_principal", principal)
		c.Next()
	}
	router := gin.New()
	RegisterRoutes(router, svc, auth, nil)
	clientID := uuid.New()
	body := `{"client_id":"` + clientID.String() + `","context":"sale","source":"qr","text":"fHCx12345678901234"}`
	for i := 0; i < 2; i++ {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/v1/verifications", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
		}
		if !strings.Contains(recorder.Body.String(), `"client_id"`) || !strings.Contains(recorder.Body.String(), `"outcome"`) {
			t.Fatalf("response is not snake_case: %s", recorder.Body.String())
		}
	}
	if fetcher.count() != 1 {
		t.Fatalf("bank calls = %d, want 1", fetcher.count())
	}
}
