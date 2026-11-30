package syncx

import (
	"encoding/json"

	"github.com/google/uuid"
)

type PushRequest struct {
	Items []PushItem `json:"items"`
}

type PushItem struct {
	ID       uuid.UUID       `json:"id"`
	Entity   string          `json:"entity"`
	EntityID uuid.UUID       `json:"entity_id"`
	Op       string          `json:"op"`
	Payload  json.RawMessage `json:"payload"`
}

type ItemResult struct {
	ID      uuid.UUID `json:"id"`
	Status  string    `json:"status"`
	Seq     int64     `json:"seq,omitempty"`
	Message string    `json:"message,omitempty"`
}

type PushResponse struct {
	Results []ItemResult `json:"results"`
}

type PullResponse struct {
	Changes    []Change `json:"changes"`
	NextCursor int64    `json:"next_cursor"`
}
