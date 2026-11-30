package errors

import (
	"encoding/json"
	"net/http"
)

type Body struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Details   any    `json:"details"`
	RequestID string `json:"request_id"`
}

type Envelope struct {
	Error Body `json:"error"`
}

func Write(w http.ResponseWriter, status int, code string, message string, details any, requestID string) {
	if details == nil {
		details = map[string]any{}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Envelope{
		Error: Body{
			Code:      code,
			Message:   message,
			Details:   details,
			RequestID: requestID,
		},
	})
}

func Internal(w http.ResponseWriter, requestID string) {
	Write(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil, requestID)
}
